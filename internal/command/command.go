// Package command provides strongly typed command parsing, argument decoding,
// and routing for ferro.
package command

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/ABUDIYAAAA/ferro/internal/resp"
	"github.com/ABUDIYAAAA/ferro/internal/store"
)

// UnlimitedArgs indicates a command accepts an unbounded number of arguments.
const UnlimitedArgs = -1

var (
	ErrEmptyCommand = errors.New("command: empty command")
	ErrInvalidArg   = errors.New("ERR value is not an integer or out of range")
	ErrInvalidTTL   = errors.New("ERR invalid expire time in 'set' command")
	ErrSyntax       = errors.New("ERR syntax error")
)

// Name is the canonical uppercase identifier of a command.
type Name string

const (
	// Connection commands
	Ping Name = "PING"
	Echo Name = "ECHO"

	// String commands
	Get         Name = "GET"
	Set         Name = "SET"
	SetEX       Name = "SETEX"
	PSetEX      Name = "PSETEX"
	SetNX       Name = "SETNX"
	Append      Name = "APPEND"
	StrLen      Name = "STRLEN"
	Incr        Name = "INCR"
	Decr        Name = "DECR"
	IncrBy      Name = "INCRBY"
	DecrBy      Name = "DECRBY"
	IncrByFloat Name = "INCRBYFLOAT"
	MGet        Name = "MGET"
	MSet        Name = "MSET"
	MSetNX      Name = "MSETNX"
	GetDel      Name = "GETDEL"
	GetEX       Name = "GETEX"
	GetRange    Name = "GETRANGE"
	Substr      Name = "SUBSTR"
	SetRange    Name = "SETRANGE"
	GetSet      Name = "GETSET"
	LCS         Name = "LCS"

	// Key commands
	Del    Name = "DEL"
	TTL    Name = "TTL"
	Expire Name = "EXPIRE"
)

func (n Name) Lower() string {
	return strings.ToLower(string(n))
}

// Args holds command arguments (excluding the command name) with typed accessors.
type Args []string

func (a Args) Len() int { return len(a) }

func (a Args) Int64(i int) (int64, error) {
	n, err := strconv.ParseInt(a[i], 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%w: %q is not an integer", ErrInvalidArg, a[i])
	}
	return n, nil
}

func (a Args) Float64(i int) (float64, error) {
	f, err := strconv.ParseFloat(a[i], 64)
	if err != nil {
		return 0, fmt.Errorf("%w: %q is not a float", ErrInvalidArg, a[i])
	}
	return f, nil
}

// Cmd represents a parsed, typed client command.
type Cmd struct {
	Name    Name
	RawName string
	Args    Args
}

// Parse converts raw RESP tokens into a typed Cmd.
func Parse(raw []string) (Cmd, error) {
	if len(raw) == 0 {
		return Cmd{}, ErrEmptyCommand
	}
	return Cmd{
		Name:    Name(strings.ToUpper(raw[0])),
		RawName: raw[0],
		Args:    Args(raw[1:]),
	}, nil
}

// HandlerFunc handles a parsed Cmd and returns a RESP response.
type HandlerFunc func(ctx context.Context, cmd Cmd) resp.Value

// Spec pairs a command name with its arity bounds and handler.
type Spec struct {
	Name    Name
	MinArgs int
	MaxArgs int // UnlimitedArgs (-1) for unbounded
	Handler HandlerFunc
}

func (s Spec) validArity(argc int) bool {
	return argc >= s.MinArgs && (s.MaxArgs == UnlimitedArgs || argc <= s.MaxArgs)
}

// Router maps command names to Specs and dispatches incoming commands.
type Router struct {
	specs map[Name]Spec
}

// NewRouter returns an empty command Router.
func NewRouter() *Router {
	return &Router{specs: make(map[Name]Spec)}
}

// NewDefaultRouter returns a Router pre-registered with built-in commands.
func NewDefaultRouter(st *store.Store) *Router {
	r := NewRouter()
	r.Register(PingSpec())
	r.Register(EchoSpec())
	RegisterStringCommands(r, st)
	r.Register(DelSpec(st))
	r.Register(TTLSpec(st))
	r.Register(ExpireSpec(st))
	return r
}

// Register adds a command Spec to the router.
func (r *Router) Register(spec Spec) {
	r.specs[spec.Name] = spec
}

// Execute parses raw tokens and dispatches the resulting Cmd.
func (r *Router) Execute(ctx context.Context, raw []string) resp.Value {
	cmd, err := Parse(raw)
	if err != nil {
		return resp.Error("ERR empty command")
	}
	return r.Dispatch(ctx, cmd)
}

// Dispatch validates arity and invokes the handler for cmd.
func (r *Router) Dispatch(ctx context.Context, cmd Cmd) resp.Value {
	spec, ok := r.specs[cmd.Name]
	if !ok {
		return resp.Errorf("ERR unknown command '%s'", cmd.RawName)
	}
	if !spec.validArity(cmd.Args.Len()) {
		return resp.Errorf("ERR wrong number of arguments for '%s' command", spec.Name.Lower())
	}
	return spec.Handler(ctx, cmd)
}
