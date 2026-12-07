// Command growth runs referrals and rewards. See this service's README.
package main

import (
	"context"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"

	compliancev1 "github.com/borderless/backend/gen/go/compliance/v1"
	growthv1 "github.com/borderless/backend/gen/go/growth/v1"
	ledgerv1 "github.com/borderless/backend/gen/go/ledger/v1"
	transfersv1 "github.com/borderless/backend/gen/go/transfers/v1"
	"github.com/borderless/backend/libs/config"
	"github.com/borderless/backend/libs/mobilefront"
	"github.com/borderless/backend/libs/observability"
	"github.com/borderless/backend/libs/pgaccess"
	"github.com/borderless/backend/services/growth/internal/clients"
	"github.com/borderless/backend/services/growth/internal/postgres"
	"github.com/borderless/backend/services/growth/internal/referral"
	"github.com/borderless/backend/services/growth/internal/server"
)

func main() {
	if err := run(); err != nil {
		observability.NewLogger("growth").Error("exiting", "error", err)
		os.Exit(1)
	}
}

func run() error {
	logger := observability.NewLogger("growth")
	otelShutdown, err := observability.Setup(context.Background(), "growth")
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

	dial := func(envKey, fallback string) (*grpc.ClientConn, error) {
		return grpc.NewClient(config.GetEnvOrDefault(envKey, fallback), append(observability.GRPCDialOptions(), grpc.WithTransportCredentials(insecure.NewCredentials()))...)
	}
	var conns []*grpc.ClientConn
	defer func() {
		for _, c := range conns {
			_ = c.Close()
		}
	}()
	connect := func(envKey, fallback string) (*grpc.ClientConn, error) {
		c, err := dial(envKey, fallback)
		if err == nil {
			conns = append(conns, c)
		}
		return c, err
	}
	complianceConn, err := connect("COMPLIANCE_ADDR", "compliance:8080")
	if err != nil {
		return err
	}
	transfersConn, err := connect("TRANSFERS_ADDR", "transfers:8080")
	if err != nil {
		return err
	}
	ledgerConn, err := connect("LEDGER_ADDR", "ledger:8080")
	if err != nil {
		return err
	}

	svc := &referral.Service{
		Store: &postgres.Store{Pool: pool}, KYC: clients.KYC{Client: compliancev1.NewComplianceServiceClient(complianceConn)},
		Sends:  clients.Transfers{Client: transfersv1.NewTransfersServiceClient(transfersConn)},
		Ledger: clients.Ledger{Client: ledgerv1.NewLedgerServiceClient(ledgerConn)}, Now: time.Now, Logger: logger,
	}

	// Referrals that qualified since the last pass are paid here, once.
	go func() {
		t := time.NewTicker(5 * time.Minute)
		defer t.Stop()
		for {
			if n, err := svc.Process(ctx); err != nil {
				logger.Error("processing referrals failed", "error", err)
			} else if n > 0 {
				logger.Info("referrals settled", "count", n)
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()

	grpcServer := grpc.NewServer(observability.GRPCServerOptions()...)
	impl := &server.Server{Svc: svc}
	growthv1.RegisterGrowthServiceServer(grpcServer, impl)
	healthServer := health.NewServer()
	healthServer.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
	healthpb.RegisterHealthServer(grpcServer, healthServer)
	reflection.Register(grpcServer)

	// The mobile-facing front: Connect over HTTP, authenticated by the user's
	// bearer token (identity-auth checks it on every request). Off unless
	// IDENTITY_ADDR is set, so it can never run unauthenticated.
	var front *http.Server
	if identityAddr := os.Getenv("IDENTITY_ADDR"); identityAddr != "" {
		identityConn, err := connect("IDENTITY_ADDR", identityAddr)
		if err != nil {
			return err
		}

		front = mobilefront.Server(":"+config.GetEnvOrDefault("HTTP_PORT", "8081"), "growth", identityConn, &growthv1.GrowthService_ServiceDesc, impl, logger)
	} else {
		logger.Info("mobile HTTP front disabled (IDENTITY_ADDR not set)")
	}

	var lc net.ListenConfig
	lis, err := lc.Listen(ctx, "tcp", ":"+config.GetEnvOrDefault("PORT", "8080"))
	if err != nil {
		return err
	}
	runErr := make(chan error, 2)
	go func() {
		logger.Info("starting grpc server", "addr", lis.Addr().String())
		runErr <- grpcServer.Serve(lis)
	}()
	if front != nil {
		go func() {
			logger.Info("starting mobile http front", "addr", front.Addr)
			runErr <- front.ListenAndServe()
		}()
	}
	select {
	case err := <-runErr:
		return err
	case <-ctx.Done():
	}
	logger.Info("shutting down")
	if front != nil {
		shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = front.Shutdown(shutCtx)
	}
	grpcServer.GracefulStop()
	return nil
}
