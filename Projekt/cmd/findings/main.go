// Command findings runs the findings module: the lifecycle of findings, deduplication and triage.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"iacscanner/internal/findings/app"
	"iacscanner/internal/findings/httpapi"
	"iacscanner/internal/findings/mcpapi"
	findingsdb "iacscanner/internal/findings/postgres"
	"iacscanner/internal/platform/config"
	"iacscanner/internal/platform/httpserver"
	"iacscanner/internal/platform/postgres"
)

func main() {
	if err := run(); err != nil {
		slog.Error("findings stopped", "err", err)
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

	if err := postgres.Migrate(ctx, pool, findingsdb.Schema, findingsdb.Migrations()); err != nil {
		return err
	}

	svc := app.NewService(findingsdb.NewStore(pool), time.Now)
	return httpserver.Run(ctx, config.Env("HTTP_ADDR", ":8080"), httpapi.NewRouter(svc, mcpapi.NewHandler(svc)))
}
