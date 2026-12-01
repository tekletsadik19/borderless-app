// Command compliance runs the rule-based check (amount threshold,
// velocity) the transfer saga performs before releasing funds. See
// internal/compliance for the domain logic and internal/server for
// the gRPC surface.
package main

import (
	"context"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"

	"github.com/borderless/backend/libs/config"
	"github.com/borderless/backend/libs/observability"
	"github.com/borderless/backend/libs/pgaccess"

	compliancev1 "github.com/borderless/backend/gen/go/compliance/v1"
	"github.com/borderless/backend/services/compliance/internal/compliance"
	"github.com/borderless/backend/services/compliance/internal/postgres"
	"github.com/borderless/backend/services/compliance/internal/server"
)

func main() {
	if err := run(); err != nil {
		observability.NewLogger("compliance").Error("exiting", "error", err)
		os.Exit(1)
	}
}

// run contains everything that needs its deferred cleanup to actually
// execute before the process exits — os.Exit skips deferred calls, so
// main() only ever calls it after run() has already returned and every
// defer in this function has already fired.
func run() error {
	logger := observability.NewLogger("compliance")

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

	store := postgres.NewStore(pool)
	svc := compliance.New(store, uuid.NewString, time.Now)

	grpcServer := grpc.NewServer()
	compliancev1.RegisterComplianceServiceServer(grpcServer, server.New(svc))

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
