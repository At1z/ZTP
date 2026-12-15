package config_test

import (
	"testing"

	"iacscanner/internal/platform/config"
)

func TestEnv(t *testing.T) {
	t.Run("returns value when set", func(t *testing.T) {
		t.Setenv("CONFIG_TEST_KEY", "value")

		if got := config.Env("CONFIG_TEST_KEY", "fallback"); got != "value" {
			t.Errorf("Env() = %q, want %q", got, "value")
		}
	})

	t.Run("returns fallback when empty", func(t *testing.T) {
		t.Setenv("CONFIG_TEST_KEY", "")

		if got := config.Env("CONFIG_TEST_KEY", "fallback"); got != "fallback" {
			t.Errorf("Env() = %q, want %q", got, "fallback")
		}
	})
}

func TestMustEnv(t *testing.T) {
	t.Run("returns value when set", func(t *testing.T) {
		t.Setenv("CONFIG_TEST_KEY", "value")

		got, err := config.MustEnv("CONFIG_TEST_KEY")
		if err != nil || got != "value" {
			t.Errorf("MustEnv() = %q, %v; want %q, nil", got, err, "value")
		}
	})

	t.Run("fails when empty", func(t *testing.T) {
		t.Setenv("CONFIG_TEST_KEY", "")

		if _, err := config.MustEnv("CONFIG_TEST_KEY"); err == nil {
			t.Error("MustEnv() error = nil, want error")
		}
	})
}
