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

func TestConnectionCommands(t *testing.T) {
	router := command.NewDefaultRouter(store.New())
	ctx := context.Background()

	tests := []struct {
		name string
		raw  []string
		want resp.Value
	}{
		{"ping_no_args", []string{"PING"}, resp.PONG},
		{"ping_lowercase", []string{"ping"}, resp.PONG},
		{"ping_message", []string{"PING", "hello world"}, resp.BulkString("hello world")},
		{"ping_binary", []string{"PING", "hi\r\n\x00there"}, resp.BulkString("hi\r\n\x00there")},
		{"ping_too_many", []string{"PING", "a", "b"}, resp.Error("ERR wrong number of arguments for 'ping' command")},
		{"echo_message", []string{"ECHO", "hello ferro"}, resp.BulkString("hello ferro")},
		{"echo_missing", []string{"ECHO"}, resp.Error("ERR wrong number of arguments for 'echo' command")},
		{"echo_too_many", []string{"ECHO", "a", "b"}, resp.Error("ERR wrong number of arguments for 'echo' command")},
		{"unknown", []string{"FOOBAR"}, resp.Error("ERR unknown command 'FOOBAR'")},
		{"empty", []string{}, resp.Error("ERR empty command")},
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

func TestExpireAndTTLCommands(t *testing.T) {
	router := command.NewDefaultRouter(store.New())
	ctx := context.Background()

	if got := router.Execute(ctx, []string{"TTL", "missing"}); !reflect.DeepEqual(got, resp.Integer(-2)) {
		t.Fatalf("TTL missing = %+v, want -2", got)
	}
	if got := router.Execute(ctx, []string{"EXPIRE", "missing", "10"}); !reflect.DeepEqual(got, resp.Integer(0)) {
		t.Fatalf("EXPIRE missing = %+v, want 0", got)
	}

	router.Execute(ctx, []string{"SET", "k", "v"})
	if got := router.Execute(ctx, []string{"TTL", "k"}); !reflect.DeepEqual(got, resp.Integer(-1)) {
		t.Fatalf("TTL persistent = %+v, want -1", got)
	}

	// Persistent key has infinite TTL: GT must fail (0), LT must succeed (1)
	if got := router.Execute(ctx, []string{"EXPIRE", "k", "30", "GT"}); !reflect.DeepEqual(got, resp.Integer(0)) {
		t.Fatalf("EXPIRE GT on persistent = %+v, want 0", got)
	}
	if got := router.Execute(ctx, []string{"EXPIRE", "k", "30", "XX"}); !reflect.DeepEqual(got, resp.Integer(0)) {
		t.Fatalf("EXPIRE XX on persistent = %+v, want 0", got)
	}
	if got := router.Execute(ctx, []string{"EXPIRE", "k", "30", "LT"}); !reflect.DeepEqual(got, resp.Integer(1)) {
		t.Fatalf("EXPIRE LT on persistent = %+v, want 1", got)
	}
	if got := router.Execute(ctx, []string{"EXPIRE", "k", "60", "NX"}); !reflect.DeepEqual(got, resp.Integer(0)) {
		t.Fatalf("EXPIRE NX when expiry exists = %+v, want 0", got)
	}
	if got := router.Execute(ctx, []string{"EXPIRE", "k", "10", "GT"}); !reflect.DeepEqual(got, resp.Integer(0)) {
		t.Fatalf("EXPIRE GT smaller = %+v, want 0", got)
	}
	if got := router.Execute(ctx, []string{"EXPIRE", "k", "60", "GT"}); !reflect.DeepEqual(got, resp.Integer(1)) {
		t.Fatalf("EXPIRE GT larger = %+v, want 1", got)
	}
	if got := router.Execute(ctx, []string{"EXPIRE", "k", "10", "LT"}); !reflect.DeepEqual(got, resp.Integer(1)) {
		t.Fatalf("EXPIRE LT smaller = %+v, want 1", got)
	}

	// Negative seconds deletes immediately; invalid args error
	if got := router.Execute(ctx, []string{"EXPIRE", "k", "-5"}); !reflect.DeepEqual(got, resp.Integer(1)) {
		t.Fatalf("EXPIRE -5 = %+v, want 1", got)
	}
	if got := router.Execute(ctx, []string{"GET", "k"}); !reflect.DeepEqual(got, resp.NullBulkString()) {
		t.Fatalf("GET after EXPIRE -5 = %+v, want NullBulkString", got)
	}
	if got := router.Execute(ctx, []string{"EXPIRE", "k", "abc"}); got.Type != resp.TypeError {
		t.Fatalf("EXPIRE non-int = %+v, want error", got)
	}
	if got := router.Execute(ctx, []string{"EXPIRE", "k", "10", "BAD"}); got.Type != resp.TypeError {
		t.Fatalf("EXPIRE bad flag = %+v, want error", got)
	}
}

func TestDelCommand(t *testing.T) {
	router := command.NewDefaultRouter(store.New())
	ctx := context.Background()

	router.Execute(ctx, []string{"MSET", "a", "1", "b", "2"})

	// Deletes existing keys once, ignores missing and duplicates
	if got := router.Execute(ctx, []string{"DEL", "a", "missing", "a", "b"}); !reflect.DeepEqual(got, resp.Integer(2)) {
		t.Fatalf("DEL = %+v, want 2", got)
	}
	if got := router.Execute(ctx, []string{"DEL", "a"}); !reflect.DeepEqual(got, resp.Integer(0)) {
		t.Fatalf("DEL already deleted = %+v, want 0", got)
	}
	if got := router.Execute(ctx, []string{"DEL"}); got.Type != resp.TypeError {
		t.Fatalf("DEL no args = %+v, want error", got)
	}
}
