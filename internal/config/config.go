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
	Port              string
	DatabaseURL       string
	FirebaseProjectID string
}

// Addr は HTTP サーバのリッスンアドレス（例: ":8080"）を返す。
func (c Config) Addr() string {
	return ":" + c.Port
}

// Load は環境変数から設定を読み込む。未設定の任意項目には開発用デフォルト値を適用する。
func Load() (Config, error) {
	port := getEnvOrDefault("APP_PORT", defaultPort)
	databaseURL := getEnvOrDefault("DATABASE_URL", defaultDatabaseURL)
	firebaseProjectID := strings.TrimSpace(os.Getenv("FIREBASE_PROJECT_ID"))

	if strings.Contains(port, ":") {
		return Config{}, fmt.Errorf("APP_PORT にはコロンを含めないポート番号を指定してください: %q", port)
	}
	if firebaseProjectID == "" {
		return Config{}, fmt.Errorf("環境変数 FIREBASE_PROJECT_ID を設定してください")
	}

	return Config{
		Port:              port,
		DatabaseURL:       databaseURL,
		FirebaseProjectID: firebaseProjectID,
	}, nil
}

func getEnvOrDefault(key, fallback string) string {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	return v
}
