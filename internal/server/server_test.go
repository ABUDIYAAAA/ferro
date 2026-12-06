package server_test

import (
	"context"
	"io"
	"log/slog"
	"net"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ABUDIYAAAA/ferro/internal/config"
	"github.com/ABUDIYAAAA/ferro/internal/resp"
	"github.com/ABUDIYAAAA/ferro/internal/server"
)

func startTestServer(t *testing.T, opts ...server.Option) (addr string, cancel context.CancelFunc) {
	t.Helper()
	return startTestServerWithConfig(t, config.NewConfig(), opts...)
}

func startTestServerWithConfig(t *testing.T, cfg config.Config, opts ...server.Option) (addr string, cancel context.CancelFunc) {
	t.Helper()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	allOpts := append([]server.Option{
		server.WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
	}, opts...)
	srv := server.New(cfg, allOpts...)

	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := srv.Serve(ctx, ln); err != nil {
			t.Errorf("Serve error: %v", err)
		}
	}()

	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Error("server did not shut down in time")
		}
	})

	return ln.Addr().String(), cancel
}

func TestServerNoHandlerReturnsUnknownCommand(t *testing.T) {
	addr, _ := startTestServer(t)

	conn, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()

	r := resp.NewReader(conn)
	w := resp.NewWriter(conn)

	if err := w.WriteValue(resp.Array(resp.BulkString("PING"))); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := w.Flush(); err != nil {
		t.Fatalf("flush: %v", err)
	}

	got, err := r.ReadValue()
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if got.Type != resp.TypeError || !strings.Contains(got.Str, "unknown command") {
		t.Errorf("got %+v, want unknown command error", got)
	}
}

func TestServerPipelining(t *testing.T) {
	// Echo back the decoded args as a RESP array to verify framing and pipelining.
	echoArgs := func(_ context.Context, args []string) resp.Value {
		elems := make([]resp.Value, len(args))
		for i, a := range args {
			elems[i] = resp.BulkString(a)
		}
		return resp.Array(elems...)
	}

	addr, _ := startTestServer(t, server.WithHandler(echoArgs))

	conn, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()

	pipeline := strings.Join([]string{
		"*1\r\n$4\r\nPING\r\n",
		"*3\r\n$3\r\nSET\r\n$3\r\nkey\r\n$11\r\nhello world\r\n",
		"*2\r\n$3\r\nGET\r\n$3\r\nkey\r\n",
	}, "")
	if _, err := conn.Write([]byte(pipeline)); err != nil {
		t.Fatalf("write pipeline: %v", err)
	}

	r := resp.NewReader(conn)
	want := []resp.Value{
		resp.Array(resp.BulkString("PING")),
		resp.Array(resp.BulkString("SET"), resp.BulkString("key"), resp.BulkString("hello world")),
		resp.Array(resp.BulkString("GET"), resp.BulkString("key")),
	}

	for i, wVal := range want {
		got, err := r.ReadValue()
		if err != nil {
			t.Fatalf("reply %d: %v", i, err)
		}
		if !reflect.DeepEqual(got, wVal) {
			t.Errorf("reply %d: got %+v, want %+v", i, got, wVal)
		}
	}
}

func TestServerProtocolErrorClosesConn(t *testing.T) {
	addr, _ := startTestServer(t)

	conn, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()

	if _, err := conn.Write([]byte("*notanumber\r\n")); err != nil {
		t.Fatalf("write: %v", err)
	}

	r := resp.NewReader(conn)
	got, err := r.ReadValue()
	if err != nil {
		t.Fatalf("expected protocol error reply, got err: %v", err)
	}
	if got.Type != resp.TypeError || !strings.Contains(got.Str, "Protocol error") {
		t.Errorf("got %+v, want protocol error", got)
	}
}

func TestServerConcurrentClients(t *testing.T) {
	addr, _ := startTestServer(t, server.WithHandler(func(_ context.Context, args []string) resp.Value {
		return resp.Integer(int64(len(args)))
	}))

	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			conn, err := net.DialTimeout("tcp", addr, time.Second)
			if err != nil {
				t.Errorf("dial: %v", err)
				return
			}
			defer conn.Close()

			r := resp.NewReader(conn)
			w := resp.NewWriter(conn)
			for range 20 {
				if err := w.WriteValue(resp.Array(resp.BulkString("A"), resp.BulkString("B"))); err != nil {
					t.Errorf("write: %v", err)
					return
				}
				if err := w.Flush(); err != nil {
					t.Errorf("flush: %v", err)
					return
				}
				got, err := r.ReadValue()
				if err != nil {
					t.Errorf("read: %v", err)
					return
				}
				if !reflect.DeepEqual(got, resp.Integer(2)) {
					t.Errorf("got %+v, want Integer(2)", got)
					return
				}
			}
		}()
	}
	wg.Wait()
}

func TestServerEventLoopSerializesExecution(t *testing.T) {
	// Plain non-atomic counter: -race will catch any concurrent execution.
	counter := 0
	addr, _ := startTestServer(t, server.WithHandler(func(_ context.Context, _ []string) resp.Value {
		counter++
		return resp.Integer(int64(counter))
	}))

	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			conn, err := net.DialTimeout("tcp", addr, time.Second)
			if err != nil {
				t.Errorf("dial: %v", err)
				return
			}
			defer conn.Close()

			r := resp.NewReader(conn)
			w := resp.NewWriter(conn)
			for range 25 {
				if err := w.WriteValue(resp.Array(resp.BulkString("PING"))); err != nil {
					t.Errorf("write: %v", err)
					return
				}
				if err := w.Flush(); err != nil {
					t.Errorf("flush: %v", err)
					return
				}
				if _, err := r.ReadValue(); err != nil {
					t.Errorf("read: %v", err)
					return
				}
			}
		}()
	}
	wg.Wait()

	if counter != 250 {
		t.Errorf("counter = %d, want 250", counter)
	}
}

func TestServerMaxClientsCap(t *testing.T) {
	cfg := config.NewConfig()
	cfg.MaxClients = 2
	addr, _ := startTestServerWithConfig(t, cfg, server.WithHandler(func(_ context.Context, args []string) resp.Value {
		return resp.PONG
	}))

	dialAndPing := func() (net.Conn, resp.Value, error) {
		conn, err := net.DialTimeout("tcp", addr, time.Second)
		if err != nil {
			return nil, resp.Value{}, err
		}
		w := resp.NewWriter(conn)
		_ = w.WriteValue(resp.Array(resp.BulkString("PING")))
		_ = w.Flush()
		val, err := resp.NewReader(conn).ReadValue()
		return conn, val, err
	}

	c1, v1, err := dialAndPing()
	if err != nil || !reflect.DeepEqual(v1, resp.PONG) {
		t.Fatalf("client 1: got (%+v, %v), want PONG", v1, err)
	}
	defer c1.Close()

	c2, v2, err := dialAndPing()
	if err != nil || !reflect.DeepEqual(v2, resp.PONG) {
		t.Fatalf("client 2: got (%+v, %v), want PONG", v2, err)
	}
	defer c2.Close()

	// 3rd client should be rejected with max clients error.
	c3, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		t.Fatalf("dial client 3: %v", err)
	}
	defer c3.Close()

	got, err := resp.NewReader(c3).ReadValue()
	if err != nil {
		t.Fatalf("read client 3 rejection: %v", err)
	}
	if got.Type != resp.TypeError || !strings.Contains(got.Str, "max number of clients reached") {
		t.Errorf("client 3 got %+v, want max clients error", got)
	}

	// Closing one client frees a slot.
	_ = c1.Close()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		c4, v4, err := dialAndPing()
		if err == nil && reflect.DeepEqual(v4, resp.PONG) {
			_ = c4.Close()
			return
		}
		if c4 != nil {
			_ = c4.Close()
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("expected a new client to succeed after a slot freed up")
}
