package resp_test

import (
	"bytes"
	"errors"
	"io"
	"math"
	"math/big"
	"reflect"
	"strings"
	"testing"

	"github.com/ABUDIYAAAA/ferro/internal/resp"
)

func TestDecodeSimpleString(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"+OK\r\n", "OK"},
		{"+\r\n", ""},
		{"+hello world\r\n", "hello world"},
	}

	for _, tc := range tests {
		got, err := resp.Decode([]byte(tc.input))
		if err != nil {
			t.Fatalf("Decode(%q) unexpected error: %v", tc.input, err)
		}
		want := resp.SimpleString(tc.want)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("Decode(%q) = %+v, want %+v", tc.input, got, want)
		}
	}
}

func TestDecodeError(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"-ERR unknown command\r\n", "ERR unknown command"},
		{"-WRONGTYPE Operation against a key holding the wrong kind of value\r\n", "WRONGTYPE Operation against a key holding the wrong kind of value"},
		{"-\r\n", ""},
	}

	for _, tc := range tests {
		got, err := resp.Decode([]byte(tc.input))
		if err != nil {
			t.Fatalf("Decode(%q) unexpected error: %v", tc.input, err)
		}
		want := resp.Error(tc.want)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("Decode(%q) = %+v, want %+v", tc.input, got, want)
		}
	}
}

func TestDecodeInteger(t *testing.T) {
	tests := []struct {
		input string
		want  int64
	}{
		{":0\r\n", 0},
		{":1000\r\n", 1000},
		{":+42\r\n", 42},
		{":-42\r\n", -42},
		{":9223372036854775807\r\n", math.MaxInt64},
		{":-9223372036854775808\r\n", math.MinInt64},
	}

	for _, tc := range tests {
		got, err := resp.Decode([]byte(tc.input))
		if err != nil {
			t.Fatalf("Decode(%q) unexpected error: %v", tc.input, err)
		}
		want := resp.Integer(tc.want)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("Decode(%q) = %+v, want %+v", tc.input, got, want)
		}
	}
}

func TestDecodeBulkString(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  resp.Value
	}{
		{"normal", "$5\r\nhello\r\n", resp.BulkString("hello")},
		{"empty", "$0\r\n\r\n", resp.BulkString("")},
		{"null", "$-1\r\n", resp.NullBulkString()},
		{"binary_safe_crlf_and_nul", "$9\r\nhi\r\n\x00test\r\n", resp.BulkString("hi\r\n\x00test")},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := resp.Decode([]byte(tc.input))
			if err != nil {
				t.Fatalf("Decode(%q) unexpected error: %v", tc.input, err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Decode(%q) = %+v, want %+v", tc.input, got, tc.want)
			}
		})
	}
}

func TestDecodeArray(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  resp.Value
	}{
		{
			name:  "empty",
			input: "*0\r\n",
			want:  resp.Array(),
		},
		{
			name:  "null",
			input: "*-1\r\n",
			want:  resp.NullArray(),
		},
		{
			name:  "bulk_strings",
			input: "*2\r\n$5\r\nhello\r\n$5\r\nworld\r\n",
			want:  resp.Array(resp.BulkString("hello"), resp.BulkString("world")),
		},
		{
			name:  "mixed_with_null",
			input: "*3\r\n:1\r\n$-1\r\n$5\r\nhello\r\n",
			want:  resp.Array(resp.Integer(1), resp.NullBulkString(), resp.BulkString("hello")),
		},
		{
			name:  "nested",
			input: "*2\r\n*3\r\n:1\r\n:2\r\n:3\r\n*2\r\n+Hello\r\n-World\r\n",
			want: resp.Array(
				resp.Array(resp.Integer(1), resp.Integer(2), resp.Integer(3)),
				resp.Array(resp.SimpleString("Hello"), resp.Error("World")),
			),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := resp.Decode([]byte(tc.input))
			if err != nil {
				t.Fatalf("Decode(%q) unexpected error: %v", tc.input, err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Decode(%q) = %+v, want %+v", tc.input, got, tc.want)
			}
		})
	}
}

func TestDecodeRESP3Scalars(t *testing.T) {
	bigVal, _ := new(big.Int).SetString("3492890328409238509324850943850943825024385", 10)
	negBigVal, _ := new(big.Int).SetString("-999999999999999999999999999999", 10)

	tests := []struct {
		name  string
		input string
		want  resp.Value
	}{
		{"null", "_\r\n", resp.Null()},
		{"bool_true", "#t\r\n", resp.Boolean(true)},
		{"bool_false", "#f\r\n", resp.Boolean(false)},
		{"double_decimal", ",1.23\r\n", resp.Double(1.23)},
		{"double_int", ",10\r\n", resp.Double(10)},
		{"double_sci", ",-1.5e-3\r\n", resp.Double(-0.0015)},
		{"double_pos_inf", ",inf\r\n", resp.Double(math.Inf(1))},
		{"double_neg_inf", ",-inf\r\n", resp.Double(math.Inf(-1))},
		{"big_number", "(3492890328409238509324850943850943825024385\r\n", resp.BigNumber(bigVal)},
		{"neg_big_number", "(-999999999999999999999999999999\r\n", resp.BigNumber(negBigVal)},
		{"bulk_error", "!21\r\nSYNTAX invalid syntax\r\n", resp.BulkError("SYNTAX invalid syntax")},
		{"bulk_error_multiline", "!11\r\nERR line1\r\n\r\n", resp.BulkError("ERR line1\r\n")},
		{"verbatim_txt", "=15\r\ntxt:Some string\r\n", resp.VerbatimString("txt", "Some string")},
		{"verbatim_empty_body", "=4\r\nmkd:\r\n", resp.VerbatimString("mkd", "")},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := resp.Decode([]byte(tc.input))
			if err != nil {
				t.Fatalf("Decode(%q) unexpected error: %v", tc.input, err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Decode(%q) = %+v, want %+v", tc.input, got, tc.want)
			}
		})
	}

	// NaN cannot be compared with reflect.DeepEqual.
	t.Run("double_nan", func(t *testing.T) {
		got, err := resp.Decode([]byte(",nan\r\n"))
		if err != nil {
			t.Fatalf("Decode nan error: %v", err)
		}
		if got.Type != resp.TypeDouble || !math.IsNaN(got.Float) {
			t.Errorf("got %+v, want NaN Double", got)
		}
	})
}

func TestDecodeRESP3AggregatesAndAttributes(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  resp.Value
	}{
		{
			name:  "map",
			input: "%2\r\n+first\r\n:1\r\n+second\r\n:2\r\n",
			want: resp.Map(
				resp.MapEntry{Key: resp.SimpleString("first"), Val: resp.Integer(1)},
				resp.MapEntry{Key: resp.SimpleString("second"), Val: resp.Integer(2)},
			),
		},
		{
			name:  "empty_map",
			input: "%0\r\n",
			want:  resp.Map(),
		},
		{
			name:  "set",
			input: "~3\r\n+orange\r\n+apple\r\n#t\r\n",
			want:  resp.Set(resp.SimpleString("orange"), resp.SimpleString("apple"), resp.Boolean(true)),
		},
		{
			name:  "push",
			input: ">3\r\n$7\r\nmessage\r\n$4\r\nnews\r\n$5\r\nhello\r\n",
			want:  resp.Push(resp.BulkString("message"), resp.BulkString("news"), resp.BulkString("hello")),
		},
		{
			name:  "attribute_attached_to_value",
			input: "|1\r\n+key-popularity\r\n%2\r\n$1\r\na\r\n,0.1923\r\n$1\r\nb\r\n,0.0012\r\n*2\r\n:2039123\r\n:9543892\r\n",
			want: resp.Array(resp.Integer(2039123), resp.Integer(9543892)).WithAttrs(
				resp.MapEntry{
					Key: resp.SimpleString("key-popularity"),
					Val: resp.Map(
						resp.MapEntry{Key: resp.BulkString("a"), Val: resp.Double(0.1923)},
						resp.MapEntry{Key: resp.BulkString("b"), Val: resp.Double(0.0012)},
					),
				},
			),
		},
		{
			name:  "chained_attributes",
			input: "|1\r\n+a\r\n:1\r\n|1\r\n+b\r\n:2\r\n+OK\r\n",
			want: resp.SimpleString("OK").WithAttrs(
				resp.MapEntry{Key: resp.SimpleString("a"), Val: resp.Integer(1)},
				resp.MapEntry{Key: resp.SimpleString("b"), Val: resp.Integer(2)},
			),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := resp.Decode([]byte(tc.input))
			if err != nil {
				t.Fatalf("Decode(%q) unexpected error: %v", tc.input, err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Decode(%q) =\n got: %+v\nwant: %+v", tc.input, got, tc.want)
			}
		})
	}
}

func TestDecodeRESP3Streamed(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  resp.Value
	}{
		{
			name:  "streamed_bulk_string",
			input: "$?\r\n;4\r\nHell\r\n;5\r\no wor\r\n;2\r\nld\r\n;0\r\n",
			want:  resp.BulkString("Hello world"),
		},
		{
			name:  "streamed_bulk_empty",
			input: "$?\r\n;0\r\n",
			want:  resp.BulkString(""),
		},
		{
			name:  "streamed_array",
			input: "*?\r\n:1\r\n:2\r\n:3\r\n.\r\n",
			want:  resp.Array(resp.Integer(1), resp.Integer(2), resp.Integer(3)),
		},
		{
			name:  "streamed_set",
			input: "~?\r\n+a\r\n+b\r\n.\r\n",
			want:  resp.Set(resp.SimpleString("a"), resp.SimpleString("b")),
		},
		{
			name:  "streamed_map",
			input: "%?\r\n+a\r\n:1\r\n+b\r\n:2\r\n.\r\n",
			want: resp.Map(
				resp.MapEntry{Key: resp.SimpleString("a"), Val: resp.Integer(1)},
				resp.MapEntry{Key: resp.SimpleString("b"), Val: resp.Integer(2)},
			),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := resp.Decode([]byte(tc.input))
			if err != nil {
				t.Fatalf("Decode(%q) unexpected error: %v", tc.input, err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Decode(%q) = %+v, want %+v", tc.input, got, tc.want)
			}
		})
	}
}

func TestDecodeErrors(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantErr error
	}{
		{"empty", "", resp.ErrEmptyInput},
		{"unknown_prefix", "?foo\r\n", resp.ErrInvalidType},
		{"missing_cr", "+OK\n", resp.ErrInvalidCRLF},
		{"truncated_simple", "+OK", resp.ErrUnexpectedEOF},
		{"bad_integer", ":abc\r\n", resp.ErrInvalidInteger},
		{"empty_integer", ":\r\n", resp.ErrInvalidInteger},
		{"overflow_integer", ":999999999999999999999999\r\n", resp.ErrInvalidInteger},
		{"negative_bulk_len", "$-2\r\n", resp.ErrInvalidBulkLength},
		{"truncated_bulk", "$5\r\nhel", resp.ErrUnexpectedEOF},
		{"bulk_bad_crlf", "$5\r\nhelloXX", resp.ErrInvalidCRLF},
		{"negative_array_len", "*-2\r\n", resp.ErrInvalidArrayLength},
		{"truncated_array", "*2\r\n+OK\r\n", resp.ErrUnexpectedEOF},
		{"max_depth", strings.Repeat("*1\r\n", resp.MaxDepth+2) + "+OK\r\n", resp.ErrMaxDepthExceeded},
		// RESP3 errors
		{"bad_null", "_extra\r\n", resp.ErrInvalidNull},
		{"bad_bool", "#true\r\n", resp.ErrInvalidBoolean},
		{"bad_double", ",notanumber\r\n", resp.ErrInvalidDouble},
		{"bad_bignum", "(123abc\r\n", resp.ErrInvalidBigNumber},
		{"empty_bignum", "(-\r\n", resp.ErrInvalidBigNumber},
		{"bad_verbatim_short", "=3\r\ntxt\r\n", resp.ErrInvalidVerbatim},
		{"bad_verbatim_no_colon", "=8\r\ntxt-data\r\n", resp.ErrInvalidVerbatim},
		{"bad_stream_chunk_prefix", "$?\r\n+bad\r\n", resp.ErrInvalidStreamChunk},
		{"dangling_attribute", "|1\r\n+k\r\n:1\r\n", resp.ErrUnexpectedEOF},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := resp.Decode([]byte(tc.input))
			if !errors.Is(err, tc.wantErr) {
				t.Errorf("Decode(%q) error = %v, want %v", tc.input, err, tc.wantErr)
			}
		})
	}
}

func TestEncodeAndRoundTrip(t *testing.T) {
	bigVal, _ := new(big.Int).SetString("123456789012345678901234567890", 10)

	values := []resp.Value{
		// RESP2
		resp.SimpleString("OK"),
		resp.Error("ERR something went wrong"),
		resp.Integer(0),
		resp.Integer(-12345),
		resp.Integer(math.MaxInt64),
		resp.BulkString("hello"),
		resp.BulkString(""),
		resp.BulkString("binary\r\n\x00data"),
		resp.NullBulkString(),
		resp.Array(),
		resp.NullArray(),
		resp.Array(
			resp.BulkString("SET"),
			resp.BulkString("key"),
			resp.BulkString("val"),
			resp.Integer(42),
			resp.NullBulkString(),
			resp.Array(resp.SimpleString("nested")),
		),
		// RESP3
		resp.Null(),
		resp.Boolean(true),
		resp.Boolean(false),
		resp.Double(3.14159),
		resp.Double(math.Inf(1)),
		resp.Double(math.Inf(-1)),
		resp.BigNumber(bigVal),
		resp.BulkError("ERR\r\nmultiline"),
		resp.VerbatimString("txt", "Some verbatim\r\ntext"),
		resp.Map(
			resp.MapEntry{Key: resp.BulkString("k1"), Val: resp.Integer(1)},
			resp.MapEntry{Key: resp.Integer(2), Val: resp.Boolean(true)},
		),
		resp.Set(resp.BulkString("a"), resp.BulkString("b")),
		resp.Push(resp.BulkString("pubsub"), resp.BulkString("chan"), resp.BulkString("msg")),
		resp.SimpleString("OK").WithAttrs(
			resp.MapEntry{Key: resp.SimpleString("ttl"), Val: resp.Integer(60)},
		),
	}

	for _, want := range values {
		encoded, err := resp.Encode(want)
		if err != nil {
			t.Fatalf("Encode(%+v) error: %v", want, err)
		}
		got, err := resp.Decode(encoded)
		if err != nil {
			t.Fatalf("Decode(%q) error: %v", encoded, err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("round-trip mismatch:\n got: %+v\nwant: %+v\nwire: %q", got, want, encoded)
		}
	}

	// NaN round-trip
	encodedNaN, err := resp.Encode(resp.Double(math.NaN()))
	if err != nil {
		t.Fatalf("Encode(NaN) error: %v", err)
	}
	if string(encodedNaN) != ",nan\r\n" {
		t.Errorf("Encode(NaN) = %q, want \",nan\\r\\n\"", encodedNaN)
	}
}

func TestEncodeValidationErrors(t *testing.T) {
	if _, err := resp.Encode(resp.SimpleString("bad\r\nline")); !errors.Is(err, resp.ErrInvalidCRLF) {
		t.Errorf("expected ErrInvalidCRLF, got %v", err)
	}
	if _, err := resp.Encode(resp.Error("bad\nline")); !errors.Is(err, resp.ErrInvalidCRLF) {
		t.Errorf("expected ErrInvalidCRLF, got %v", err)
	}
	if _, err := resp.Encode(resp.BigNumber(nil)); !errors.Is(err, resp.ErrInvalidBigNumber) {
		t.Errorf("expected ErrInvalidBigNumber, got %v", err)
	}
	if _, err := resp.Encode(resp.VerbatimString("toolong", "hi")); !errors.Is(err, resp.ErrInvalidVerbatim) {
		t.Errorf("expected ErrInvalidVerbatim, got %v", err)
	}
}

func TestReadCommandMultibulkAndInline(t *testing.T) {
	stream := strings.Join([]string{
		"*1\r\n$4\r\nPING\r\n",
		"\r\n",
		"SET mykey \"hello world\"\r\n",
		"ECHO 'single quoted \\'text\\''\r\n",
		"*2\r\n$3\r\nGET\r\n$5\r\nmykey\r\n",
	}, "")

	r := resp.NewReader(strings.NewReader(stream))

	wantCmds := [][]string{
		{"PING"},
		{"SET", "mykey", "hello world"},
		{"ECHO", "single quoted 'text'"},
		{"GET", "mykey"},
	}

	for i, want := range wantCmds {
		got, err := r.ReadCommand()
		if err != nil {
			t.Fatalf("command %d: unexpected error: %v", i, err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("command %d: got %q, want %q", i, got, want)
		}
	}

	if _, err := r.ReadCommand(); !errors.Is(err, io.EOF) {
		t.Errorf("expected io.EOF at end of stream, got %v", err)
	}
}

func TestReadCommandUnbalancedQuotes(t *testing.T) {
	r := resp.NewReader(strings.NewReader("SET key \"unterminated\r\n"))
	if _, err := r.ReadCommand(); !errors.Is(err, resp.ErrUnbalancedQuotes) {
		t.Errorf("expected ErrUnbalancedQuotes, got %v", err)
	}
}

func BenchmarkDecodeArray(b *testing.B) {
	payload := []byte("*3\r\n$3\r\nSET\r\n$7\r\nmy:key1\r\n$11\r\nhello world\r\n")
	b.ReportAllocs()
	for b.Loop() {
		if _, err := resp.Decode(payload); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkEncodeArray(b *testing.B) {
	val := resp.Array(
		resp.BulkString("SET"),
		resp.BulkString("my:key1"),
		resp.BulkString("hello world"),
	)
	var buf bytes.Buffer
	w := resp.NewWriter(&buf)
	b.ReportAllocs()
	for b.Loop() {
		buf.Reset()
		if err := w.WriteValue(val); err != nil {
			b.Fatal(err)
		}
		if err := w.Flush(); err != nil {
			b.Fatal(err)
		}
	}
}
