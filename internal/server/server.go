// Package server implements the TCP server speaking RESP.
package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"sync"

	"github.com/ABUDIYAAAA/ferro/internal/config"
	"github.com/ABUDIYAAAA/ferro/internal/resp"
)

// Handler processes a decoded RESP command and returns a RESP response.
type Handler func(ctx context.Context, args []string) resp.Value

// Option configures a Server.
type Option func(*Server)

func WithHandler(h Handler) Option {
	return func(s *Server) { s.handler = h }
}

func WithLogger(l *slog.Logger) Option {
	return func(s *Server) { s.logger = l }
}

// Server is a concurrent TCP server that speaks RESP2/RESP3.
type Server struct {
	cfg     config.Config
	handler Handler
	logger  *slog.Logger

	mu    sync.Mutex
	conns map[net.Conn]struct{}
	wg    sync.WaitGroup
}

// New creates a new RESP Server with the given configuration and options.
func New(cfg config.Config, opts ...Option) *Server {
	s := &Server{
		cfg:    cfg,
		logger: slog.Default(),
		conns:  make(map[net.Conn]struct{}),
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// ListenAndServe binds to cfg.Addr() and serves connections until ctx is cancelled.
func (s *Server) ListenAndServe(ctx context.Context) error {
	ln, err := net.Listen("tcp", s.cfg.Addr())
	if err != nil {
		return fmt.Errorf("listen %s: %w", s.cfg.Addr(), err)
	}
	return s.Serve(ctx, ln)
}

// Serve accepts and handles connections on ln until ctx is cancelled.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	s.logger.Info("ferro listening", "addr", ln.Addr().String())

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

		if !s.addConn(conn) {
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
	return nil
}

func (s *Server) addConn(conn net.Conn) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conns == nil {
		return false
	}
	s.conns[conn] = struct{}{}
	return true
}

func (s *Server) removeConn(conn net.Conn) {
	s.mu.Lock()
	delete(s.conns, conn)
	s.mu.Unlock()
}

func (s *Server) closeAllConns() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for conn := range s.conns {
		_ = conn.Close()
	}
	s.conns = nil
}

func (s *Server) handleConn(ctx context.Context, conn net.Conn) {
	remote := conn.RemoteAddr().String()
	s.logger.Info("client connected", "remote", remote)
	defer s.logger.Info("client disconnected", "remote", remote)

	r := resp.NewReader(conn)
	w := resp.NewWriter(conn)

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

		s.logger.Info("received command", "remote", remote, "args", args)

		var reply resp.Value
		if s.handler != nil {
			reply = s.handler(ctx, args)
		} else {
			reply = resp.Errorf("ERR unknown command '%s'", args[0])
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
