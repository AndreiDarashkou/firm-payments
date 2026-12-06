package logging

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"testing"
)

// decodeLines parses JSON log lines written to buf.
func decodeLines(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var lines []map[string]any
	dec := json.NewDecoder(buf)
	for dec.More() {
		var line map[string]any
		if err := dec.Decode(&line); err != nil {
			t.Fatalf("log output is not JSON lines: %v", err)
		}
		lines = append(lines, line)
	}
	return lines
}

func TestNew(t *testing.T) {
	var buf bytes.Buffer
	logger := New(&buf, slog.LevelInfo, slog.String("service", "firm-payments"))

	logger.Debug("dropped: below the level")
	logger.InfoContext(WithRequestID(context.Background(), "req-1"), "with id", "status", 201)
	logger.With("component", "x").WarnContext(context.Background(), "without id")

	lines := decodeLines(t, &buf)
	if len(lines) != 2 {
		t.Fatalf("got %d lines, want 2: %v", len(lines), lines)
	}
	tests := []struct {
		name string
		line map[string]any
		want map[string]any
		gone []string
	}{
		{
			name: "standard keys, base attrs and request id",
			line: lines[0],
			want: map[string]any{"level": "INFO", "msg": "with id", "service": "firm-payments", "request_id": "req-1", "status": float64(201)},
		},
		{
			name: "no request id in context: no field; With keeps the handler",
			line: lines[1],
			want: map[string]any{"level": "WARN", "msg": "without id", "service": "firm-payments", "component": "x"},
			gone: []string{"request_id"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, ok := tt.line["time"]; !ok {
				t.Errorf("no time key in %v", tt.line)
			}
			for k, v := range tt.want {
				if tt.line[k] != v {
					t.Errorf("%s = %v, want %v", k, tt.line[k], v)
				}
			}
			for _, k := range tt.gone {
				if _, ok := tt.line[k]; ok {
					t.Errorf("unexpected key %s in %v", k, tt.line)
				}
			}
		})
	}
}

func TestRequestID(t *testing.T) {
	if got := RequestID(context.Background()); got != "" {
		t.Errorf("RequestID(empty ctx) = %q, want \"\"", got)
	}
	if got := RequestID(WithRequestID(context.Background(), "abc")); got != "abc" {
		t.Errorf("RequestID = %q, want abc", got)
	}
}
