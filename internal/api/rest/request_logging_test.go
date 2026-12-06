package rest

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"uuid"

	"github.com/AndreiDarashkou/firm-payments/internal/logging"
)

func TestAssignRequestID(t *testing.T) {
	tests := []struct {
		name     string
		incoming string
		wantSame bool // the incoming id is kept; otherwise a new uuid is generated
	}{
		{name: "id from nginx is kept", incoming: "0f8e3c2a9b1d4e5f", wantSame: true},
		{name: "no id: generated", incoming: ""},
		{name: "unsafe characters: replaced", incoming: "abc\ninjected"},
		{name: "too long: replaced", incoming: strings.Repeat("a", 129)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var seen string
			h := assignRequestID(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				seen = logging.RequestID(r.Context())
			}))
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if tt.incoming != "" {
				req.Header.Set(requestIDHeader, tt.incoming)
			}
			rec := httptest.NewRecorder()

			h.ServeHTTP(rec, req)

			got := rec.Header().Get(requestIDHeader)
			if got != seen {
				t.Errorf("response header %q differs from context id %q", got, seen)
			}
			if tt.wantSame && got != tt.incoming {
				t.Errorf("id = %q, want incoming %q", got, tt.incoming)
			}
			if !tt.wantSame {
				if u, err := uuid.Parse(got); err != nil || u.String() != got {
					t.Errorf("id = %q, want a generated uuid", got)
				}
			}
		})
	}
}

func TestLogRequests(t *testing.T) {
	tests := []struct {
		name      string
		path      string
		forwarded string
		write     func(w http.ResponseWriter)
		want      map[string]any // fields expected in the access log line; nil: no line at info level
	}{
		{
			name:      "status, size and client ip from nginx",
			path:      "/payments",
			forwarded: "203.0.113.7, 10.0.0.2",
			write: func(w http.ResponseWriter) {
				writeJSON(w, http.StatusUnprocessableEntity, errorResponse{Error: "insufficient funds"})
			},
			want: map[string]any{
				"level": "INFO", "msg": "http request", "method": "POST", "path": "/payments",
				"status": float64(422), "response_bytes": float64(len(`{"error":"insufficient funds"}`) + 1),
				"client_ip": "203.0.113.7", "request_id": "req-42",
			},
		},
		{
			name:  "no explicit WriteHeader means 200",
			path:  "/payments",
			write: func(w http.ResponseWriter) { _, _ = w.Write([]byte("ok")) },
			want:  map[string]any{"status": float64(200), "response_bytes": float64(2), "client_ip": "192.0.2.1:1234"},
		},
		{
			name:  "health checks are below info",
			path:  "/healthz",
			write: func(w http.ResponseWriter) { writeJSON(w, http.StatusOK, struct{}{}) },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			logger := logging.New(&buf, slog.LevelInfo)
			h := assignRequestID(logRequests(logger, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { tt.write(w) })))
			req := httptest.NewRequest(http.MethodPost, tt.path, nil)
			req.Header.Set(requestIDHeader, "req-42")
			if tt.forwarded != "" {
				req.Header.Set("X-Forwarded-For", tt.forwarded)
			}

			h.ServeHTTP(httptest.NewRecorder(), req)

			if tt.want == nil {
				if buf.Len() != 0 {
					t.Fatalf("unexpected log output: %s", buf.String())
				}
				return
			}
			var line map[string]any
			if err := json.Unmarshal(buf.Bytes(), &line); err != nil {
				t.Fatalf("access log is not one JSON line: %v\n%s", err, buf.String())
			}
			for k, v := range tt.want {
				if line[k] != v {
					t.Errorf("%s = %v, want %v", k, line[k], v)
				}
			}
			if _, ok := line["duration_s"].(float64); !ok {
				t.Errorf("duration_s missing or not a number: %v", line["duration_s"])
			}
		})
	}
}
