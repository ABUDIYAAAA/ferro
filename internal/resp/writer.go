package resp

import (
	"bufio"
	"fmt"
	"io"
	"math"
	"strconv"
)

const defaultWriterBufSize = 4096

// Writer encodes RESP2 and RESP3 values onto a buffered io.Writer.
type Writer struct {
	wr  *bufio.Writer
	num []byte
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
func (w *Writer) WriteValue(v Value) error {
	if len(v.Attrs) > 0 {
		if err := w.writeMapEntries(PrefixAttribute, v.Attrs); err != nil {
			return err
		}
	}

	switch v.Type {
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
	_ = w.wr.WriteByte(prefix)
	_, _ = w.wr.WriteString(s)
	_, err := w.wr.WriteString("\r\n")
	return err
}

func (w *Writer) writeInteger(n int64) error {
	_ = w.wr.WriteByte(PrefixInteger)
	w.num = strconv.AppendInt(w.num[:0], n, 10)
	_, _ = w.wr.Write(w.num)
	_, err := w.wr.WriteString("\r\n")
	return err
}

func (w *Writer) writeDouble(f float64) error {
	_ = w.wr.WriteByte(PrefixDouble)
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
	_, _ = w.wr.Write(w.num)
	_, err := w.wr.WriteString("\r\n")
	return err
}

func (w *Writer) writeBulk(prefix byte, s string) error {
	_ = w.wr.WriteByte(prefix)
	w.num = strconv.AppendInt(w.num[:0], int64(len(s)), 10)
	_, _ = w.wr.Write(w.num)
	_, _ = w.wr.WriteString("\r\n")
	_, _ = w.wr.WriteString(s)
	_, err := w.wr.WriteString("\r\n")
	return err
}

func (w *Writer) writeVerbatim(format, data string) error {
	_ = w.wr.WriteByte(PrefixVerbatimString)
	w.num = strconv.AppendInt(w.num[:0], int64(len(data)+4), 10)
	_, _ = w.wr.Write(w.num)
	_, _ = w.wr.WriteString("\r\n")
	_, _ = w.wr.WriteString(format)
	_ = w.wr.WriteByte(':')
	_, _ = w.wr.WriteString(data)
	_, err := w.wr.WriteString("\r\n")
	return err
}

func (w *Writer) writeAggregate(prefix byte, elems []Value) error {
	_ = w.wr.WriteByte(prefix)
	w.num = strconv.AppendInt(w.num[:0], int64(len(elems)), 10)
	_, _ = w.wr.Write(w.num)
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
	_ = w.wr.WriteByte(prefix)
	w.num = strconv.AppendInt(w.num[:0], int64(len(entries)), 10)
	_, _ = w.wr.Write(w.num)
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
