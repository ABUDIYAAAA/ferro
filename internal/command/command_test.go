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

	// Invalid SET options
	if got := router.Execute(ctx, []string{"SET", "k", "v", "EX", "0"}); got.Type != resp.TypeError {
		t.Fatalf("SET EX 0 = %+v, want error", got)
	}
	if got := router.Execute(ctx, []string{"SET", "k", "v", "BAD", "10"}); got.Type != resp.TypeError {
		t.Fatalf("SET BAD = %+v, want error", got)
	}
}
