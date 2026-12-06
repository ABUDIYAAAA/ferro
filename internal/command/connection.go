package command

import (
	"context"

	"github.com/ABUDIYAAAA/ferro/internal/resp"
)

// PingArgs holds the parsed arguments for PING [message].
type PingArgs struct {
	Message    string
	HasMessage bool
}

func parsePingArgs(args Args) PingArgs {
	if args.Len() == 0 {
		return PingArgs{}
	}
	return PingArgs{Message: args[0], HasMessage: true}
}

// PingSpec returns the command Spec for PING.
func PingSpec() Spec {
	return Spec{
		Name:    Ping,
		MinArgs: 0,
		MaxArgs: 1,
		Handler: handlePing,
	}
}

func handlePing(_ context.Context, cmd Cmd) resp.Value {
	args := parsePingArgs(cmd.Args)
	if args.HasMessage {
		return resp.BulkString(args.Message)
	}
	return resp.PONG
}

// EchoSpec returns the command Spec for ECHO <message>.
func EchoSpec() Spec {
	return Spec{
		Name:    Echo,
		MinArgs: 1,
		MaxArgs: 1,
		Handler: handleEcho,
	}
}

func handleEcho(_ context.Context, cmd Cmd) resp.Value {
	return resp.BulkString(cmd.Args[0])
}
