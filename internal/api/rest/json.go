package rest

import (
	"encoding/json"
	"net/http"
)

// writeJSON encodes body as JSON with the given status code.
func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	// The status line is already sent, so an encoding error can't change the response.
	_ = json.NewEncoder(w).Encode(body)
}
