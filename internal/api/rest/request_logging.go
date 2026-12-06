package rest

import (
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"uuid"

	"github.com/AndreiDarashkou/firm-payments/internal/logging"
)

// requestIDHeader carries the request id between nginx, the app and the client.
const requestIDHeader = "X-Request-ID"

// validRequestID limits ids taken from the client or the proxy to a safe, bounded form, so they
// can't inject text into log lines or blow up their size.
var validRequestID = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)

// assignRequestID gives every request an id: the incoming X-Request-ID if it is well-formed
// (nginx sets one), otherwise a new uuid. The id goes into the request context, where the
// logger picks it up, and back to the client in the response header.
func assignRequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get(requestIDHeader)
		if !validRequestID.MatchString(id) {
			id = uuid.New().String()
		}
		w.Header().Set(requestIDHeader, id)
		next.ServeHTTP(w, r.WithContext(logging.WithRequestID(r.Context(), id)))
	})
}

// logRequests writes one access log line per request after it is served. Health checks are
// logged at debug level, so they don't flood the log.
func logRequests(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK}

		next.ServeHTTP(recorder, r)

		level := slog.LevelInfo
		if r.URL.Path == "/healthz" {
			level = slog.LevelDebug
		}
		logger.Log(r.Context(), level, "http request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", recorder.status,
			"duration_s", time.Since(start).Seconds(), // seconds, like nginx's request_time
			"response_bytes", recorder.bytes,
			"client_ip", toClientIP(r),
		)
	})
}

// toClientIP returns the original client address: the first X-Forwarded-For entry set by
// nginx, or the connection's remote address when called directly.
func toClientIP(r *http.Request) string {
	if forwarded := r.Header.Get("X-Forwarded-For"); forwarded != "" {
		first, _, _ := strings.Cut(forwarded, ",")
		return strings.TrimSpace(first)
	}
	return r.RemoteAddr
}

// statusRecorder remembers the status code and body size written through it.
type statusRecorder struct {
	http.ResponseWriter
	status      int
	bytes       int
	wroteHeader bool
}

func (rec *statusRecorder) WriteHeader(status int) {
	if !rec.wroteHeader {
		rec.status, rec.wroteHeader = status, true
	}
	rec.ResponseWriter.WriteHeader(status)
}

func (rec *statusRecorder) Write(b []byte) (int, error) {
	rec.wroteHeader = true
	n, err := rec.ResponseWriter.Write(b)
	rec.bytes += n
	return n, err
}

// Unwrap lets http.ResponseController reach the underlying writer (flush, deadlines).
func (rec *statusRecorder) Unwrap() http.ResponseWriter {
	return rec.ResponseWriter
}
