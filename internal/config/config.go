package config

import (
	"fmt"
	"os"
	"strings"
)

const (
	defaultPort        = "8080"
	defaultDatabaseURL = "postgres://clinic:clinic_password@localhost:5432/clinic_booking?sslmode=disable"
)

// Config はアプリケーション全体の設定を保持する。
type Config struct {
	Port        string
	DatabaseURL string
}

// Addr は HTTP サーバのリッスンアドレス（例: ":8080"）を返す。
func (c Config) Addr() string {
	return ":" + c.Port
}

// Load は環境変数から設定を読み込む。未設定の項目には開発用デフォルト値を適用する。
func Load() (Config, error) {
	port := getEnvOrDefault("APP_PORT", defaultPort)
	databaseURL := getEnvOrDefault("DATABASE_URL", defaultDatabaseURL)

	if strings.Contains(port, ":") {
		return Config{}, fmt.Errorf("APP_PORT must be a port number without colon: %q", port)
	}

	return Config{
		Port:        port,
		DatabaseURL: databaseURL,
	}, nil
}

func getEnvOrDefault(key, fallback string) string {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	return v
}
