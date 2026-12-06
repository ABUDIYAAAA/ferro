package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/ABUDIYAAAA/ferro/internal/command"
	"github.com/ABUDIYAAAA/ferro/internal/config"
	"github.com/ABUDIYAAAA/ferro/internal/server"
	"github.com/ABUDIYAAAA/ferro/internal/store"
)

func parseFlags() config.Config {
	cfg := config.NewConfig()
	flag.StringVar(&cfg.Host, "host", config.DefaultHost, "host address to bind to")
	flag.IntVar(&cfg.Port, "port", config.DefaultPort, "port to listen on")
	flag.IntVar(&cfg.MaxClients, "max-clients", config.DefaultMaxClients, "maximum concurrent client connections")
	flag.Parse()
	return cfg
}

func main() {
	cfg := parseFlags()
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st := store.New()
	router := command.NewDefaultRouter(st)
	srv := server.New(
		cfg,
		server.WithLogger(logger),
		server.WithHandler(router.Execute),
		server.WithOnTick(100*time.Millisecond, func() { st.ExpireSample() }),
	)
	if err := srv.ListenAndServe(ctx); err != nil {
		logger.Error("server exited with error", "err", err)
		os.Exit(1)
	}

	logger.Info("ferro shut down cleanly")
}
