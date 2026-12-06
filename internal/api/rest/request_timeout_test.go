package rest

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestLimitRequestDuration(t *testing.T) {
	tests := []struct {
		name       string
		work       time.Duration // how long the handler needs, unless its context ends first
		wantStatus int
		wantBody   string
	}{
		{name: "fast handler is not affected", work: 0, wantStatus: http.StatusOK, wantBody: `{}`},
		{name: "slow handler gets 504", work: time.Minute, wantStatus: http.StatusGatewayTimeout, wantBody: `{"error":"request timeout"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			slow := handleErrors(slog.New(slog.DiscardHandler), func(w http.ResponseWriter, r *http.Request) error {
				select {
				case <-time.After(tt.work):
					writeJSON(w, http.StatusOK, struct{}{})
					return nil
				case <-r.Context().Done():
					return r.Context().Err()
				}
			})
			rec := httptest.NewRecorder()

			limitRequestDuration(20*time.Millisecond, slow).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

			assertResponse(t, rec, tt.wantStatus, tt.wantBody)
		})
	}
}
