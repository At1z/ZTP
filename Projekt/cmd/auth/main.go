// Command auth runs the auth module: registration, login and role management.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"iacscanner/internal/auth/app"
	"iacscanner/internal/auth/httpapi"
	authdb "iacscanner/internal/auth/postgres"
	"iacscanner/internal/platform/config"
	"iacscanner/internal/platform/httpserver"
	"iacscanner/internal/platform/postgres"
	"iacscanner/internal/platform/token"
)

const tokenTTL = 10 * time.Minute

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
	secret, err := config.MustEnv("JWT_SECRET")
	if err != nil {
		return err
	}
	adminLogin, err := config.MustEnv("ADMIN_LOGIN")
	if err != nil {
		return err
	}
	adminPassword, err := config.MustEnv("ADMIN_PASSWORD")
	if err != nil {
		return err
	}

	pool, err := postgres.Connect(ctx, dbURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	if err := postgres.Migrate(ctx, pool, authdb.Schema, authdb.Migrations()); err != nil {
		return err
	}

	issuer, err := token.NewIssuer([]byte(secret), tokenTTL)
	if err != nil {
		return err
	}
	svc := app.NewService(authdb.NewStore(pool), issuer)
	if err := svc.EnsureAdministrator(ctx, adminLogin, adminPassword); err != nil {
		return err
	}

	return httpserver.Run(ctx, config.Env("HTTP_ADDR", ":8080"), httpapi.NewRouter(svc))
}
