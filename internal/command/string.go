package command

import (
	"context"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/ABUDIYAAAA/ferro/internal/resp"
	"github.com/ABUDIYAAAA/ferro/internal/store"
)

// RegisterStringCommands registers all Redis String commands on r.
func RegisterStringCommands(r *Router, st *store.Store) {
	r.Register(GetSpec(st))
	r.Register(SetSpec(st))
	r.Register(SetEXSpec(st))
	r.Register(PSetEXSpec(st))
	r.Register(SetNXSpec(st))
	r.Register(AppendSpec(st))
	r.Register(StrLenSpec(st))
	r.Register(IncrSpec(st))
	r.Register(DecrSpec(st))
	r.Register(IncrBySpec(st))
	r.Register(DecrBySpec(st))
	r.Register(IncrByFloatSpec(st))
	r.Register(MGetSpec(st))
	r.Register(MSetSpec(st))
	r.Register(MSetNXSpec(st))
	r.Register(GetDelSpec(st))
	r.Register(GetEXSpec(st))
	r.Register(GetRangeSpec(st))
	r.Register(SubstrSpec(st))
	r.Register(SetRangeSpec(st))
	r.Register(GetSetSpec(st))
	r.Register(LCSSpec(st))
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

type setOptions struct {
	key       string
	value     string
	nx        bool
	xx        bool
	get       bool
	keepTTL   bool
	hasExpiry bool
	expiresAt int64
}

func parseSetOptions(args Args) (setOptions, error) {
	opts := setOptions{
		key:   args[0],
		value: args[1],
	}

	for i := 2; i < args.Len(); i++ {
		switch strings.ToUpper(args[i]) {
		case "NX":
			if opts.xx {
				return setOptions{}, ErrSyntax
			}
			opts.nx = true
		case "XX":
			if opts.nx {
				return setOptions{}, ErrSyntax
			}
			opts.xx = true
		case "GET":
			opts.get = true
		case "KEEPTTL":
			if opts.hasExpiry {
				return setOptions{}, ErrSyntax
			}
			opts.keepTTL = true
			opts.hasExpiry = true
		case "EX", "PX", "EXAT", "PXAT":
			if opts.hasExpiry || i+1 >= args.Len() {
				return setOptions{}, ErrSyntax
			}
			opt := strings.ToUpper(args[i])
			i++
			n, err := args.Int64(i)
			if err != nil {
				return setOptions{}, ErrInvalidArg
			}
			if n <= 0 {
				return setOptions{}, ErrInvalidTTL
			}
			opts.hasExpiry = true
			switch opt {
			case "EX":
				opts.expiresAt = time.Now().Add(time.Duration(n) * time.Second).UnixNano()
			case "PX":
				opts.expiresAt = time.Now().Add(time.Duration(n) * time.Millisecond).UnixNano()
			case "EXAT":
				opts.expiresAt = time.Unix(n, 0).UnixNano()
			case "PXAT":
				opts.expiresAt = time.UnixMilli(n).UnixNano()
			}
		default:
			return setOptions{}, ErrSyntax
		}
	}

	return opts, nil
}

// SetSpec returns the command Spec for
// SET <key> <value> [NX | XX] [GET] [EX sec | PX ms | EXAT unix-sec | PXAT unix-ms | KEEPTTL].
func SetSpec(st *store.Store) Spec {
	return Spec{
		Name:    Set,
		MinArgs: 2,
		MaxArgs: UnlimitedArgs,
		Handler: func(_ context.Context, cmd Cmd) resp.Value {
			opts, err := parseSetOptions(cmd.Args)
			if err != nil {
				return resp.Error(err.Error())
			}

			oldVal, exists := st.Get(opts.key)
			if (opts.nx && exists) || (opts.xx && !exists) {
				if opts.get && exists {
					return resp.BulkString(oldVal)
				}
				return resp.NullBulkString()
			}

			expiresAt := opts.expiresAt
			if opts.keepTTL && exists {
				expiresAt, _ = st.ExpiresAt(opts.key)
			}
			st.SetWithExpireAt(opts.key, opts.value, expiresAt)

			if opts.get {
				if !exists {
					return resp.NullBulkString()
				}
				return resp.BulkString(oldVal)
			}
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

// PSetEXSpec returns the command Spec for PSETEX <key> <milliseconds> <value>.
func PSetEXSpec(st *store.Store) Spec {
	return Spec{
		Name:    PSetEX,
		MinArgs: 3,
		MaxArgs: 3,
		Handler: func(_ context.Context, cmd Cmd) resp.Value {
			ms, err := cmd.Args.Int64(1)
			if err != nil {
				return resp.Error(ErrInvalidArg.Error())
			}
			if ms <= 0 {
				return resp.Error("ERR invalid expire time in 'psetex' command")
			}
			st.Set(cmd.Args[0], cmd.Args[2], time.Duration(ms)*time.Millisecond)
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

// StrLenSpec returns the command Spec for STRLEN <key>.
func StrLenSpec(st *store.Store) Spec {
	return Spec{
		Name:    StrLen,
		MinArgs: 1,
		MaxArgs: 1,
		Handler: func(_ context.Context, cmd Cmd) resp.Value {
			val, ok := st.Get(cmd.Args[0])
			if !ok {
				return resp.Integer(0)
			}
			return resp.Integer(int64(len(val)))
		},
	}
}

func incrBy(st *store.Store, key string, delta int64) resp.Value {
	var cur int64
	var exp int64
	if val, ok := st.Get(key); ok {
		n, err := strconv.ParseInt(val, 10, 64)
		if err != nil {
			return resp.Error(ErrInvalidArg.Error())
		}
		cur = n
		exp, _ = st.ExpiresAt(key)
	}

	if (delta > 0 && cur > math.MaxInt64-delta) || (delta < 0 && cur < math.MinInt64-delta) {
		return resp.Error("ERR increment or decrement would overflow")
	}

	next := cur + delta
	st.SetWithExpireAt(key, strconv.FormatInt(next, 10), exp)
	return resp.Integer(next)
}

// IncrSpec returns the command Spec for INCR <key>.
func IncrSpec(st *store.Store) Spec {
	return Spec{
		Name:    Incr,
		MinArgs: 1,
		MaxArgs: 1,
		Handler: func(_ context.Context, cmd Cmd) resp.Value {
			return incrBy(st, cmd.Args[0], 1)
		},
	}
}

// DecrSpec returns the command Spec for DECR <key>.
func DecrSpec(st *store.Store) Spec {
	return Spec{
		Name:    Decr,
		MinArgs: 1,
		MaxArgs: 1,
		Handler: func(_ context.Context, cmd Cmd) resp.Value {
			return incrBy(st, cmd.Args[0], -1)
		},
	}
}

// IncrBySpec returns the command Spec for INCRBY <key> <increment>.
func IncrBySpec(st *store.Store) Spec {
	return Spec{
		Name:    IncrBy,
		MinArgs: 2,
		MaxArgs: 2,
		Handler: func(_ context.Context, cmd Cmd) resp.Value {
			delta, err := cmd.Args.Int64(1)
			if err != nil {
				return resp.Error(ErrInvalidArg.Error())
			}
			return incrBy(st, cmd.Args[0], delta)
		},
	}
}

// DecrBySpec returns the command Spec for DECRBY <key> <decrement>.
func DecrBySpec(st *store.Store) Spec {
	return Spec{
		Name:    DecrBy,
		MinArgs: 2,
		MaxArgs: 2,
		Handler: func(_ context.Context, cmd Cmd) resp.Value {
			dec, err := cmd.Args.Int64(1)
			if err != nil {
				return resp.Error(ErrInvalidArg.Error())
			}
			if dec == math.MinInt64 {
				return resp.Error("ERR increment or decrement would overflow")
			}
			return incrBy(st, cmd.Args[0], -dec)
		},
	}
}

// IncrByFloatSpec returns the command Spec for INCRBYFLOAT <key> <increment>.
func IncrByFloatSpec(st *store.Store) Spec {
	return Spec{
		Name:    IncrByFloat,
		MinArgs: 2,
		MaxArgs: 2,
		Handler: func(_ context.Context, cmd Cmd) resp.Value {
			delta, err := cmd.Args.Float64(1)
			if err != nil || math.IsNaN(delta) || math.IsInf(delta, 0) {
				return resp.Error("ERR value is not a valid float")
			}

			var cur float64
			var exp int64
			if val, ok := st.Get(cmd.Args[0]); ok {
				f, err := strconv.ParseFloat(val, 64)
				if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
					return resp.Error("ERR value is not a valid float")
				}
				cur = f
				exp, _ = st.ExpiresAt(cmd.Args[0])
			}

			next := cur + delta
			if math.IsNaN(next) || math.IsInf(next, 0) {
				return resp.Error("ERR increment would produce NaN or Infinity")
			}

			formatted := strconv.FormatFloat(next, 'f', -1, 64)
			st.SetWithExpireAt(cmd.Args[0], formatted, exp)
			return resp.BulkString(formatted)
		},
	}
}

// MGetSpec returns the command Spec for MGET <key> [key ...].
func MGetSpec(st *store.Store) Spec {
	return Spec{
		Name:    MGet,
		MinArgs: 1,
		MaxArgs: UnlimitedArgs,
		Handler: func(_ context.Context, cmd Cmd) resp.Value {
			out := make([]resp.Value, cmd.Args.Len())
			for i, key := range cmd.Args {
				if val, ok := st.Get(key); ok {
					out[i] = resp.BulkString(val)
				} else {
					out[i] = resp.NullBulkString()
				}
			}
			return resp.Array(out...)
		},
	}
}

// MSetSpec returns the command Spec for MSET <key> <value> [key value ...].
func MSetSpec(st *store.Store) Spec {
	return Spec{
		Name:    MSet,
		MinArgs: 2,
		MaxArgs: UnlimitedArgs,
		Handler: func(_ context.Context, cmd Cmd) resp.Value {
			if cmd.Args.Len()%2 != 0 {
				return resp.Error("ERR wrong number of arguments for 'mset' command")
			}
			for i := 0; i < cmd.Args.Len(); i += 2 {
				st.Set(cmd.Args[i], cmd.Args[i+1], 0)
			}
			return resp.OK
		},
	}
}

// MSetNXSpec returns the command Spec for MSETNX <key> <value> [key value ...].
func MSetNXSpec(st *store.Store) Spec {
	return Spec{
		Name:    MSetNX,
		MinArgs: 2,
		MaxArgs: UnlimitedArgs,
		Handler: func(_ context.Context, cmd Cmd) resp.Value {
			if cmd.Args.Len()%2 != 0 {
				return resp.Error("ERR wrong number of arguments for 'msetnx' command")
			}
			for i := 0; i < cmd.Args.Len(); i += 2 {
				if _, ok := st.Get(cmd.Args[i]); ok {
					return resp.Integer(0)
				}
			}
			for i := 0; i < cmd.Args.Len(); i += 2 {
				st.Set(cmd.Args[i], cmd.Args[i+1], 0)
			}
			return resp.Integer(1)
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

func handleGetRange(st *store.Store) HandlerFunc {
	return func(_ context.Context, cmd Cmd) resp.Value {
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
	}
}

// GetRangeSpec returns the command Spec for GETRANGE <key> <start> <end>.
func GetRangeSpec(st *store.Store) Spec {
	return Spec{
		Name:    GetRange,
		MinArgs: 3,
		MaxArgs: 3,
		Handler: handleGetRange(st),
	}
}

// SubstrSpec returns the command Spec for SUBSTR <key> <start> <end> (alias for GETRANGE).
func SubstrSpec(st *store.Store) Spec {
	return Spec{
		Name:    Substr,
		MinArgs: 3,
		MaxArgs: 3,
		Handler: handleGetRange(st),
	}
}

// SetRangeSpec returns the command Spec for SETRANGE <key> <offset> <value>.
func SetRangeSpec(st *store.Store) Spec {
	return Spec{
		Name:    SetRange,
		MinArgs: 3,
		MaxArgs: 3,
		Handler: func(_ context.Context, cmd Cmd) resp.Value {
			offset, err := cmd.Args.Int64(1)
			if err != nil {
				return resp.Error(ErrInvalidArg.Error())
			}
			if offset < 0 {
				return resp.Error("ERR offset is out of range")
			}

			key := cmd.Args[0]
			patch := cmd.Args[2]
			cur, exists := st.Get(key)

			if len(patch) == 0 {
				return resp.Integer(int64(len(cur)))
			}

			var exp int64
			if exists {
				exp, _ = st.ExpiresAt(key)
			}

			end := int(offset) + len(patch)
			buf := make([]byte, max(len(cur), end))
			copy(buf, cur)
			copy(buf[offset:], patch)

			st.SetWithExpireAt(key, string(buf), exp)
			return resp.Integer(int64(len(buf)))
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

// LCSSpec returns the command Spec for
// LCS <key1> <key2> [LEN] [IDX] [MINMATCHLEN len] [WITHMATCHLEN].
func LCSSpec(st *store.Store) Spec {
	return Spec{
		Name:    LCS,
		MinArgs: 2,
		MaxArgs: UnlimitedArgs,
		Handler: func(_ context.Context, cmd Cmd) resp.Value {
			var wantLen, wantIdx, withMatchLen bool
			var minMatchLen int64

			for i := 2; i < cmd.Args.Len(); i++ {
				switch strings.ToUpper(cmd.Args[i]) {
				case "LEN":
					wantLen = true
				case "IDX":
					wantIdx = true
				case "WITHMATCHLEN":
					withMatchLen = true
				case "MINMATCHLEN":
					if i+1 >= cmd.Args.Len() {
						return resp.Error(ErrSyntax.Error())
					}
					i++
					n, err := cmd.Args.Int64(i)
					if err != nil || n < 0 {
						return resp.Error(ErrInvalidArg.Error())
					}
					minMatchLen = n
				default:
					return resp.Error(ErrSyntax.Error())
				}
			}

			a, _ := st.Get(cmd.Args[0])
			b, _ := st.Get(cmd.Args[1])
			m, n := len(a), len(b)

			dp := make([][]int, m+1)
			for i := range dp {
				dp[i] = make([]int, n+1)
			}
			for i := 1; i <= m; i++ {
				for j := 1; j <= n; j++ {
					if a[i-1] == b[j-1] {
						dp[i][j] = dp[i-1][j-1] + 1
					} else {
						dp[i][j] = max(dp[i-1][j], dp[i][j-1])
					}
				}
			}

			lcsLen := dp[m][n]
			if wantLen && !wantIdx {
				return resp.Integer(int64(lcsLen))
			}

			if !wantIdx {
				out := make([]byte, lcsLen)
				i, j, k := m, n, lcsLen-1
				for i > 0 && j > 0 {
					switch {
					case a[i-1] == b[j-1]:
						out[k] = a[i-1]
						i, j, k = i-1, j-1, k-1
					case dp[i-1][j] >= dp[i][j-1]:
						i--
					default:
						j--
					}
				}
				return resp.BulkString(string(out))
			}

			// IDX mode: backtrack matching contiguous ranges.
			var matches []resp.Value
			i, j := m, n
			aStart, aEnd, bStart, bEnd := -1, -1, -1, -1
			flushMatch := func() {
				if aStart == -1 {
					return
				}
				matchLen := int64(aEnd - aStart + 1)
				if matchLen >= minMatchLen {
					entry := []resp.Value{
						resp.Array(resp.Integer(int64(aStart)), resp.Integer(int64(aEnd))),
						resp.Array(resp.Integer(int64(bStart)), resp.Integer(int64(bEnd))),
					}
					if withMatchLen {
						entry = append(entry, resp.Integer(matchLen))
					}
					matches = append(matches, resp.Array(entry...))
				}
				aStart = -1
			}

			for i > 0 && j > 0 {
				if a[i-1] == b[j-1] {
					if aStart == -1 {
						aStart, aEnd = i-1, i-1
						bStart, bEnd = j-1, j-1
					} else if aStart == i && bStart == j {
						aStart = i - 1
						bStart = j - 1
					} else {
						flushMatch()
						aStart, aEnd = i-1, i-1
						bStart, bEnd = j-1, j-1
					}
					i--
					j--
				} else {
					flushMatch()
					if dp[i-1][j] >= dp[i][j-1] {
						i--
					} else {
						j--
					}
				}
			}
			flushMatch()

			return resp.Array(
				resp.BulkString("matches"), resp.Array(matches...),
				resp.BulkString("len"), resp.Integer(int64(lcsLen)),
			)
		},
	}
}
