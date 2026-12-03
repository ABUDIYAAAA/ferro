// Package server implements the TCP server speaking RESP2.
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

// Handler processes a decoded RESP2 command (command name + arguments)
// and returns a RESP2 response value.
type Handler func(args []string) resp.Value

// Option configures a Server.
type Option func(*Server)

// WithHandler sets the command handler used for incoming RESP2 commands.
func WithHandler(h Handler) Option {
	return func(s *Server) {
		if h != nil {
			s.handler = h
		}
	}
}

// WithLogger sets the structured logger used by the server.
func WithLogger(l *slog.Logger) Option {
	return func(s *Server) {
		if l != nil {
			s.logger = l
		}
	}
}

// Server is a concurrent TCP server that speaks RESP2.
type Server struct {
	cfg     config.Config
	handler Handler
	logger  *slog.Logger

	mu    sync.Mutex
	conns map[net.Conn]struct{}
	wg    sync.WaitGroup
}

// New creates a new RESP2 Server with the given configuration and options.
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

// ListenAndServe binds to cfg.Addr() and serves RESP2 connections until ctx is cancelled.
func (s *Server) ListenAndServe(ctx context.Context) error {
	if err := s.cfg.Validate(); err != nil {
		return err
	}

	ln, err := net.Listen("tcp", s.cfg.Addr())
	if err != nil {
		return fmt.Errorf("listen %s: %w", s.cfg.Addr(), err)
	}
	return s.Serve(ctx, ln)
}

// Serve accepts and handles RESP2 connections on ln until ctx is cancelled.
// On cancellation, it stops accepting new connections, closes active connections,
// and waits for all connection goroutines to exit cleanly.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	s.logger.Info("ferro listening", "addr", ln.Addr().String())

	// Close the listener and active connections when ctx is cancelled.
	go func() {
		<-ctx.Done()
		_ = ln.Close()
		s.closeAllConns()
	}()

	var acceptErr error
	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				break
			}
			s.logger.Error("accept failed", "err", err)
			continue
		}

		if !s.trackConn(conn, true) {
			_ = conn.Close()
			continue
		}

		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			defer s.trackConn(conn, false)
			defer conn.Close()
			s.handleConn(conn)
		}()
	}

	s.wg.Wait()
	return acceptErr
}

func (s *Server) trackConn(conn net.Conn, add bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	if add {
		if s.conns == nil {
			return false
		}
		s.conns[conn] = struct{}{}
		return true
	}
	delete(s.conns, conn)
	return true
}

func (s *Server) closeAllConns() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for conn := range s.conns {
		_ = conn.Close()
	}
	s.conns = nil
}

func (s *Server) handleConn(conn net.Conn) {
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
			reply = s.handler(args)
		} else {
			reply = resp.Errorf("ERR unknown command '%s'", args[0])
		}

		if err := w.WriteValue(reply); err != nil {
			s.logger.Warn("write error", "remote", remote, "err", err)
			return
		}

		// Flush when there are no more pipelined commands buffered.
		if r.Buffered() == 0 {
			if err := w.Flush(); err != nil {
				s.logger.Warn("flush error", "remote", remote, "err", err)
				return
			}
		}
	}
}
