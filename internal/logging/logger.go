// Package logging builds the service's structured logger: JSON lines on stdout with the
// standard log/slog keys (time, level, msg), ready for a log shipper (Loki, OpenSearch).
// It imports nothing from the project.
package logging

import (
	"context"
	"io"
	"log/slog"
)

// New returns a JSON logger writing to w at the given minimum level. Every record carries
// attrs (e.g. service, instance) and, when logged with a context, that context's request id.
func New(w io.Writer, level slog.Level, attrs ...slog.Attr) *slog.Logger {
	handler := slog.NewJSONHandler(w, &slog.HandlerOptions{Level: level})
	return slog.New(requestIDHandler{handler.WithAttrs(attrs)})
}

type requestIDKey struct{}

// WithRequestID returns a copy of ctx carrying the request id.
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDKey{}, id)
}

// RequestID returns the request id stored in ctx, or "" if there is none.
func RequestID(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey{}).(string)
	return id
}

// requestIDHandler adds request_id to every record logged with a context that carries one,
// so any layer gets it by logging with *Context methods (InfoContext, ErrorContext, ...).
type requestIDHandler struct {
	slog.Handler
}

func (h requestIDHandler) Handle(ctx context.Context, record slog.Record) error {
	if id := RequestID(ctx); id != "" {
		record.AddAttrs(slog.String("request_id", id))
	}
	return h.Handler.Handle(ctx, record)
}

func (h requestIDHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return requestIDHandler{h.Handler.WithAttrs(attrs)}
}

func (h requestIDHandler) WithGroup(name string) slog.Handler {
	return requestIDHandler{h.Handler.WithGroup(name)}
}
