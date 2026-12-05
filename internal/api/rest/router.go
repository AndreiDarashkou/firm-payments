// Package rest is the HTTP layer: routing, request decoding and response encoding.
package rest

import (
	"log/slog"
	"net/http"
)

// NewRouter registers all HTTP routes and returns the root handler.
func NewRouter(logger *slog.Logger, firms FirmService, payments PaymentService) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", handleHealth)

	fh := &firmHandlers{svc: firms, logger: logger}
	mux.HandleFunc("POST /firms", fh.create)
	mux.HandleFunc("GET /firms/{uuid}", fh.get)

	ph := &paymentHandlers{svc: payments, logger: logger}
	mux.HandleFunc("POST /payments", ph.create)

	return mux
}

// handleHealth reports that the process is up. It does not check dependencies yet.
func handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, struct{}{})
}
