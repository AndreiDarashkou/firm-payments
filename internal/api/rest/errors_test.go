package rest

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/AndreiDarashkou/firm-payments/internal/domain"
)

func TestHandleErrors(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantBody   string // compared as JSON
	}{
		{name: "no error keeps handler response", err: nil, wantStatus: http.StatusAccepted, wantBody: `{}`},
		{name: "request error", err: &requestError{status: http.StatusBadRequest, message: "malformed JSON: x"}, wantStatus: http.StatusBadRequest, wantBody: `{"error":"malformed JSON: x"}`},
		{name: "validation error", err: &domain.ValidationError{Field: "name", Reason: "must not be empty"}, wantStatus: http.StatusUnprocessableEntity, wantBody: `{"error":"must not be empty","field":"name"}`},
		{name: "not found", err: fmt.Errorf("get firm: %w", domain.ErrNotFound), wantStatus: http.StatusNotFound, wantBody: `{"error":"not found"}`},
		{name: "already exists", err: domain.ErrAlreadyExists, wantStatus: http.StatusConflict, wantBody: `{"error":"already exists"}`},
		{name: "insufficient funds", err: fmt.Errorf("create payment batch: %w", domain.ErrInsufficientFunds), wantStatus: http.StatusUnprocessableEntity, wantBody: `{"error":"insufficient funds"}`},
		{name: "deadline exceeded", err: fmt.Errorf("create payment batch: %w", context.DeadlineExceeded), wantStatus: http.StatusGatewayTimeout, wantBody: `{"error":"request timeout"}`},
		{name: "unexpected error is hidden", err: errors.New("dial tcp 10.0.0.5:5432: connection refused"), wantStatus: http.StatusInternalServerError, wantBody: `{"error":"internal error"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := handleErrors(slog.New(slog.DiscardHandler), func(w http.ResponseWriter, _ *http.Request) error {
				if tt.err != nil {
					return tt.err
				}
				writeJSON(w, http.StatusAccepted, struct{}{})
				return nil
			})
			rec := httptest.NewRecorder()

			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

			assertResponse(t, rec, tt.wantStatus, tt.wantBody)
		})
	}
}
