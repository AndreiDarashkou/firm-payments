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
	"github.com/AndreiDarashkou/firm-payments/internal/logging"
	"github.com/AndreiDarashkou/firm-payments/internal/repository"
	"github.com/AndreiDarashkou/firm-payments/internal/service"
)

func main() {
	cfg, cfgErr := config.Load() // on error cfg is zero: the logger still works at info level
	instance, _ := os.Hostname() // the container id under Docker: tells replicas apart
	logger := logging.New(os.Stdout, cfg.LogLevel,
		slog.String("service", "firm-payments"), slog.String("instance", instance))
	if cfgErr != nil {
		logger.Error("invalid configuration", "err", cfgErr)
		os.Exit(1)
	}

	if err := startServer(cfg, logger); err != nil {
		logger.Error("server stopped with error", "err", err)
		os.Exit(1)
	}
}

// startServer wires the process-level concerns: OS signals, database and the listening socket.
func startServer(cfg config.Config, logger *slog.Logger) error {
	// Never log cfg.DatabaseURL: it contains the password.
	logger.Info("starting", "http_addr", cfg.HTTPAddr, "request_timeout", cfg.RequestTimeout.String(),
		"log_level", cfg.LogLevel.String(), "migrate_on_start", cfg.MigrateOnStart)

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
