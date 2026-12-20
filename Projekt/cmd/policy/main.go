// Command policy runs the policy module: the quality gate CI asks after a scan.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"syscall"

	"iacscanner/internal/platform/config"
	"iacscanner/internal/platform/httpserver"
	"iacscanner/internal/policy/app"
	"iacscanner/internal/policy/domain"
	"iacscanner/internal/policy/findingsclient"
	"iacscanner/internal/policy/httpapi"
)

func main() {
	if err := run(); err != nil {
		slog.Error("policy stopped", "err", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	findingsURL, err := config.MustEnv("FINDINGS_URL")
	if err != nil {
		return err
	}
	maxCritical, err := intEnv("GATE_MAX_CRITICAL", 0)
	if err != nil {
		return err
	}
	maxHigh, err := intEnv("GATE_MAX_HIGH", 0)
	if err != nil {
		return err
	}
	thresholds, err := domain.NewThresholds(maxCritical, maxHigh)
	if err != nil {
		return err
	}

	svc := app.NewService(findingsclient.New(findingsURL), thresholds)
	slog.Info("quality gate thresholds", "max_critical", maxCritical, "max_high", maxHigh)
	return httpserver.Run(ctx, config.Env("HTTP_ADDR", ":8080"), httpapi.NewRouter(svc))
}

func intEnv(key string, fallback int) (int, error) {
	raw := config.Env(key, strconv.Itoa(fallback))
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("environment variable %s must be a whole number, got %q", key, raw)
	}
	return n, nil
}
