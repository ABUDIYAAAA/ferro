// Package server implements a RESP TCP server backed by a single-threaded
// command event loop.
package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"sync"
	"time"

	"github.com/ABUDIYAAAA/ferro/internal/config"
	"github.com/ABUDIYAAAA/ferro/internal/resp"
)

const requestQueueSize = 1024

var errMaxClientsReached = errors.New("ERR max number of clients reached")

// Handler processes a decoded RESP command inside the single-threaded event loop
// and returns a RESP response.
type Handler func(ctx context.Context, args []string) resp.Value

// Option configures a Server.
type Option func(*Server)

func WithHandler(h Handler) Option {
	return func(s *Server) { s.handler = h }
}

func WithLogger(l *slog.Logger) Option {
	return func(s *Server) { s.logger = l }
}

// WithOnTick registers a callback executed periodically inside the single-threaded
// event loop (e.g. active TTL expiration).
func WithOnTick(interval time.Duration, fn func()) Option {
	return func(s *Server) {
		s.tickInterval = interval
		s.onTick = fn
	}
}

type request struct {
	args  []string
	reply chan resp.Value
}

// Server accepts concurrent TCP connections (up to cfg.MaxClients) for network
// I/O and RESP framing, while executing all commands sequentially in a single
// event loop goroutine.
type Server struct {
	cfg          config.Config
	handler      Handler
	logger       *slog.Logger
	tickInterval time.Duration
	onTick       func()
	requests     chan request

	mu     sync.Mutex
	conns  map[net.Conn]struct{}
	closed bool
	wg     sync.WaitGroup
}

// New creates a new RESP Server with the given configuration and options.
func New(cfg config.Config, opts ...Option) *Server {
	s := &Server{
		cfg:      cfg,
		logger:   slog.Default(),
		requests: make(chan request, requestQueueSize),
		conns:    make(map[net.Conn]struct{}),
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// ActiveConns returns the number of currently connected clients.
func (s *Server) ActiveConns() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.conns)
}

// ListenAndServe binds to cfg.Addr() and serves connections until ctx is cancelled.
func (s *Server) ListenAndServe(ctx context.Context) error {
	ln, err := net.Listen("tcp", s.cfg.Addr())
	if err != nil {
		return fmt.Errorf("listen %s: %w", s.cfg.Addr(), err)
	}
	return s.Serve(ctx, ln)
}

// Serve runs the single-threaded command event loop and accepts TCP connections
// on ln until ctx is cancelled.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	s.logger.Info("ferro listening", "addr", ln.Addr().String())

	loopDone := make(chan struct{})
	go func() {
		defer close(loopDone)
		s.runEventLoop(ctx)
	}()

	go func() {
		<-ctx.Done()
		_ = ln.Close()
		s.closeAllConns()
	}()

	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				break
			}
			s.logger.Error("accept failed", "err", err)
			continue
		}

		if err := s.addConn(conn); err != nil {
			if errors.Is(err, errMaxClientsReached) {
				w := resp.NewWriter(conn)
				_ = w.WriteValue(resp.Error(errMaxClientsReached.Error()))
				_ = w.Flush()
			}
			_ = conn.Close()
			continue
		}

		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			defer s.removeConn(conn)
			defer conn.Close()
			s.handleConn(ctx, conn)
		}()
	}

	s.wg.Wait()
	<-loopDone
	return nil
}

// runEventLoop is the single goroutine that executes all commands sequentially.
func (s *Server) runEventLoop(ctx context.Context) {
	var tickCh <-chan time.Time
	if s.onTick != nil && s.tickInterval > 0 {
		ticker := time.NewTicker(s.tickInterval)
		defer ticker.Stop()
		tickCh = ticker.C
	}

	for {
		select {
		case <-ctx.Done():
			return
		case <-tickCh:
			s.onTick()
		case req := <-s.requests:
			var reply resp.Value
			if s.handler != nil {
				reply = s.handler(ctx, req.args)
			} else {
				reply = resp.Errorf("ERR unknown command '%s'", req.args[0])
			}
			req.reply <- reply
		}
	}
}

func (s *Server) addConn(conn net.Conn) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return net.ErrClosed
	}
	if s.cfg.MaxClients > 0 && len(s.conns) >= s.cfg.MaxClients {
		return errMaxClientsReached
	}
	s.conns[conn] = struct{}{}
	return nil
}

func (s *Server) removeConn(conn net.Conn) {
	s.mu.Lock()
	delete(s.conns, conn)
	s.mu.Unlock()
}

func (s *Server) closeAllConns() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	for conn := range s.conns {
		_ = conn.Close()
	}
	clear(s.conns)
}

func (s *Server) handleConn(ctx context.Context, conn net.Conn) {
	remote := conn.RemoteAddr().String()
	s.logger.Info("client connected", "remote", remote, "active_conns", s.ActiveConns())
	defer func() {
		s.logger.Info("client disconnected", "remote", remote)
	}()

	r := resp.NewReader(conn)
	w := resp.NewWriter(conn)
	replyCh := make(chan resp.Value, 1)

	for {
		args, err := r.ReadCommand()
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, net.ErrClosed) {
				return
			}
			s.logger.Warn("protocol error", "remote", remote, "err", err)
			_ = w.WriteValue(resp.Errorf("ERR Protocol error: %v", err))
			_ = w.Flush()
			return
		}

		select {
		case s.requests <- request{args: args, reply: replyCh}:
		case <-ctx.Done():
			return
		}

		var reply resp.Value
		select {
		case reply = <-replyCh:
		case <-ctx.Done():
			return
		}

		if err := w.WriteValue(reply); err != nil {
			s.logger.Warn("write error", "remote", remote, "err", err)
			return
		}

		if r.Buffered() == 0 {
			if err := w.Flush(); err != nil {
				s.logger.Warn("flush error", "remote", remote, "err", err)
				return
			}
		}
	}
}
