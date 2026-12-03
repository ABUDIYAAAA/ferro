// Package resp implements a streaming RESP2 and RESP3 (REdis Serialization
// Protocol) encoder and decoder.
package resp

import (
	"bytes"
	"errors"
	"fmt"
	"math/big"
)

// RESP2 and RESP3 type prefix bytes.
const (
	// RESP2 prefixes
	PrefixSimpleString = '+'
	PrefixError        = '-'
	PrefixInteger      = ':'
	PrefixBulkString   = '$'
	PrefixArray        = '*'

	// RESP3 prefixes
	PrefixNull           = '_'
	PrefixBoolean        = '#'
	PrefixDouble         = ','
	PrefixBigNumber      = '('
	PrefixBulkError      = '!'
	PrefixVerbatimString = '='
	PrefixMap            = '%'
	PrefixAttribute      = '|'
	PrefixSet            = '~'
	PrefixPush           = '>'
	PrefixStreamChunk    = ';'
	PrefixStreamEnd      = '.'
)

// Protocol safety limits matching Redis defaults.
const (
	MaxBulkSize   = 512 * 1024 * 1024 // 512 MiB
	MaxArrayLen   = 1 << 20           // 1,048,576 elements
	MaxInlineSize = 64 * 1024         // 64 KiB
	MaxDepth      = 64                // Maximum nested aggregate depth
)

// Sentinel errors returned by the RESP reader and writer.
var (
	ErrEmptyInput         = errors.New("resp: empty input")
	ErrInvalidType        = errors.New("resp: invalid type prefix")
	ErrInvalidCRLF        = errors.New("resp: expected CRLF terminator")
	ErrInvalidInteger     = errors.New("resp: invalid integer")
	ErrInvalidBulkLength  = errors.New("resp: invalid bulk string length")
	ErrInvalidArrayLength = errors.New("resp: invalid array length")
	ErrInvalidNull        = errors.New("resp: invalid null value")
	ErrInvalidBoolean     = errors.New("resp: invalid boolean value")
	ErrInvalidDouble      = errors.New("resp: invalid double value")
	ErrInvalidBigNumber   = errors.New("resp: invalid big number")
	ErrInvalidVerbatim    = errors.New("resp: invalid verbatim string")
	ErrInvalidStreamChunk = errors.New("resp: invalid streamed string chunk")
	ErrMaxDepthExceeded   = errors.New("resp: maximum nesting depth exceeded")
	ErrInlineTooLong      = errors.New("resp: inline command exceeds maximum length")
	ErrUnbalancedQuotes   = errors.New("resp: unbalanced quotes in inline command")
	ErrUnexpectedEOF      = errors.New("resp: unexpected EOF")
)

// Type identifies the RESP2/RESP3 data type of a Value.
type Type byte

const (
	// RESP2 types
	TypeSimpleString Type = PrefixSimpleString
	TypeError        Type = PrefixError
	TypeInteger      Type = PrefixInteger
	TypeBulkString   Type = PrefixBulkString
	TypeArray        Type = PrefixArray

	// RESP3 types
	TypeNull           Type = PrefixNull
	TypeBoolean        Type = PrefixBoolean
	TypeDouble         Type = PrefixDouble
	TypeBigNumber      Type = PrefixBigNumber
	TypeBulkError      Type = PrefixBulkError
	TypeVerbatimString Type = PrefixVerbatimString
	TypeMap            Type = PrefixMap
	TypeSet            Type = PrefixSet
	TypePush           Type = PrefixPush
)

// String returns a human-readable name for the RESP type.
func (t Type) String() string {
	switch t {
	case TypeSimpleString:
		return "SimpleString"
	case TypeError:
		return "Error"
	case TypeInteger:
		return "Integer"
	case TypeBulkString:
		return "BulkString"
	case TypeArray:
		return "Array"
	case TypeNull:
		return "Null"
	case TypeBoolean:
		return "Boolean"
	case TypeDouble:
		return "Double"
	case TypeBigNumber:
		return "BigNumber"
	case TypeBulkError:
		return "BulkError"
	case TypeVerbatimString:
		return "VerbatimString"
	case TypeMap:
		return "Map"
	case TypeSet:
		return "Set"
	case TypePush:
		return "Push"
	default:
		return fmt.Sprintf("Unknown(%q)", byte(t))
	}
}

// MapEntry represents a single key-value pair in a RESP3 Map or Attribute block.
// Using a slice of MapEntry preserves wire order and allows any RESP Value as a key.
type MapEntry struct {
	Key Value
	Val Value
}

// Value represents a single RESP2 or RESP3 protocol value.
type Value struct {
	Type   Type
	Str    string     // SimpleString, Error, BulkString, BulkError, VerbatimString.
	Format string     // 3-byte encoding tag for VerbatimString (e.g. "txt", "mkd").
	Int    int64      // Integer.
	Bool   bool       // Boolean (RESP3).
	Float  float64    // Double (RESP3).
	BigInt *big.Int   // BigNumber (RESP3).
	Array  []Value    // Array, Set, Push.
	Map    []MapEntry // Map (RESP3).
	Attrs  []MapEntry // Optional RESP3 Attributes attached to this value.
	Null   bool       // True for RESP3 Null (_), RESP2 Null Bulk String ($-1), and Null Array (*-1).
}

// WithAttrs returns a copy of v with RESP3 attributes attached.
func (v Value) WithAttrs(attrs ...MapEntry) Value {
	v.Attrs = attrs
	return v
}

// SimpleString constructs a RESP Simple String value (+str\r\n).
func SimpleString(s string) Value {
	return Value{Type: TypeSimpleString, Str: s}
}

// Error constructs a RESP Simple Error value (-msg\r\n).
func Error(msg string) Value {
	return Value{Type: TypeError, Str: msg}
}

// Errorf constructs a formatted RESP Simple Error value.
func Errorf(format string, args ...any) Value {
	return Error(fmt.Sprintf(format, args...))
}

// Integer constructs a RESP Integer value (:n\r\n).
func Integer(n int64) Value {
	return Value{Type: TypeInteger, Int: n}
}

// BulkString constructs a RESP Bulk String value ($len\r\nstr\r\n).
func BulkString(s string) Value {
	return Value{Type: TypeBulkString, Str: s}
}

// NullBulkString constructs a RESP2 Null Bulk String value ($-1\r\n).
func NullBulkString() Value {
	return Value{Type: TypeBulkString, Null: true}
}

// Array constructs a RESP Array value (*len\r\n...).
func Array(elems ...Value) Value {
	if elems == nil {
		elems = []Value{}
	}
	return Value{Type: TypeArray, Array: elems}
}

// NullArray constructs a RESP2 Null Array value (*-1\r\n).
func NullArray() Value {
	return Value{Type: TypeArray, Null: true}
}

// Null constructs a RESP3 Null value (_\r\n).
func Null() Value {
	return Value{Type: TypeNull, Null: true}
}

// Boolean constructs a RESP3 Boolean value (#t\r\n or #f\r\n).
func Boolean(b bool) Value {
	return Value{Type: TypeBoolean, Bool: b}
}

// Double constructs a RESP3 Double value (,f\r\n).
func Double(f float64) Value {
	return Value{Type: TypeDouble, Float: f}
}

// BigNumber constructs a RESP3 Big Number value ((n\r\n).
func BigNumber(n *big.Int) Value {
	var cp *big.Int
	if n != nil {
		cp = new(big.Int).Set(n)
	}
	return Value{Type: TypeBigNumber, BigInt: cp}
}

// BulkError constructs a RESP3 Bulk Error value (!len\r\nmsg\r\n).
func BulkError(msg string) Value {
	return Value{Type: TypeBulkError, Str: msg}
}

// VerbatimString constructs a RESP3 Verbatim String value (=len\r\nfmt:data\r\n).
// format must be exactly 3 bytes (e.g. "txt", "mkd").
func VerbatimString(format, data string) Value {
	return Value{Type: TypeVerbatimString, Format: format, Str: data}
}

// Map constructs a RESP3 Map value (%len\r\n...).
func Map(entries ...MapEntry) Value {
	if entries == nil {
		entries = []MapEntry{}
	}
	return Value{Type: TypeMap, Map: entries}
}

// Set constructs a RESP3 Set value (~len\r\n...).
func Set(elems ...Value) Value {
	if elems == nil {
		elems = []Value{}
	}
	return Value{Type: TypeSet, Array: elems}
}

// Push constructs a RESP3 Push value (>len\r\n...).
func Push(elems ...Value) Value {
	if elems == nil {
		elems = []Value{}
	}
	return Value{Type: TypePush, Array: elems}
}

// Common pre-built RESP responses.
var (
	OK   = SimpleString("OK")
	PONG = SimpleString("PONG")
)

// Decode parses a single RESP2/RESP3 value from a byte slice.
func Decode(data []byte) (Value, error) {
	if len(data) == 0 {
		return Value{}, ErrEmptyInput
	}
	return NewReader(bytes.NewReader(data)).ReadValue()
}

// Encode serializes a single RESP2/RESP3 value into a byte slice.
func Encode(v Value) ([]byte, error) {
	var buf bytes.Buffer
	w := NewWriter(&buf)
	if err := w.WriteValue(v); err != nil {
		return nil, err
	}
	if err := w.Flush(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
