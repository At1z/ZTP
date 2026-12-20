// Command scanning runs the scanning module: it scans IaC files for security violations
// and delivers the results to findings through the outbox.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/google/uuid"

	"iacscanner/internal/platform/config"
	"iacscanner/internal/platform/httpserver"
	"iacscanner/internal/platform/postgres"
	"iacscanner/internal/scanning/app"
	"iacscanner/internal/scanning/domain"
	"iacscanner/internal/scanning/findingsclient"
	"iacscanner/internal/scanning/httpapi"
	scanningdb "iacscanner/internal/scanning/postgres"
	"iacscanner/internal/scanning/terraform"
)

const relayInterval = time.Second

func main() {
	if err := run(); err != nil {
		slog.Error("scanning stopped", "err", err)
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
	findingsURL, err := config.MustEnv("FINDINGS_URL")
	if err != nil {
		return err
	}

	pool, err := postgres.Connect(ctx, dbURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	if err := postgres.Migrate(ctx, pool, scanningdb.Schema, scanningdb.Migrations()); err != nil {
		return err
	}

	store := scanningdb.NewStore(pool)
	svc := app.NewService(store, []app.Parser{terraform.Parser{}}, domain.DefaultRules(), time.Now, uuid.NewString)
	relay := app.NewRelay(store, findingsclient.NewPublisher(findingsURL), time.Now)

	relayDone := make(chan struct{})
	go func() {
		defer close(relayDone)
		relay.Run(ctx, relayInterval)
	}()
	defer func() {
		stop() // also when the server fails: the relay must not outlive it
		<-relayDone
	}()

	return httpserver.Run(ctx, config.Env("HTTP_ADDR", ":8080"), httpapi.NewRouter(svc))
}
