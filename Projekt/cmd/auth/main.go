package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/go-chi/chi/v5"

	"iacscanner/internal/platform/config"
	"iacscanner/internal/platform/httpserver"
	"iacscanner/internal/platform/postgres"
)

func main() {
	if err := run(); err != nil {
		slog.Error("auth stopped", "err", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	dbURL, err := config.MustEnv("DATABASE_URL")
	if err != nil {
		return err
	}

	pool, err := postgres.Connect(ctx, dbURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	r := chi.NewRouter()
	r.Get("/auth/health", httpserver.Health)

	return httpserver.Run(ctx, config.Env("HTTP_ADDR", ":8080"), r)
}
