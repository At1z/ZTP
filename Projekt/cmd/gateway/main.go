// Command gateway runs the single entry point that authenticates callers and routes requests.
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
	"iacscanner/internal/platform/token"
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
	findingsURL, err := config.MustEnv("FINDINGS_URL")
	if err != nil {
		return err
	}
	scanningURL, err := config.MustEnv("SCANNING_URL")
	if err != nil {
		return err
	}
	policyURL, err := config.MustEnv("POLICY_URL")
	if err != nil {
		return err
	}
	secret, err := config.MustEnv("JWT_SECRET")
	if err != nil {
		return err
	}

	verifier, err := token.NewVerifier([]byte(secret))
	if err != nil {
		return err
	}
	router, err := gateway.NewRouter(gateway.Routes{AuthURL: authURL, FindingsURL: findingsURL, ScanningURL: scanningURL, PolicyURL: policyURL}, verifier)
	if err != nil {
		return err
	}

	return httpserver.Run(ctx, config.Env("HTTP_ADDR", ":8080"), router)
}
