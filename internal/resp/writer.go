package resp

import (
	"bufio"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
)

const defaultWriterBufSize = 4096

// Writer encodes RESP2 and RESP3 values onto a buffered io.Writer.
type Writer struct {
	wr  *bufio.Writer
	num []byte // scratch buffer for numeric formatting
}

// NewWriter wraps w in a RESP Writer.
func NewWriter(w io.Writer) *Writer {
	bw, ok := w.(*bufio.Writer)
	if !ok {
		bw = bufio.NewWriterSize(w, defaultWriterBufSize)
	}
	return &Writer{
		wr:  bw,
		num: make([]byte, 0, 32),
	}
}

// Flush writes any buffered data to the underlying io.Writer.
func (w *Writer) Flush() error {
	return w.wr.Flush()
}

// WriteValue encodes v into the buffer according to the RESP2/RESP3 specification.
// Callers must call Flush to ensure bytes are written to the underlying writer.
func (w *Writer) WriteValue(v Value) error {
	if len(v.Attrs) > 0 {
		if err := w.writeMapEntries(PrefixAttribute, v.Attrs); err != nil {
			return err
		}
	}

	switch v.Type {
	// RESP2 types
	case TypeSimpleString:
		return w.writeSimple(PrefixSimpleString, v.Str)
	case TypeError:
		return w.writeSimple(PrefixError, v.Str)
	case TypeInteger:
		return w.writeInteger(v.Int)
	case TypeBulkString:
		if v.Null {
			_, err := w.wr.WriteString("$-1\r\n")
			return err
		}
		return w.writeBulk(PrefixBulkString, v.Str)
	case TypeArray:
		if v.Null {
			_, err := w.wr.WriteString("*-1\r\n")
			return err
		}
		return w.writeAggregate(PrefixArray, v.Array)

	// RESP3 types
	case TypeNull:
		_, err := w.wr.WriteString("_\r\n")
		return err
	case TypeBoolean:
		if v.Bool {
			_, err := w.wr.WriteString("#t\r\n")
			return err
		}
		_, err := w.wr.WriteString("#f\r\n")
		return err
	case TypeDouble:
		return w.writeDouble(v.Float)
	case TypeBigNumber:
		if v.BigInt == nil {
			return ErrInvalidBigNumber
		}
		return w.writeSimple(PrefixBigNumber, v.BigInt.String())
	case TypeBulkError:
		return w.writeBulk(PrefixBulkError, v.Str)
	case TypeVerbatimString:
		return w.writeVerbatim(v.Format, v.Str)
	case TypeMap:
		return w.writeMapEntries(PrefixMap, v.Map)
	case TypeSet:
		return w.writeAggregate(PrefixSet, v.Array)
	case TypePush:
		return w.writeAggregate(PrefixPush, v.Array)

	default:
		return fmt.Errorf("%w: %v", ErrInvalidType, v.Type)
	}
}

func (w *Writer) writeSimple(prefix byte, s string) error {
	// Simple strings, errors, and big numbers must not contain CR or LF.
	if strings.ContainsAny(s, "\r\n") {
		return fmt.Errorf("%w: simple value contains CR or LF", ErrInvalidCRLF)
	}
	if err := w.wr.WriteByte(prefix); err != nil {
		return err
	}
	if _, err := w.wr.WriteString(s); err != nil {
		return err
	}
	_, err := w.wr.WriteString("\r\n")
	return err
}

func (w *Writer) writeInteger(n int64) error {
	if err := w.wr.WriteByte(PrefixInteger); err != nil {
		return err
	}
	w.num = strconv.AppendInt(w.num[:0], n, 10)
	if _, err := w.wr.Write(w.num); err != nil {
		return err
	}
	_, err := w.wr.WriteString("\r\n")
	return err
}

func (w *Writer) writeDouble(f float64) error {
	if err := w.wr.WriteByte(PrefixDouble); err != nil {
		return err
	}
	switch {
	case math.IsInf(f, 1):
		_, err := w.wr.WriteString("inf\r\n")
		return err
	case math.IsInf(f, -1):
		_, err := w.wr.WriteString("-inf\r\n")
		return err
	case math.IsNaN(f):
		_, err := w.wr.WriteString("nan\r\n")
		return err
	}
	w.num = strconv.AppendFloat(w.num[:0], f, 'g', -1, 64)
	if _, err := w.wr.Write(w.num); err != nil {
		return err
	}
	_, err := w.wr.WriteString("\r\n")
	return err
}

func (w *Writer) writeBulk(prefix byte, s string) error {
	if err := w.wr.WriteByte(prefix); err != nil {
		return err
	}
	w.num = strconv.AppendInt(w.num[:0], int64(len(s)), 10)
	if _, err := w.wr.Write(w.num); err != nil {
		return err
	}
	if _, err := w.wr.WriteString("\r\n"); err != nil {
		return err
	}
	if _, err := w.wr.WriteString(s); err != nil {
		return err
	}
	_, err := w.wr.WriteString("\r\n")
	return err
}

func (w *Writer) writeVerbatim(format, data string) error {
	if len(format) != 3 {
		return fmt.Errorf("%w: format must be 3 bytes, got %q", ErrInvalidVerbatim, format)
	}
	if err := w.wr.WriteByte(PrefixVerbatimString); err != nil {
		return err
	}
	w.num = strconv.AppendInt(w.num[:0], int64(len(data)+4), 10)
	if _, err := w.wr.Write(w.num); err != nil {
		return err
	}
	if _, err := w.wr.WriteString("\r\n"); err != nil {
		return err
	}
	if _, err := w.wr.WriteString(format); err != nil {
		return err
	}
	if err := w.wr.WriteByte(':'); err != nil {
		return err
	}
	if _, err := w.wr.WriteString(data); err != nil {
		return err
	}
	_, err := w.wr.WriteString("\r\n")
	return err
}

func (w *Writer) writeAggregate(prefix byte, elems []Value) error {
	if err := w.wr.WriteByte(prefix); err != nil {
		return err
	}
	w.num = strconv.AppendInt(w.num[:0], int64(len(elems)), 10)
	if _, err := w.wr.Write(w.num); err != nil {
		return err
	}
	if _, err := w.wr.WriteString("\r\n"); err != nil {
		return err
	}
	for _, elem := range elems {
		if err := w.WriteValue(elem); err != nil {
			return err
		}
	}
	return nil
}

func (w *Writer) writeMapEntries(prefix byte, entries []MapEntry) error {
	if err := w.wr.WriteByte(prefix); err != nil {
		return err
	}
	w.num = strconv.AppendInt(w.num[:0], int64(len(entries)), 10)
	if _, err := w.wr.Write(w.num); err != nil {
		return err
	}
	if _, err := w.wr.WriteString("\r\n"); err != nil {
		return err
	}
	for _, entry := range entries {
		if err := w.WriteValue(entry.Key); err != nil {
			return err
		}
		if err := w.WriteValue(entry.Val); err != nil {
			return err
		}
	}
	return nil
}
