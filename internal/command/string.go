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

// SetEXSpec returns the command Spec for SETEX <key> <seconds> <value>.
func SetEXSpec(st *store.Store) Spec {
	return Spec{
		Name:    SetEX,
		MinArgs: 3,
		MaxArgs: 3,
		Handler: func(_ context.Context, cmd Cmd) resp.Value {
			sec, err := cmd.Args.Int64(1)
			if err != nil {
				return resp.Error(ErrInvalidArg.Error())
			}
			if sec <= 0 {
				return resp.Error("ERR invalid expire time in 'setex' command")
			}
			st.Set(cmd.Args[0], cmd.Args[2], time.Duration(sec)*time.Second)
			return resp.OK
		},
	}
}

// SetNXSpec returns the command Spec for SETNX <key> <value>.
func SetNXSpec(st *store.Store) Spec {
	return Spec{
		Name:    SetNX,
		MinArgs: 2,
		MaxArgs: 2,
		Handler: func(_ context.Context, cmd Cmd) resp.Value {
			if _, ok := st.Get(cmd.Args[0]); ok {
				return resp.Integer(0)
			}
			st.Set(cmd.Args[0], cmd.Args[1], 0)
			return resp.Integer(1)
		},
	}
}

// AppendSpec returns the command Spec for APPEND <key> <value>.
func AppendSpec(st *store.Store) Spec {
	return Spec{
		Name:    Append,
		MinArgs: 2,
		MaxArgs: 2,
		Handler: func(_ context.Context, cmd Cmd) resp.Value {
			return resp.Integer(st.Append(cmd.Args[0], cmd.Args[1]))
		},
	}
}

// GetDelSpec returns the command Spec for GETDEL <key>.
func GetDelSpec(st *store.Store) Spec {
	return Spec{
		Name:    GetDel,
		MinArgs: 1,
		MaxArgs: 1,
		Handler: func(_ context.Context, cmd Cmd) resp.Value {
			val, ok := st.Get(cmd.Args[0])
			if !ok {
				return resp.NullBulkString()
			}
			st.Del(cmd.Args[0])
			return resp.BulkString(val)
		},
	}
}

// GetEXSpec returns the command Spec for
// GETEX <key> [EX sec | PX ms | EXAT unix-sec | PXAT unix-ms | PERSIST].
func GetEXSpec(st *store.Store) Spec {
	return Spec{
		Name:    GetEX,
		MinArgs: 1,
		MaxArgs: 3,
		Handler: func(_ context.Context, cmd Cmd) resp.Value {
			updateTTL, expiresAt, err := parseGetEXOption(cmd.Args)
			if err != nil {
				return resp.Error(err.Error())
			}
			val, ok := st.Get(cmd.Args[0])
			if !ok {
				return resp.NullBulkString()
			}
			if updateTTL {
				st.SetExpireAt(cmd.Args[0], expiresAt)
			}
			return resp.BulkString(val)
		},
	}
}

func parseGetEXOption(args Args) (update bool, expiresAt int64, err error) {
	switch args.Len() {
	case 1:
		return false, 0, nil
	case 2:
		if strings.ToUpper(args[1]) != "PERSIST" {
			return false, 0, ErrSyntax
		}
		return true, 0, nil
	case 3:
		opt := strings.ToUpper(args[1])
		n, err := args.Int64(2)
		if err != nil {
			return false, 0, ErrInvalidArg
		}
		if n <= 0 {
			return false, 0, ErrInvalidTTL
		}
		switch opt {
		case "EX":
			return true, time.Now().Add(time.Duration(n) * time.Second).UnixNano(), nil
		case "PX":
			return true, time.Now().Add(time.Duration(n) * time.Millisecond).UnixNano(), nil
		case "EXAT":
			return true, time.Unix(n, 0).UnixNano(), nil
		case "PXAT":
			return true, time.UnixMilli(n).UnixNano(), nil
		default:
			return false, 0, ErrSyntax
		}
	default:
		return false, 0, ErrSyntax
	}
}

// GetRangeSpec returns the command Spec for GETRANGE <key> <start> <end>.
func GetRangeSpec(st *store.Store) Spec {
	return Spec{
		Name:    GetRange,
		MinArgs: 3,
		MaxArgs: 3,
		Handler: func(_ context.Context, cmd Cmd) resp.Value {
			start, err := cmd.Args.Int64(1)
			if err != nil {
				return resp.Error(ErrInvalidArg.Error())
			}
			end, err := cmd.Args.Int64(2)
			if err != nil {
				return resp.Error(ErrInvalidArg.Error())
			}
			val, ok := st.Get(cmd.Args[0])
			if !ok || len(val) == 0 {
				return resp.BulkString("")
			}

			n := int64(len(val))
			if start < 0 {
				start += n
			}
			if end < 0 {
				end += n
			}
			if start < 0 {
				start = 0
			}
			if end < 0 {
				return resp.BulkString("")
			}
			if end >= n {
				end = n - 1
			}
			if start > end {
				return resp.BulkString("")
			}
			return resp.BulkString(val[start : end+1])
		},
	}
}

// GetSetSpec returns the command Spec for GETSET <key> <value>.
func GetSetSpec(st *store.Store) Spec {
	return Spec{
		Name:    GetSet,
		MinArgs: 2,
		MaxArgs: 2,
		Handler: func(_ context.Context, cmd Cmd) resp.Value {
			old, ok := st.Get(cmd.Args[0])
			st.Set(cmd.Args[0], cmd.Args[1], 0)
			if !ok {
				return resp.NullBulkString()
			}
			return resp.BulkString(old)
		},
	}
}
