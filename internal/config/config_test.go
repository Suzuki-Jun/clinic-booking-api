package config_test

import (
	"testing"

	"clinic-booking-api/internal/config"
)

func TestLoad_Defaults(t *testing.T) {
	t.Setenv("APP_PORT", "")
	t.Setenv("DATABASE_URL", "")

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.Port != "8080" {
		t.Errorf("got Port %q, want %q", cfg.Port, "8080")
	}
	if cfg.Addr() != ":8080" {
		t.Errorf("got Addr %q, want %q", cfg.Addr(), ":8080")
	}
	if cfg.DatabaseURL == "" {
		t.Error("expected non-empty default DatabaseURL")
	}
}

func TestLoad_CustomEnv(t *testing.T) {
	t.Setenv("APP_PORT", "9090")
	t.Setenv("DATABASE_URL", "postgres://user:pass@db:5432/testdb?sslmode=disable")

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.Port != "9090" {
		t.Errorf("got Port %q, want %q", cfg.Port, "9090")
	}
	if cfg.Addr() != ":9090" {
		t.Errorf("got Addr %q, want %q", cfg.Addr(), ":9090")
	}
	wantDB := "postgres://user:pass@db:5432/testdb?sslmode=disable"
	if cfg.DatabaseURL != wantDB {
		t.Errorf("got DatabaseURL %q, want %q", cfg.DatabaseURL, wantDB)
	}
}

func TestLoad_InvalidPort(t *testing.T) {
	t.Setenv("APP_PORT", ":8080")

	if _, err := config.Load(); err == nil {
		t.Fatal("expected error for port containing colon, got nil")
	}
}
