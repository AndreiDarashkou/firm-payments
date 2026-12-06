// Command server runs the firm payments HTTP service.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/AndreiDarashkou/firm-payments/internal/api/rest"
	"github.com/AndreiDarashkou/firm-payments/internal/config"
	"github.com/AndreiDarashkou/firm-payments/internal/repository"
	"github.com/AndreiDarashkou/firm-payments/internal/service"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	if err := startServer(logger); err != nil {
		logger.Error("server stopped with error", "err", err)
		os.Exit(1)
	}
}

// startServer wires the process-level concerns: config, OS signals, database and the listening socket.
func startServer(logger *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	// Cancelled on SIGINT/SIGTERM — the signal to start a graceful shutdown.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if cfg.MigrateOnStart {
		if err := repository.MigrateSchema(cfg.DatabaseURL); err != nil {
			return err
		}
		logger.Info("database migrations applied")
	}

	pool, err := repository.NewPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	// Manual dependency injection: repository -> service -> HTTP.
	firmRepo := repository.NewFirms(pool)
	firms := service.NewFirms(firmRepo)
	payments := service.NewPayments(firmRepo, repository.NewPayments(pool))
	handler := rest.NewRouter(logger, cfg.RequestTimeout, firms, payments)

	ln, err := net.Listen("tcp", cfg.HTTPAddr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", cfg.HTTPAddr, err)
	}

	return runServer(ctx, ln, handler, cfg, logger)
}

// runServer serves HTTP on ln until ctx is cancelled, then shuts down gracefully:
// it stops accepting connections and waits for in-flight requests up to cfg.ShutdownTimeout.
func runServer(ctx context.Context, ln net.Listener, handler http.Handler, cfg config.Config, logger *slog.Logger) error {
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second, // whole request incl. body: cuts off slow senders
		// Longer than the request deadline, so the 504 written at the deadline still gets out.
		WriteTimeout: cfg.RequestTimeout + 5*time.Second,
		IdleTimeout:  120 * time.Second, // keep-alive connections from nginx
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("http server listening", "addr", ln.Addr().String())
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}

	logger.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}
