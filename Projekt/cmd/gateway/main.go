package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"iacscanner/internal/gateway"
	"iacscanner/internal/platform/config"
	"iacscanner/internal/platform/httpserver"
)

func main() {
	if err := run(); err != nil {
		slog.Error("gateway stopped", "err", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	authURL, err := config.MustEnv("AUTH_URL")
	if err != nil {
		return err
	}

	router, err := gateway.NewRouter(gateway.Routes{AuthURL: authURL})
	if err != nil {
		return err
	}

	return httpserver.Run(ctx, config.Env("HTTP_ADDR", ":8080"), router)
}
