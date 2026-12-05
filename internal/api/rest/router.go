// Package rest is the HTTP layer: routing, request decoding and response encoding.
package rest

import (
	"net/http"
)

// NewRouter registers all HTTP routes and returns the root handler.
func NewRouter() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", health)
	return mux
}

// health reports that the process is up. It does not check dependencies yet.
func health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, struct{}{})
}
