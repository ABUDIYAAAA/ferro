package resp

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"math/big"
	"strconv"
	"strings"
)

const defaultReaderBufSize = 4096

// Reader decodes RESP2 and RESP3 values and commands from a buffered io.Reader.
type Reader struct {
	rd *bufio.Reader
}

// NewReader wraps r in a RESP Reader.
func NewReader(r io.Reader) *Reader {
	if br, ok := r.(*bufio.Reader); ok {
		return &Reader{rd: br}
	}
	return &Reader{rd: bufio.NewReaderSize(r, defaultReaderBufSize)}
}

// Buffered returns the number of bytes currently buffered and ready to read.
// Servers can check Buffered() == 0 to decide when to flush pipelined responses.
func (r *Reader) Buffered() int {
	return r.rd.Buffered()
}

// ReadValue reads a single strict RESP2 or RESP3 value from the stream.
// It returns io.EOF if the stream ends cleanly before any byte is read.
func (r *Reader) ReadValue() (Value, error) {
	return r.readValue(0)
}

// ReadCommand reads a client command, supporting both standard RESP multibulk
// arrays (*...) and Redis inline commands (e.g., "PING\r\n").
// Empty inline lines are skipped automatically.
// Returns io.EOF when the client closes the connection cleanly.
func (r *Reader) ReadCommand() ([]string, error) {
	for {
		b, err := r.rd.Peek(1)
		if err != nil {
			return nil, err
		}

		if b[0] == PrefixArray {
			val, err := r.readValue(0)
			if err != nil {
				return nil, err
			}
			if val.Null || len(val.Array) == 0 {
				continue
			}
			args := make([]string, len(val.Array))
			for i, elem := range val.Array {
				if elem.Type != TypeBulkString || elem.Null {
					return nil, fmt.Errorf("%w: command array element %d must be a non-null bulk string", ErrInvalidType, i)
				}
				args[i] = elem.Str
			}
			return args, nil
		}

		args, err := r.readInline()
		if err != nil {
			return nil, err
		}
		if len(args) == 0 {
			// Redis ignores empty inline lines.
			continue
		}
		return args, nil
	}
}

func (r *Reader) readValue(depth int) (Value, error) {
	if depth > MaxDepth {
		return Value{}, ErrMaxDepthExceeded
	}

	prefix, err := r.rd.ReadByte()
	if err != nil {
		if errors.Is(err, io.EOF) && depth > 0 {
			return Value{}, ErrUnexpectedEOF
		}
		return Value{}, err
	}

	switch prefix {
	// RESP2 types
	case PrefixSimpleString:
		return r.readSimpleString()
	case PrefixError:
		return r.readError()
	case PrefixInteger:
		return r.readInteger()
	case PrefixBulkString:
		return r.readBulkString()
	case PrefixArray:
		return r.readArray(depth)

	// RESP3 types
	case PrefixNull:
		return r.readNull()
	case PrefixBoolean:
		return r.readBoolean()
	case PrefixDouble:
		return r.readDouble()
	case PrefixBigNumber:
		return r.readBigNumber()
	case PrefixBulkError:
		return r.readBulkError()
	case PrefixVerbatimString:
		return r.readVerbatimString()
	case PrefixMap:
		return r.readMap(depth)
	case PrefixSet:
		return r.readSet(depth)
	case PrefixPush:
		return r.readPush(depth)
	case PrefixAttribute:
		return r.readAttribute(depth)

	default:
		return Value{}, fmt.Errorf("%w: %q", ErrInvalidType, prefix)
	}
}

func (r *Reader) readSimpleString() (Value, error) {
	line, err := r.readCRLFLine()
	if err != nil {
		return Value{}, err
	}
	return SimpleString(line), nil
}

func (r *Reader) readError() (Value, error) {
	line, err := r.readCRLFLine()
	if err != nil {
		return Value{}, err
	}
	return Error(line), nil
}

func (r *Reader) readInteger() (Value, error) {
	line, err := r.readCRLFLine()
	if err != nil {
		return Value{}, err
	}
	n, err := parseRESPInt(line)
	if err != nil {
		return Value{}, err
	}
	return Integer(n), nil
}

func (r *Reader) readBulkString() (Value, error) {
	line, err := r.readCRLFLine()
	if err != nil {
		return Value{}, err
	}
	if line == "?" {
		return r.readStreamedBulkString()
	}

	length, err := parseRESPInt(line)
	if err != nil {
		return Value{}, fmt.Errorf("%w: %v", ErrInvalidBulkLength, err)
	}
	if length == -1 {
		return NullBulkString(), nil
	}

	payload, err := r.readBulkPayload(length)
	if err != nil {
		return Value{}, err
	}
	return BulkString(payload), nil
}

func (r *Reader) readStreamedBulkString() (Value, error) {
	var sb strings.Builder
	for {
		prefix, err := r.rd.ReadByte()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return Value{}, ErrUnexpectedEOF
			}
			return Value{}, err
		}
		if prefix != PrefixStreamChunk {
			return Value{}, fmt.Errorf("%w: expected %q, got %q", ErrInvalidStreamChunk, PrefixStreamChunk, prefix)
		}

		line, err := r.readCRLFLine()
		if err != nil {
			return Value{}, err
		}
		chunkLen, err := parseRESPInt(line)
		if err != nil || chunkLen < 0 {
			return Value{}, fmt.Errorf("%w: %q", ErrInvalidStreamChunk, line)
		}
		if chunkLen == 0 {
			return BulkString(sb.String()), nil
		}
		if int64(sb.Len())+chunkLen > MaxBulkSize {
			return Value{}, fmt.Errorf("%w: streamed bulk exceeds max size", ErrInvalidBulkLength)
		}

		chunk, err := r.readBulkPayload(chunkLen)
		if err != nil {
			return Value{}, err
		}
		sb.WriteString(chunk)
	}
}

func (r *Reader) readBulkPayload(length int64) (string, error) {
	if length < 0 || length > MaxBulkSize {
		return "", fmt.Errorf("%w: %d", ErrInvalidBulkLength, length)
	}

	buf := make([]byte, length+2)
	if _, err := io.ReadFull(r.rd, buf); err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return "", ErrUnexpectedEOF
		}
		return "", err
	}
	if buf[length] != '\r' || buf[length+1] != '\n' {
		return "", ErrInvalidCRLF
	}
	return string(buf[:length]), nil
}

func (r *Reader) readArray(depth int) (Value, error) {
	line, err := r.readCRLFLine()
	if err != nil {
		return Value{}, err
	}
	if line == "?" {
		elems, err := r.readStreamedElements(depth)
		if err != nil {
			return Value{}, err
		}
		return Value{Type: TypeArray, Array: elems}, nil
	}

	count, err := parseRESPInt(line)
	if err != nil {
		return Value{}, fmt.Errorf("%w: %v", ErrInvalidArrayLength, err)
	}
	if count == -1 {
		return NullArray(), nil
	}
	elems, err := r.readElements(count, depth)
	if err != nil {
		return Value{}, err
	}
	return Value{Type: TypeArray, Array: elems}, nil
}

func (r *Reader) readNull() (Value, error) {
	line, err := r.readCRLFLine()
	if err != nil {
		return Value{}, err
	}
	if line != "" {
		return Value{}, fmt.Errorf("%w: %q", ErrInvalidNull, line)
	}
	return Null(), nil
}

func (r *Reader) readBoolean() (Value, error) {
	line, err := r.readCRLFLine()
	if err != nil {
		return Value{}, err
	}
	switch line {
	case "t":
		return Boolean(true), nil
	case "f":
		return Boolean(false), nil
	default:
		return Value{}, fmt.Errorf("%w: %q", ErrInvalidBoolean, line)
	}
}

func (r *Reader) readDouble() (Value, error) {
	line, err := r.readCRLFLine()
	if err != nil {
		return Value{}, err
	}
	if line == "" {
		return Value{}, ErrInvalidDouble
	}
	f, err := strconv.ParseFloat(line, 64)
	if err != nil {
		return Value{}, fmt.Errorf("%w: %q", ErrInvalidDouble, line)
	}
	return Double(f), nil
}

func (r *Reader) readBigNumber() (Value, error) {
	line, err := r.readCRLFLine()
	if err != nil {
		return Value{}, err
	}
	if !isValidBigIntLiteral(line) {
		return Value{}, fmt.Errorf("%w: %q", ErrInvalidBigNumber, line)
	}
	n, ok := new(big.Int).SetString(line, 10)
	if !ok {
		return Value{}, fmt.Errorf("%w: %q", ErrInvalidBigNumber, line)
	}
	return Value{Type: TypeBigNumber, BigInt: n}, nil
}

func (r *Reader) readBulkError() (Value, error) {
	line, err := r.readCRLFLine()
	if err != nil {
		return Value{}, err
	}
	length, err := parseRESPInt(line)
	if err != nil {
		return Value{}, fmt.Errorf("%w: %v", ErrInvalidBulkLength, err)
	}
	payload, err := r.readBulkPayload(length)
	if err != nil {
		return Value{}, err
	}
	return BulkError(payload), nil
}

func (r *Reader) readVerbatimString() (Value, error) {
	line, err := r.readCRLFLine()
	if err != nil {
		return Value{}, err
	}
	length, err := parseRESPInt(line)
	if err != nil {
		return Value{}, fmt.Errorf("%w: %v", ErrInvalidVerbatim, err)
	}
	if length < 4 || length > MaxBulkSize {
		return Value{}, fmt.Errorf("%w: length %d", ErrInvalidVerbatim, length)
	}
	payload, err := r.readBulkPayload(length)
	if err != nil {
		return Value{}, err
	}
	if payload[3] != ':' {
		return Value{}, fmt.Errorf("%w: missing ':' separator after encoding", ErrInvalidVerbatim)
	}
	return VerbatimString(payload[:3], payload[4:]), nil
}

func (r *Reader) readMap(depth int) (Value, error) {
	entries, err := r.readMapEntries(depth, true)
	if err != nil {
		return Value{}, err
	}
	return Value{Type: TypeMap, Map: entries}, nil
}

func (r *Reader) readAttribute(depth int) (Value, error) {
	attrs, err := r.readMapEntries(depth, false)
	if err != nil {
		return Value{}, err
	}
	// In RESP3, an attribute block always precedes and annotates the next value.
	val, err := r.readValue(depth + 1)
	if err != nil {
		return Value{}, err
	}
	if len(val.Attrs) > 0 {
		val.Attrs = append(attrs, val.Attrs...)
	} else {
		val.Attrs = attrs
	}
	return val, nil
}

func (r *Reader) readSet(depth int) (Value, error) {
	line, err := r.readCRLFLine()
	if err != nil {
		return Value{}, err
	}
	if line == "?" {
		elems, err := r.readStreamedElements(depth)
		if err != nil {
			return Value{}, err
		}
		return Value{Type: TypeSet, Array: elems}, nil
	}
	count, err := parseRESPInt(line)
	if err != nil {
		return Value{}, fmt.Errorf("%w: %v", ErrInvalidArrayLength, err)
	}
	elems, err := r.readElements(count, depth)
	if err != nil {
		return Value{}, err
	}
	return Value{Type: TypeSet, Array: elems}, nil
}

func (r *Reader) readPush(depth int) (Value, error) {
	line, err := r.readCRLFLine()
	if err != nil {
		return Value{}, err
	}
	count, err := parseRESPInt(line)
	if err != nil {
		return Value{}, fmt.Errorf("%w: %v", ErrInvalidArrayLength, err)
	}
	elems, err := r.readElements(count, depth)
	if err != nil {
		return Value{}, err
	}
	return Value{Type: TypePush, Array: elems}, nil
}

func (r *Reader) readElements(count int64, depth int) ([]Value, error) {
	if count < 0 || count > MaxArrayLen {
		return nil, fmt.Errorf("%w: %d", ErrInvalidArrayLength, count)
	}
	elems := make([]Value, count)
	for i := range elems {
		elem, err := r.readValue(depth + 1)
		if err != nil {
			return nil, err
		}
		elems[i] = elem
	}
	return elems, nil
}

func (r *Reader) readStreamedElements(depth int) ([]Value, error) {
	elems := []Value{}
	for {
		end, err := r.consumeStreamEnd()
		if err != nil {
			return nil, err
		}
		if end {
			return elems, nil
		}
		if len(elems) >= MaxArrayLen {
			return nil, fmt.Errorf("%w: streamed aggregate exceeds max length", ErrInvalidArrayLength)
		}
		elem, err := r.readValue(depth + 1)
		if err != nil {
			return nil, err
		}
		elems = append(elems, elem)
	}
}

func (r *Reader) readMapEntries(depth int, allowStreamed bool) ([]MapEntry, error) {
	line, err := r.readCRLFLine()
	if err != nil {
		return nil, err
	}
	if allowStreamed && line == "?" {
		entries := []MapEntry{}
		for {
			end, err := r.consumeStreamEnd()
			if err != nil {
				return nil, err
			}
			if end {
				return entries, nil
			}
			if len(entries) >= MaxArrayLen {
				return nil, fmt.Errorf("%w: streamed map exceeds max length", ErrInvalidArrayLength)
			}
			k, err := r.readValue(depth + 1)
			if err != nil {
				return nil, err
			}
			v, err := r.readValue(depth + 1)
			if err != nil {
				return nil, err
			}
			entries = append(entries, MapEntry{Key: k, Val: v})
		}
	}

	count, err := parseRESPInt(line)
	if err != nil || count < 0 || count > MaxArrayLen {
		return nil, fmt.Errorf("%w: %q", ErrInvalidArrayLength, line)
	}
	entries := make([]MapEntry, count)
	for i := range entries {
		k, err := r.readValue(depth + 1)
		if err != nil {
			return nil, err
		}
		v, err := r.readValue(depth + 1)
		if err != nil {
			return nil, err
		}
		entries[i] = MapEntry{Key: k, Val: v}
	}
	return entries, nil
}

func (r *Reader) consumeStreamEnd() (bool, error) {
	b, err := r.rd.Peek(1)
	if err != nil {
		if errors.Is(err, io.EOF) {
			return false, ErrUnexpectedEOF
		}
		return false, err
	}
	if b[0] != PrefixStreamEnd {
		return false, nil
	}
	_, _ = r.rd.ReadByte()
	line, err := r.readCRLFLine()
	if err != nil {
		return false, err
	}
	if line != "" {
		return false, ErrInvalidCRLF
	}
	return true, nil
}

// readCRLFLine reads a line terminated by "\r\n" and returns it without the terminator.
func (r *Reader) readCRLFLine() (string, error) {
	line, err := r.rd.ReadSlice('\n')
	if err != nil {
		if errors.Is(err, bufio.ErrBufferFull) {
			var sb strings.Builder
			sb.Write(line)
			for errors.Is(err, bufio.ErrBufferFull) {
				if sb.Len() > MaxInlineSize {
					return "", ErrInlineTooLong
				}
				line, err = r.rd.ReadSlice('\n')
				sb.Write(line)
			}
			if err != nil {
				if errors.Is(err, io.EOF) {
					return "", ErrUnexpectedEOF
				}
				return "", err
			}
			s := sb.String()
			if len(s) < 2 || s[len(s)-2] != '\r' {
				return "", ErrInvalidCRLF
			}
			return s[:len(s)-2], nil
		}
		if errors.Is(err, io.EOF) {
			return "", ErrUnexpectedEOF
		}
		return "", err
	}

	if len(line) < 2 || line[len(line)-2] != '\r' {
		return "", ErrInvalidCRLF
	}
	return string(line[:len(line)-2]), nil
}

// readInline reads a Redis inline command line (terminated by \n or \r\n)
// and splits it into arguments, honoring single and double quotes.
func (r *Reader) readInline() ([]string, error) {
	var sb strings.Builder
	for {
		chunk, err := r.rd.ReadSlice('\n')
		sb.Write(chunk)
		if sb.Len() > MaxInlineSize {
			return nil, ErrInlineTooLong
		}
		if err == nil {
			break
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if errors.Is(err, io.EOF) {
			if sb.Len() == 0 {
				return nil, io.EOF
			}
			break
		}
		return nil, err
	}

	line := strings.TrimRight(sb.String(), "\r\n")
	return splitInlineArgs(line)
}

// splitInlineArgs tokenizes a Redis inline command line.
func splitInlineArgs(line string) ([]string, error) {
	var args []string
	i := 0
	n := len(line)

	for i < n {
		for i < n && (line[i] == ' ' || line[i] == '\t') {
			i++
		}
		if i >= n {
			break
		}

		var arg strings.Builder
		switch line[i] {
		case '"':
			i++
			closed := false
			for i < n {
				c := line[i]
				if c == '\\' && i+1 < n {
					i++
					switch line[i] {
					case 'n':
						arg.WriteByte('\n')
					case 'r':
						arg.WriteByte('\r')
					case 't':
						arg.WriteByte('\t')
					case 'b':
						arg.WriteByte('\b')
					case 'a':
						arg.WriteByte('\a')
					default:
						arg.WriteByte(line[i])
					}
					i++
					continue
				}
				if c == '"' {
					closed = true
					i++
					break
				}
				arg.WriteByte(c)
				i++
			}
			if !closed {
				return nil, ErrUnbalancedQuotes
			}
			if i < n && line[i] != ' ' && line[i] != '\t' {
				return nil, ErrUnbalancedQuotes
			}

		case '\'':
			i++
			closed := false
			for i < n {
				c := line[i]
				if c == '\\' && i+1 < n && line[i+1] == '\'' {
					arg.WriteByte('\'')
					i += 2
					continue
				}
				if c == '\'' {
					closed = true
					i++
					break
				}
				arg.WriteByte(c)
				i++
			}
			if !closed {
				return nil, ErrUnbalancedQuotes
			}
			if i < n && line[i] != ' ' && line[i] != '\t' {
				return nil, ErrUnbalancedQuotes
			}

		default:
			for i < n && line[i] != ' ' && line[i] != '\t' {
				arg.WriteByte(line[i])
				i++
			}
		}

		args = append(args, arg.String())
	}

	return args, nil
}

func parseRESPInt(s string) (int64, error) {
	if len(s) == 0 {
		return 0, ErrInvalidInteger
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%w: %q", ErrInvalidInteger, s)
	}
	return n, nil
}

func isValidBigIntLiteral(s string) bool {
	if len(s) == 0 {
		return false
	}
	i := 0
	if s[0] == '+' || s[0] == '-' {
		i = 1
	}
	if i >= len(s) {
		return false
	}
	for ; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
