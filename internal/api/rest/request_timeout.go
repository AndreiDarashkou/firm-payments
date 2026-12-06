package rest

import (
	"context"
	"net/http"
	"time"
)

// limitRequestDuration gives every request a deadline. A handler still waiting when it passes
// (for a pool connection, a row lock or a query) gets context.DeadlineExceeded from pgx, its
// transaction is rolled back, and writeError answers 504.
func limitRequestDuration(timeout time.Duration, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
