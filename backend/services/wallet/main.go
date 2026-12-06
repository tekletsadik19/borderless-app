// Command wallet serves proto/borderless/wallet/v1: what a user holds in
// each currency, how it got there, and the moves the app makes on it. The
// ledger is the book; this service orchestrates postings and keeps the
// history the app shows. See this service's README.
package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"

	identityv1 "github.com/borderless/backend/gen/go/identity/v1"
	ledgerv1 "github.com/borderless/backend/gen/go/ledger/v1"
	partneradaptersv1 "github.com/borderless/backend/gen/go/partneradapters/v1"
	walletv1 "github.com/borderless/backend/gen/go/wallet/v1"
	"github.com/borderless/backend/libs/bearerauth"
	"github.com/borderless/backend/libs/config"
	"github.com/borderless/backend/libs/connectbridge"
	"github.com/borderless/backend/libs/observability"
	"github.com/borderless/backend/libs/pgaccess"
	"github.com/borderless/backend/services/wallet/internal/clients"
	"github.com/borderless/backend/services/wallet/internal/postgres"
	"github.com/borderless/backend/services/wallet/internal/server"
	"github.com/borderless/backend/services/wallet/internal/wallet"
)

func main() {
	if err := run(); err != nil {
		observability.NewLogger("wallet").Error("exiting", "error", err)
		os.Exit(1)
	}
}

// run contains everything that needs its deferred cleanup to execute
// before the process exits; see the ledger service for the rationale.
func run() error {
	logger := observability.NewLogger("wallet")

	otelShutdown, err := observability.Setup(context.Background(), "wallet")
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
	ledgerConn, err := dial("LEDGER_ADDR", "ledger:8080")
	if err != nil {
		return err
	}
	defer func() { _ = ledgerConn.Close() }()
	partnersConn, err := dial("PARTNER_ADAPTERS_ADDR", "partner-adapters:8080")
	if err != nil {
		return err
	}
	defer func() { _ = partnersConn.Close() }()

	svc := wallet.New(
		clients.Ledger{Client: ledgerv1.NewLedgerServiceClient(ledgerConn)},
		clients.PayIn{Client: partneradaptersv1.NewPartnerAdaptersServiceClient(partnersConn)},
		postgres.NewRepository(pool),
		nil,
	)

	grpcServer := grpc.NewServer(observability.GRPCServerOptions()...)
	walletSrv := server.New(svc, strings.EqualFold(os.Getenv("ALLOW_DEMO_USER"), "true"), logger)
	walletv1.RegisterWalletServiceServer(grpcServer, walletSrv)

	// The mobile-facing front: Connect over HTTP, authenticated by the user's
	// bearer token, which identity-auth verifies on every request. Off unless
	// IDENTITY_ADDR is set, so it can never run unauthenticated.
	var httpServer *http.Server
	if identityAddr := os.Getenv("IDENTITY_ADDR"); identityAddr != "" {
		identityConn, err := dial("IDENTITY_ADDR", identityAddr)
		if err != nil {
			return err
		}
		defer func() { _ = identityConn.Close() }()
		mux := http.NewServeMux()
		mux.Handle("/"+walletv1.WalletService_ServiceDesc.ServiceName+"/", connectbridge.Handler(
			&walletv1.WalletService_ServiceDesc, walletSrv,
			bearerauth.Interceptor(bearerauth.Identity{Client: identityv1.NewTokenIntrospectionServiceClient(identityConn)}), logger))
		mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
		httpServer = &http.Server{
			Addr:              ":" + config.GetEnvOrDefault("HTTP_PORT", "8081"),
			Handler:           observability.HTTPHandler(mux, "wallet-http"),
			ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout:       15 * time.Second,
			WriteTimeout:      35 * time.Second,
			IdleTimeout:       60 * time.Second,
		}
	} else {
		logger.Info("mobile HTTP front disabled (IDENTITY_ADDR not set)")
	}

	healthServer := health.NewServer()
	healthServer.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
	healthpb.RegisterHealthServer(grpcServer, healthServer)
	reflection.Register(grpcServer) // grpcurl/local debugging; disable before a real prod launch if that ever matters.

	port := config.GetEnvOrDefault("PORT", "8080")
	var lc net.ListenConfig
	lis, err := lc.Listen(ctx, "tcp", ":"+port)
	if err != nil {
		return err
	}

	runErr := make(chan error, 2)
	if httpServer != nil {
		go func() {
			logger.Info("starting connect http server", "addr", httpServer.Addr)
			if err := httpServer.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
				runErr <- err
			}
		}()
	}
	go func() {
		logger.Info("starting grpc server", "port", port)
		runErr <- grpcServer.Serve(lis)
	}()

	select {
	case err := <-runErr:
		return err
	case <-ctx.Done():
	}

	logger.Info("shutting down")
	if httpServer != nil {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdownCtx)
	}
	grpcServer.GracefulStop()
	return nil
}
