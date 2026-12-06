package command

import (
	"context"
	"strings"
	"time"

	"github.com/ABUDIYAAAA/ferro/internal/resp"
	"github.com/ABUDIYAAAA/ferro/internal/store"
)

// SetArgs holds the parsed arguments for SET key value [EX seconds | PX milliseconds].
type SetArgs struct {
	Key   string
	Value string
	TTL   time.Duration
}

func parseSetArgs(args Args) (SetArgs, error) {
	out := SetArgs{
		Key:   args[0],
		Value: args[1],
	}

	switch args.Len() {
	case 2:
		return out, nil
	case 4:
		unit := strings.ToUpper(args[2])
		n, err := args.Int64(3)
		if err != nil {
			return SetArgs{}, ErrInvalidArg
		}
		if n <= 0 {
			return SetArgs{}, ErrInvalidTTL
		}
		switch unit {
		case "EX":
			out.TTL = time.Duration(n) * time.Second
		case "PX":
			out.TTL = time.Duration(n) * time.Millisecond
		default:
			return SetArgs{}, ErrSyntax
		}
		return out, nil
	default:
		return SetArgs{}, ErrSyntax
	}
}

// GetSpec returns the command Spec for GET <key>.
func GetSpec(st *store.Store) Spec {
	return Spec{
		Name:    Get,
		MinArgs: 1,
		MaxArgs: 1,
		Handler: func(_ context.Context, cmd Cmd) resp.Value {
			val, ok := st.Get(cmd.Args[0])
			if !ok {
				return resp.NullBulkString()
			}
			return resp.BulkString(val)
		},
	}
}

// SetSpec returns the command Spec for SET <key> <value> [EX seconds | PX milliseconds].
func SetSpec(st *store.Store) Spec {
	return Spec{
		Name:    Set,
		MinArgs: 2,
		MaxArgs: 4,
		Handler: func(_ context.Context, cmd Cmd) resp.Value {
			args, err := parseSetArgs(cmd.Args)
			if err != nil {
				return resp.Error(err.Error())
			}
			st.Set(args.Key, args.Value, args.TTL)
			return resp.OK
		},
	}
}

// TTLSpec returns the command Spec for TTL <key>.
func TTLSpec(st *store.Store) Spec {
	return Spec{
		Name:    TTL,
		MinArgs: 1,
		MaxArgs: 1,
		Handler: func(_ context.Context, cmd Cmd) resp.Value {
			return resp.Integer(st.TTL(cmd.Args[0]))
		},
	}
}
