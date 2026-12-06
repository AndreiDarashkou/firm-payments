package config

import (
	"log/slog"
	"testing"
	"time"
)

func TestLoad(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		want    Config
		wantErr bool
	}{
		{
			name: "defaults",
			want: defaultConfig(),
		},
		{
			name: "overrides from env",
			env: map[string]string{
				"HTTP_ADDR":        ":9090",
				"REQUEST_TIMEOUT":  "5s",
				"SHUTDOWN_TIMEOUT": "3s",
				"DATABASE_URL":     "postgres://u:p@db:5432/x",
				"MIGRATE_ON_START": "false",
				"LOG_LEVEL":        "debug",
			},
			want: Config{HTTPAddr: ":9090", RequestTimeout: 5 * time.Second, ShutdownTimeout: 3 * time.Second, DatabaseURL: "postgres://u:p@db:5432/x", LogLevel: slog.LevelDebug},
		},
		{
			name: "empty HTTP_ADDR falls back to default",
			env:  map[string]string{"HTTP_ADDR": ""},
			want: defaultConfig(),
		},
		{
			name:    "invalid REQUEST_TIMEOUT",
			env:     map[string]string{"REQUEST_TIMEOUT": "soon"},
			wantErr: true,
		},
		{
			name:    "zero REQUEST_TIMEOUT",
			env:     map[string]string{"REQUEST_TIMEOUT": "0s"},
			wantErr: true,
		},
		{
			name:    "invalid SHUTDOWN_TIMEOUT",
			env:     map[string]string{"SHUTDOWN_TIMEOUT": "soon"},
			wantErr: true,
		},
		{
			name: "LOG_LEVEL is case-insensitive",
			env:  map[string]string{"LOG_LEVEL": "WARN"},
			want: func() Config { c := defaultConfig(); c.LogLevel = slog.LevelWarn; return c }(),
		},
		{
			name:    "invalid LOG_LEVEL",
			env:     map[string]string{"LOG_LEVEL": "loud"},
			wantErr: true,
		},
		{
			name:    "invalid MIGRATE_ON_START",
			env:     map[string]string{"MIGRATE_ON_START": "maybe"},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// t.Setenv restores the previous value after the test; make sure
			// variables from the outer environment don't leak in.
			t.Setenv("HTTP_ADDR", "")
			t.Setenv("REQUEST_TIMEOUT", "30s")
			t.Setenv("SHUTDOWN_TIMEOUT", "10s")
			t.Setenv("DATABASE_URL", "")
			t.Setenv("MIGRATE_ON_START", "true")
			t.Setenv("LOG_LEVEL", "")
			for k, v := range tt.env {
				t.Setenv(k, v)
			}

			got, err := Load()
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if !tt.wantErr && got != tt.want {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func defaultConfig() Config {
	return Config{
		HTTPAddr:        ":8080",
		RequestTimeout:  30 * time.Second,
		ShutdownTimeout: 10 * time.Second,
		DatabaseURL:     DefaultDatabaseURL,
		MigrateOnStart:  true,
	}
}
