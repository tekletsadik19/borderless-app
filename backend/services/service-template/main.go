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
	}

	go func() {
		logger.Info("starting server", "port", port)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server error", "error", err)
			os.Exit(1)
		}
	}()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()

	logger.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Error("graceful shutdown failed", "error", err)
		os.Exit(1)
	}
}
