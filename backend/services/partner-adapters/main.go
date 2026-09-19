// Command partner-adapters owns every external partner integration
// (SEPA, cards, telebirr, M-Pesa, Kacha, Yaya, KYC vendor, Ethiopian
// bank). See internal/registry for the adapter registry, internal/
// simulated for the only implementations that exist today, and
// internal/server for the gRPC surface.
package main

import (
	"context"
	"net"
	"os"
	"os/signal"
	"syscall"

	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"

	"github.com/borderless/backend/libs/config"
	"github.com/borderless/backend/libs/observability"

	partneradaptersv1 "github.com/borderless/backend/gen/go/partneradapters/v1"
	"github.com/borderless/backend/services/partner-adapters/internal/postgres"
	"github.com/borderless/backend/services/partner-adapters/internal/registry"
	"github.com/borderless/backend/services/partner-adapters/internal/server"
)

func main() {
	if err := run(); err != nil {
		observability.NewLogger("partner-adapters").Error("exiting", "error", err)
		os.Exit(1)
	}
}

// run contains everything that needs its deferred cleanup to actually
// execute before the process exits — os.Exit skips deferred calls, so
// main() only ever calls it after run() has already returned and every
// defer in this function has already fired.
func run() error {
	logger := observability.NewLogger("partner-adapters")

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

	registryStore := postgres.NewRegistryStore(pool)
	reg := registry.New(registryStore)
	transactions := postgres.NewTransactionsStore(pool)

	grpcServer := grpc.NewServer()
	partneradaptersv1.RegisterPartnerAdaptersServiceServer(grpcServer, server.New(reg, registryStore, transactions))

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
