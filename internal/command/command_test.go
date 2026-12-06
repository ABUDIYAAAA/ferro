package command_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/ABUDIYAAAA/ferro/internal/command"
	"github.com/ABUDIYAAAA/ferro/internal/resp"
	"github.com/ABUDIYAAAA/ferro/internal/store"
)

func TestParseAndTypedArgs(t *testing.T) {
	if _, err := command.Parse(nil); !errors.Is(err, command.ErrEmptyCommand) {
		t.Fatalf("Parse(nil) error = %v, want ErrEmptyCommand", err)
	}

	cmd, err := command.Parse([]string{"ping", "hello", "42", "3.14"})
	if err != nil {
		t.Fatalf("Parse unexpected error: %v", err)
	}
	if cmd.Name != command.Ping {
		t.Errorf("Name = %q, want %q", cmd.Name, command.Ping)
	}
	if cmd.RawName != "ping" {
		t.Errorf("RawName = %q, want \"ping\"", cmd.RawName)
	}
	if cmd.Args.Len() != 3 {
		t.Fatalf("Args.Len() = %d, want 3", cmd.Args.Len())
	}

	if cmd.Args[0] != "hello" {
		t.Errorf("Args[0] = %q, want \"hello\"", cmd.Args[0])
	}
	if n, err := cmd.Args.Int64(1); err != nil || n != 42 {
		t.Errorf("Args.Int64(1) = (%d, %v), want (42, nil)", n, err)
	}
	if f, err := cmd.Args.Float64(2); err != nil || f != 3.14 {
		t.Errorf("Args.Float64(2) = (%f, %v), want (3.14, nil)", f, err)
	}

	if _, err := cmd.Args.Int64(0); !errors.Is(err, command.ErrInvalidArg) {
		t.Errorf("Args.Int64(0) error = %v, want ErrInvalidArg", err)
	}
	if _, err := cmd.Args.Float64(0); !errors.Is(err, command.ErrInvalidArg) {
		t.Errorf("Args.Float64(0) error = %v, want ErrInvalidArg", err)
	}
}

func TestPingCommand(t *testing.T) {
	router := command.NewDefaultRouter(store.New())
	ctx := context.Background()

	tests := []struct {
		name string
		raw  []string
		want resp.Value
	}{
		{
			name: "no_args",
			raw:  []string{"PING"},
			want: resp.PONG,
		},
		{
			name: "lowercase_no_args",
			raw:  []string{"ping"},
			want: resp.PONG,
		},
		{
			name: "with_message",
			raw:  []string{"PING", "hello world"},
			want: resp.BulkString("hello world"),
		},
		{
			name: "with_binary_message",
			raw:  []string{"PING", "hi\r\n\x00there"},
			want: resp.BulkString("hi\r\n\x00there"),
		},
		{
			name: "too_many_args",
			raw:  []string{"PING", "a", "b"},
			want: resp.Error("ERR wrong number of arguments for 'ping' command"),
		},
		{
			name: "unknown_command",
			raw:  []string{"FOOBAR"},
			want: resp.Error("ERR unknown command 'FOOBAR'"),
		},
		{
			name: "empty_command",
			raw:  []string{},
			want: resp.Error("ERR empty command"),
		},
		{
			name: "echo_message",
			raw:  []string{"ECHO", "hello ferro"},
			want: resp.BulkString("hello ferro"),
		},
		{
			name: "echo_missing_arg",
			raw:  []string{"ECHO"},
			want: resp.Error("ERR wrong number of arguments for 'echo' command"),
		},
		{
			name: "echo_too_many_args",
			raw:  []string{"ECHO", "a", "b"},
			want: resp.Error("ERR wrong number of arguments for 'echo' command"),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := router.Execute(ctx, tc.raw)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Execute(%q) = %+v, want %+v", tc.raw, got, tc.want)
			}
		})
	}
}

func TestGetSetTTLCommands(t *testing.T) {
	router := command.NewDefaultRouter(store.New())
	ctx := context.Background()

	// Missing key
	if got := router.Execute(ctx, []string{"GET", "foo"}); !reflect.DeepEqual(got, resp.NullBulkString()) {
		t.Fatalf("GET missing = %+v, want NullBulkString", got)
	}
	if got := router.Execute(ctx, []string{"TTL", "foo"}); !reflect.DeepEqual(got, resp.Integer(-2)) {
		t.Fatalf("TTL missing = %+v, want -2", got)
	}

	// Plain SET + GET + TTL (-1)
	if got := router.Execute(ctx, []string{"SET", "foo", "bar"}); !reflect.DeepEqual(got, resp.OK) {
		t.Fatalf("SET = %+v, want OK", got)
	}
	if got := router.Execute(ctx, []string{"GET", "foo"}); !reflect.DeepEqual(got, resp.BulkString("bar")) {
		t.Fatalf("GET = %+v, want bar", got)
	}
	if got := router.Execute(ctx, []string{"TTL", "foo"}); !reflect.DeepEqual(got, resp.Integer(-1)) {
		t.Fatalf("TTL no expiry = %+v, want -1", got)
	}

	// SET with EX + TTL
	if got := router.Execute(ctx, []string{"SET", "temp", "val", "EX", "60"}); !reflect.DeepEqual(got, resp.OK) {
		t.Fatalf("SET EX = %+v, want OK", got)
	}
	ttl := router.Execute(ctx, []string{"TTL", "temp"})
	if ttl.Type != resp.TypeInteger || ttl.Int < 58 || ttl.Int > 60 {
		t.Fatalf("TTL temp = %+v, want integer in [58, 60]", ttl)
	}

	// SET with PX
	if got := router.Execute(ctx, []string{"SET", "temp_ms", "val", "PX", "5000"}); !reflect.DeepEqual(got, resp.OK) {
		t.Fatalf("SET PX = %+v, want OK", got)
	}

	// SETEX
	if got := router.Execute(ctx, []string{"SETEX", "session", "30", "abc"}); !reflect.DeepEqual(got, resp.OK) {
		t.Fatalf("SETEX = %+v, want OK", got)
	}
	if got := router.Execute(ctx, []string{"GET", "session"}); !reflect.DeepEqual(got, resp.BulkString("abc")) {
		t.Fatalf("GET session = %+v, want abc", got)
	}
	if got := router.Execute(ctx, []string{"TTL", "session"}); got.Type != resp.TypeInteger || got.Int < 28 || got.Int > 30 {
		t.Fatalf("TTL session = %+v, want integer in [28, 30]", got)
	}
	if got := router.Execute(ctx, []string{"SETEX", "session", "0", "abc"}); got.Type != resp.TypeError {
		t.Fatalf("SETEX 0 = %+v, want error", got)
	}
	if got := router.Execute(ctx, []string{"SETEX", "session", "notanint", "abc"}); got.Type != resp.TypeError {
		t.Fatalf("SETEX notanint = %+v, want error", got)
	}

	// SETNX
	if got := router.Execute(ctx, []string{"SETNX", "lock", "1"}); !reflect.DeepEqual(got, resp.Integer(1)) {
		t.Fatalf("SETNX new = %+v, want 1", got)
	}
	if got := router.Execute(ctx, []string{"SETNX", "lock", "2"}); !reflect.DeepEqual(got, resp.Integer(0)) {
		t.Fatalf("SETNX existing = %+v, want 0", got)
	}
	if got := router.Execute(ctx, []string{"GET", "lock"}); !reflect.DeepEqual(got, resp.BulkString("1")) {
		t.Fatalf("GET lock = %+v, want 1", got)
	}

	// Invalid SET options
	if got := router.Execute(ctx, []string{"SET", "k", "v", "EX", "0"}); got.Type != resp.TypeError {
		t.Fatalf("SET EX 0 = %+v, want error", got)
	}
	if got := router.Execute(ctx, []string{"SET", "k", "v", "BAD", "10"}); got.Type != resp.TypeError {
		t.Fatalf("SET BAD = %+v, want error", got)
	}
}

func TestStringExtendedCommands(t *testing.T) {
	router := command.NewDefaultRouter(store.New())
	ctx := context.Background()

	// APPEND
	if got := router.Execute(ctx, []string{"APPEND", "msg", "hello"}); !reflect.DeepEqual(got, resp.Integer(5)) {
		t.Fatalf("APPEND new = %+v, want 5", got)
	}
	if got := router.Execute(ctx, []string{"APPEND", "msg", " world"}); !reflect.DeepEqual(got, resp.Integer(11)) {
		t.Fatalf("APPEND existing = %+v, want 11", got)
	}
	if got := router.Execute(ctx, []string{"GET", "msg"}); !reflect.DeepEqual(got, resp.BulkString("hello world")) {
		t.Fatalf("GET msg = %+v, want hello world", got)
	}

	// GETRANGE (positive, negative, clamped, out-of-range, missing)
	if got := router.Execute(ctx, []string{"GETRANGE", "msg", "0", "4"}); !reflect.DeepEqual(got, resp.BulkString("hello")) {
		t.Fatalf("GETRANGE 0..4 = %+v, want hello", got)
	}
	if got := router.Execute(ctx, []string{"GETRANGE", "msg", "-5", "-1"}); !reflect.DeepEqual(got, resp.BulkString("world")) {
		t.Fatalf("GETRANGE -5..-1 = %+v, want world", got)
	}
	if got := router.Execute(ctx, []string{"GETRANGE", "msg", "6", "100"}); !reflect.DeepEqual(got, resp.BulkString("world")) {
		t.Fatalf("GETRANGE 6..100 = %+v, want world", got)
	}
	if got := router.Execute(ctx, []string{"GETRANGE", "msg", "8", "2"}); !reflect.DeepEqual(got, resp.BulkString("")) {
		t.Fatalf("GETRANGE 8..2 = %+v, want empty", got)
	}
	if got := router.Execute(ctx, []string{"GETRANGE", "missing", "0", "-1"}); !reflect.DeepEqual(got, resp.BulkString("")) {
		t.Fatalf("GETRANGE missing = %+v, want empty", got)
	}

	// GETSET
	if got := router.Execute(ctx, []string{"GETSET", "gs", "first"}); !reflect.DeepEqual(got, resp.NullBulkString()) {
		t.Fatalf("GETSET new = %+v, want NullBulkString", got)
	}
	if got := router.Execute(ctx, []string{"GETSET", "gs", "second"}); !reflect.DeepEqual(got, resp.BulkString("first")) {
		t.Fatalf("GETSET existing = %+v, want first", got)
	}
	if got := router.Execute(ctx, []string{"GET", "gs"}); !reflect.DeepEqual(got, resp.BulkString("second")) {
		t.Fatalf("GET gs = %+v, want second", got)
	}

	// GETEX (EX + PERSIST)
	if got := router.Execute(ctx, []string{"GETEX", "gs", "EX", "60"}); !reflect.DeepEqual(got, resp.BulkString("second")) {
		t.Fatalf("GETEX EX = %+v, want second", got)
	}
	if ttl := router.Execute(ctx, []string{"TTL", "gs"}); ttl.Type != resp.TypeInteger || ttl.Int < 58 || ttl.Int > 60 {
		t.Fatalf("TTL gs after GETEX EX = %+v, want [58, 60]", ttl)
	}
	if got := router.Execute(ctx, []string{"GETEX", "gs", "PERSIST"}); !reflect.DeepEqual(got, resp.BulkString("second")) {
		t.Fatalf("GETEX PERSIST = %+v, want second", got)
	}
	if got := router.Execute(ctx, []string{"TTL", "gs"}); !reflect.DeepEqual(got, resp.Integer(-1)) {
		t.Fatalf("TTL gs after PERSIST = %+v, want -1", got)
	}
	if got := router.Execute(ctx, []string{"GETEX", "missing"}); !reflect.DeepEqual(got, resp.NullBulkString()) {
		t.Fatalf("GETEX missing = %+v, want NullBulkString", got)
	}

	// GETDEL
	if got := router.Execute(ctx, []string{"GETDEL", "gs"}); !reflect.DeepEqual(got, resp.BulkString("second")) {
		t.Fatalf("GETDEL = %+v, want second", got)
	}
	if got := router.Execute(ctx, []string{"GETDEL", "gs"}); !reflect.DeepEqual(got, resp.NullBulkString()) {
		t.Fatalf("GETDEL second time = %+v, want NullBulkString", got)
	}
}

func TestExpireCommand(t *testing.T) {
	router := command.NewDefaultRouter(store.New())
	ctx := context.Background()

	// Missing key -> 0
	if got := router.Execute(ctx, []string{"EXPIRE", "missing", "10"}); !reflect.DeepEqual(got, resp.Integer(0)) {
		t.Fatalf("EXPIRE missing = %+v, want 0", got)
	}

	router.Execute(ctx, []string{"SET", "k", "v"})

	// XX fails when no expiry exists; NX succeeds
	if got := router.Execute(ctx, []string{"EXPIRE", "k", "30", "XX"}); !reflect.DeepEqual(got, resp.Integer(0)) {
		t.Fatalf("EXPIRE XX on persistent = %+v, want 0", got)
	}
	if got := router.Execute(ctx, []string{"EXPIRE", "k", "30", "NX"}); !reflect.DeepEqual(got, resp.Integer(1)) {
		t.Fatalf("EXPIRE NX = %+v, want 1", got)
	}
	if got := router.Execute(ctx, []string{"EXPIRE", "k", "60", "NX"}); !reflect.DeepEqual(got, resp.Integer(0)) {
		t.Fatalf("EXPIRE NX when expiry exists = %+v, want 0", got)
	}

	// GT / LT
	if got := router.Execute(ctx, []string{"EXPIRE", "k", "10", "GT"}); !reflect.DeepEqual(got, resp.Integer(0)) {
		t.Fatalf("EXPIRE GT smaller = %+v, want 0", got)
	}
	if got := router.Execute(ctx, []string{"EXPIRE", "k", "60", "GT"}); !reflect.DeepEqual(got, resp.Integer(1)) {
		t.Fatalf("EXPIRE GT larger = %+v, want 1", got)
	}
	if got := router.Execute(ctx, []string{"EXPIRE", "k", "10", "LT"}); !reflect.DeepEqual(got, resp.Integer(1)) {
		t.Fatalf("EXPIRE LT smaller = %+v, want 1", got)
	}

	// Non-positive seconds deletes immediately
	if got := router.Execute(ctx, []string{"EXPIRE", "k", "0"}); !reflect.DeepEqual(got, resp.Integer(1)) {
		t.Fatalf("EXPIRE 0 = %+v, want 1", got)
	}
	if got := router.Execute(ctx, []string{"GET", "k"}); !reflect.DeepEqual(got, resp.NullBulkString()) {
		t.Fatalf("GET after EXPIRE 0 = %+v, want NullBulkString", got)
	}
}
