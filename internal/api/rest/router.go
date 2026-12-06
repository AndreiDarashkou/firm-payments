// Package rest is the HTTP layer: routing, request decoding and response encoding.
package rest

import (
	"log/slog"
	"net/http"
	"time"
)

// NewRouter registers all HTTP routes and returns the root handler.
// Every handler returns its error; handleErrors maps errors to responses in one place.
// Middleware, outermost first: request id → access log → deadline (requestTimeout, 504).
func NewRouter(logger *slog.Logger, requestTimeout time.Duration, firms FirmService, payments PaymentService) http.Handler {
	mux := http.NewServeMux()
	handle := func(pattern string, h handlerFunc) {
		mux.HandleFunc(pattern, handleErrors(logger, h))
	}

	handle("GET /healthz", handleHealth)

	fh := &firmHandlers{svc: firms}
	handle("POST /firms", fh.create)
	handle("GET /firms/{uuid}", fh.get)

	ph := &paymentHandlers{svc: payments}
	handle("POST /payments", ph.create)

	return assignRequestID(logRequests(logger, limitRequestDuration(requestTimeout, mux)))
}

// handleHealth reports that the process is up. It does not check dependencies yet.
func handleHealth(w http.ResponseWriter, _ *http.Request) error {
	writeJSON(w, http.StatusOK, struct{}{})
	return nil
}
