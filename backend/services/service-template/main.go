// Command service-template is the starting point for every new
// Borderless backend service. Copy this directory, rename the module
// and binary, and start replacing the health check with real gRPC
// handlers. Every service should keep this same shape: structured
// logging via backend/libs/observability, config via
// backend/libs/config, and a graceful shutdown on SIGTERM so
// Kubernetes rolling deploys don't drop in-flight requests.
package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/borderless/backend/libs/config"
	"github.com/borderless/backend/libs/observability"
)

func main() {
	if err := run(); err != nil {
		observability.NewLogger("service-template").Error("exiting", "error", err)
		os.Exit(1)
	}
}

// run contains everything that needs its deferred cleanup to actually
// execute before the process exits — os.Exit skips deferred calls, so
// main() only ever calls it after run() has already returned and every
// defer in this function has already fired.
func run() error {
	logger := observability.NewLogger("service-template")

	port := config.GetEnvOrDefault("PORT", "8080")

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	server := &http.Server{
		Addr:    ":" + port,
		Handler: mux,
		// Required (gosec G112): an unbounded header-read timeout lets
		// a slow client hold a connection open indefinitely (Slowloris).
		ReadHeaderTimeout: 5 * time.Second,
	}

	serverErr := make(chan error, 1)
	go func() {
		logger.Info("starting server", "port", port)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
			return
		}
		serverErr <- nil
	}()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	select {
	case err := <-serverErr:
		return err
	case <-ctx.Done():
	}

	logger.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return server.Shutdown(shutdownCtx)
}
