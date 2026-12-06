package command_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/ABUDIYAAAA/ferro/internal/command"
	"github.com/ABUDIYAAAA/ferro/internal/resp"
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
	router := command.NewDefaultRouter()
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
