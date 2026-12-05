package config

import (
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
			want: Config{HTTPAddr: ":8080", ShutdownTimeout: 10 * time.Second},
		},
		{
			name: "overrides from env",
			env:  map[string]string{"HTTP_ADDR": ":9090", "SHUTDOWN_TIMEOUT": "3s"},
			want: Config{HTTPAddr: ":9090", ShutdownTimeout: 3 * time.Second},
		},
		{
			name: "empty HTTP_ADDR falls back to default",
			env:  map[string]string{"HTTP_ADDR": ""},
			want: Config{HTTPAddr: ":8080", ShutdownTimeout: 10 * time.Second},
		},
		{
			name:    "invalid SHUTDOWN_TIMEOUT",
			env:     map[string]string{"SHUTDOWN_TIMEOUT": "soon"},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// t.Setenv restores the previous value after the test; make sure
			// variables from the outer environment don't leak in.
			t.Setenv("HTTP_ADDR", "")
			t.Setenv("SHUTDOWN_TIMEOUT", "10s")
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
