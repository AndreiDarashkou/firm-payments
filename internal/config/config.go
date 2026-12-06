// Package config loads service settings from environment variables.
package config

import (
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"time"
)

// DefaultDatabaseURL points at the Postgres from deploy/docker-compose.yml, for local runs.
const DefaultDatabaseURL = "postgres://payments:payments@localhost:5432/payments?sslmode=disable"

// Config holds all runtime settings of the service.
type Config struct {
	HTTPAddr        string
	RequestTimeout  time.Duration // keep below nginx proxy_read_timeout (deploy/nginx.conf)
	ShutdownTimeout time.Duration
	DatabaseURL     string
	MigrateOnStart  bool
	LogLevel        slog.Level // minimum level written: debug, info, warn, error
}

// Load reads the configuration from the environment, applying defaults.
func Load() (Config, error) {
	cfg := Config{
		HTTPAddr:        getEnv("HTTP_ADDR", ":8080"),
		RequestTimeout:  30 * time.Second,
		ShutdownTimeout: 10 * time.Second,
		DatabaseURL:     getEnv("DATABASE_URL", DefaultDatabaseURL),
		MigrateOnStart:  true,
	}

	if v, ok := os.LookupEnv("REQUEST_TIMEOUT"); ok {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			return Config{}, fmt.Errorf("parse REQUEST_TIMEOUT %q: must be a positive duration", v)
		}
		cfg.RequestTimeout = d
	}

	if v, ok := os.LookupEnv("SHUTDOWN_TIMEOUT"); ok {
		d, err := time.ParseDuration(v)
		if err != nil {
			return Config{}, fmt.Errorf("parse SHUTDOWN_TIMEOUT: %w", err)
		}
		cfg.ShutdownTimeout = d
	}

	if v, ok := os.LookupEnv("LOG_LEVEL"); ok && v != "" {
		if err := cfg.LogLevel.UnmarshalText([]byte(v)); err != nil {
			return Config{}, fmt.Errorf("parse LOG_LEVEL: %w", err)
		}
	}

	if v, ok := os.LookupEnv("MIGRATE_ON_START"); ok {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return Config{}, fmt.Errorf("parse MIGRATE_ON_START: %w", err)
		}
		cfg.MigrateOnStart = b
	}

	return cfg, nil
}

func getEnv(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}
