// Command ledger is the financial system of record — the append-only
// double-entry ledger. See docs/architecture/ARCHITECTURE.md "Ledger"
// and this service's README.
//
// This issue's scope (see GitHub issue #5) is the schema, the
// idempotency/balance invariants, and their enforcement — not yet a
// gRPC API surface (proto/borderless/ledger/v1 doesn't exist yet;
// other services will call into this one once that contract is
// written). main.go therefore only connects, migrates, and exposes a
// health check for now.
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
	"github.com/borderless/backend/services/ledger/internal/postgres"
)

func main() {
	if err := run(); err != nil {
		observability.NewLogger("ledger").Error("exiting", "error", err)
		os.Exit(1)
	}
}

// run contains everything that needs its deferred cleanup to actually
// execute before the process exits — os.Exit skips deferred calls, so
// main() only ever calls it after run() has already returned and every
// defer in this function has already fired.
func run() error {
	logger := observability.NewLogger("ledger")

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	dsn := config.MustGetEnv("DATABASE_URL")

	pool, err := postgres.NewPool(ctx, dsn)
	if err != nil {
		return err
	}
	defer pool.Close()

	if err := postgres.Migrate(pool); err != nil {
		return err
	}
	logger.Info("migrations applied")

	// postgres.NewRepository(pool) + ledger.New(repo) get wired into a
	// gRPC server here once proto/borderless/ledger/v1 exists; both
	// are already implemented and covered by tests in
	// internal/ledger and internal/postgres.

	port := config.GetEnvOrDefault("PORT", "8080")

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := pool.Ping(r.Context()); err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("db unreachable"))
			return
		}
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
