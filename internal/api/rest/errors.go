package rest

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/AndreiDarashkou/firm-payments/internal/domain"
)

// errorResponse is the body of every non-2xx response.
type errorResponse struct {
	Error string `json:"error"`
	Field string `json:"field,omitempty"`
}

// handlerFunc is an HTTP handler that reports failure by returning an error instead of
// writing the error response itself; handleErrors turns it into an http.HandlerFunc.
type handlerFunc func(w http.ResponseWriter, r *http.Request) error

// requestError is a failure that already knows its HTTP status, e.g. a malformed body.
type requestError struct {
	status  int
	message string
	field   string // JSON path of the offending field, e.g. "payments[0].amount"; may be empty
}

func (e *requestError) Error() string { return e.message }

// handleErrors adapts h to net/http and maps every error it returns to a response in one
// place (the analogue of Spring's @ControllerAdvice).
func handleErrors(logger *slog.Logger, h handlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := h(w, r); err != nil {
			writeError(w, r, logger, err)
		}
	}
}

// writeError maps an error to an HTTP status. Unexpected errors are logged and hidden
// behind a generic 500, so internals (SQL, hosts) never reach the client.
func writeError(w http.ResponseWriter, r *http.Request, logger *slog.Logger, err error) {
	var reqErr *requestError
	var valErr *domain.ValidationError
	switch {
	case errors.As(err, &reqErr):
		writeJSON(w, reqErr.status, errorResponse{Error: reqErr.message, Field: reqErr.field})
	case errors.As(err, &valErr):
		writeJSON(w, http.StatusUnprocessableEntity, errorResponse{Error: valErr.Reason, Field: valErr.Field})
	case errors.Is(err, domain.ErrNotFound):
		writeJSON(w, http.StatusNotFound, errorResponse{Error: "not found"})
	case errors.Is(err, domain.ErrAlreadyExists):
		writeJSON(w, http.StatusConflict, errorResponse{Error: "already exists"})
	case errors.Is(err, domain.ErrIdempotencyKeyReused):
		writeJSON(w, http.StatusUnprocessableEntity, errorResponse{Error: "already used for a different request", Field: "Idempotency-Key"})
	case errors.Is(err, domain.ErrInsufficientFunds):
		writeJSON(w, http.StatusUnprocessableEntity, errorResponse{Error: "insufficient funds"})
	case errors.Is(err, context.DeadlineExceeded):
		logger.WarnContext(r.Context(), "request timed out", "err", err)
		writeJSON(w, http.StatusGatewayTimeout, errorResponse{Error: "request timeout"})
	default:
		logger.ErrorContext(r.Context(), "request failed", "err", err)
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "internal error"})
	}
}
