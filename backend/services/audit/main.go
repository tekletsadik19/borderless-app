// Command audit keeps the tamper-evident record of every privileged and
// money action: who did what, to what, when and why. Producers append over
// internal gRPC; records are write-once and hash-chained, and the service
// re-verifies the chain on a timer. See this service's README.
package main

import (
	"context"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"

	auditv1 "github.com/borderless/backend/gen/go/audit/v1"
	"github.com/borderless/backend/libs/config"
	"github.com/borderless/backend/libs/observability"
	"github.com/borderless/backend/libs/pgaccess"
	"github.com/borderless/backend/services/audit/internal/checks"
	"github.com/borderless/backend/services/audit/internal/postgres"
	"github.com/borderless/backend/services/audit/internal/server"
)

func main() {
	if err := run(); err != nil {
		observability.NewLogger("audit").Error("exiting", "error", err)
		os.Exit(1)
	}
}

func run() error {
	logger := observability.NewLogger("audit")

	otelShutdown, err := observability.Setup(context.Background(), "audit")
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

	pool, err := postgres.NewPool(ctx, config.MustGetEnv("DATABASE_URL"))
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

	store := &postgres.Store{Pool: pool}

	every, err := time.ParseDuration(config.GetEnvOrDefault("AUDIT_VERIFY_EVERY", "1h"))
	if err != nil {
		return err
	}
	if every > 0 {
		go (&checks.Checker{Store: store, Logger: logger, Interval: every}).Run(ctx)
	} else {
		logger.Warn("scheduled chain verification disabled (AUDIT_VERIFY_EVERY=0)")
	}

	grpcServer := grpc.NewServer(observability.GRPCServerOptions()...)
	auditv1.RegisterAuditServiceServer(grpcServer, &server.Server{Appender: store, Store: store})
	healthServer := health.NewServer()
	healthServer.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
	healthpb.RegisterHealthServer(grpcServer, healthServer)
	reflection.Register(grpcServer)

	var lc net.ListenConfig
	lis, err := lc.Listen(ctx, "tcp", ":"+config.GetEnvOrDefault("PORT", "8080"))
	if err != nil {
		return err
	}
	runErr := make(chan error, 1)
	go func() {
		logger.Info("starting grpc server", "addr", lis.Addr().String())
		runErr <- grpcServer.Serve(lis)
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
