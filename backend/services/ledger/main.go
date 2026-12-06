// Command ledger is the financial system of record — the append-only
// double-entry ledger. See docs/architecture/ARCHITECTURE.md "Ledger"
// and this service's README.
//
// It serves proto/borderless/ledger/v1 (EnsureAccount, PostEntries) to
// other backend services — never to mobile clients.
package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"

	ledgerv1 "github.com/borderless/backend/gen/go/ledger/v1"
	"github.com/borderless/backend/libs/config"
	"github.com/borderless/backend/libs/observability"
	"github.com/borderless/backend/libs/pgaccess"
	"github.com/borderless/backend/services/ledger/internal/checks"
	"github.com/borderless/backend/services/ledger/internal/ledger"
	"github.com/borderless/backend/services/ledger/internal/postgres"
	"github.com/borderless/backend/services/ledger/internal/server"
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

	otelShutdown, err := observability.Setup(context.Background(), "ledger")
	if err != nil {
		return err
	}
	defer func() {
		flushCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = otelShutdown(flushCtx)
	}()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	dsn := config.MustGetEnv("DATABASE_URL")

	pool, err := postgres.NewPool(ctx, dsn)
	if err != nil {
		return err
	}
	defer pool.Close()

	serve, err := pgaccess.Prepare(ctx, logger, pool, postgres.Migrate, postgres.MutableTables)
	if err != nil {
		return err
	}
	if !serve {
		return nil // MIGRATE_ONLY: the migration Job's work is done
	}

	// Continuous proof the books are right (see internal/checks): every
	// replica runs the checker; an advisory lock lets one work per tick.
	// LEDGER_CHECKS_INTERVAL=0 turns it off (e.g. a one-off debug pod).
	checkEvery, err := time.ParseDuration(config.GetEnvOrDefault("LEDGER_CHECKS_INTERVAL", "15m"))
	if err != nil {
		return fmt.Errorf("LEDGER_CHECKS_INTERVAL: %w", err)
	}
	if checkEvery > 0 {
		checker := &checks.Checker{Pool: pool, Logger: logger, Interval: checkEvery}
		go checker.Run(ctx)
	} else {
		logger.Warn("ledger invariant checks disabled (LEDGER_CHECKS_INTERVAL=0)")
	}

	grpcServer := grpc.NewServer(observability.GRPCServerOptions()...)
	repo := postgres.NewRepository(pool)
	ledgerSrv := server.New(ledger.New(repo))
	ledgerSrv.Entries = repo
	ledgerv1.RegisterLedgerServiceServer(grpcServer, ledgerSrv)

	healthServer := health.NewServer()
	healthServer.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
	healthpb.RegisterHealthServer(grpcServer, healthServer)

	reflection.Register(grpcServer) // grpcurl/local debugging; harmless in staging, disable before a real prod launch if that ever matters.

	port := config.GetEnvOrDefault("PORT", "8080")
	var lc net.ListenConfig
	lis, err := lc.Listen(ctx, "tcp", ":"+port)
	if err != nil {
		return err
	}

	runErr := make(chan error, 1)
	go func() {
		logger.Info("starting grpc server", "port", port)
		if err := grpcServer.Serve(lis); err != nil {
			runErr <- err
			return
		}
		runErr <- nil
	}()

	select {
	case err := <-runErr:
		return err
	case <-ctx.Done():
	}

	logger.Info("shutting down")
	grpcServer.GracefulStop()
	return nil
}
