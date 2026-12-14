package config_test

import (
	"testing"

	"clinic-booking-api/internal/config"
)

func TestLoad_Defaults(t *testing.T) {
	t.Setenv("APP_PORT", "")
	t.Setenv("DATABASE_URL", "")
	t.Setenv("FIREBASE_PROJECT_ID", "demo-clinic-booking")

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
	if cfg.FirebaseProjectID != "demo-clinic-booking" {
		t.Errorf("got FirebaseProjectID %q, want %q", cfg.FirebaseProjectID, "demo-clinic-booking")
	}
}

func TestLoad_CustomEnv(t *testing.T) {
	t.Setenv("APP_PORT", "9090")
	t.Setenv("DATABASE_URL", "postgres://user:pass@db:5432/testdb?sslmode=disable")
	t.Setenv("FIREBASE_PROJECT_ID", "my-clinic-prod")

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
	if cfg.FirebaseProjectID != "my-clinic-prod" {
		t.Errorf("got FirebaseProjectID %q, want %q", cfg.FirebaseProjectID, "my-clinic-prod")
	}
}

func TestLoad_InvalidPort(t *testing.T) {
	t.Setenv("APP_PORT", ":8080")
	t.Setenv("FIREBASE_PROJECT_ID", "demo-clinic-booking")

	if _, err := config.Load(); err == nil {
		t.Fatal("expected error for port containing colon, got nil")
	}
}

func TestLoad_MissingFirebaseProjectID(t *testing.T) {
	t.Setenv("APP_PORT", "8080")
	t.Setenv("FIREBASE_PROJECT_ID", "")

	if _, err := config.Load(); err == nil {
		t.Fatal("FIREBASE_PROJECT_ID 未設定時はエラーを返す想定")
	}
}
