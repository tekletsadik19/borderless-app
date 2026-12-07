// Command billpay pays billers (schools, hospitals, utilities, airtime,
// vouchers) from a sender's wallet. See this service's README.
package main

import (
	"context"
	"errors"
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

	billpayv1 "github.com/borderless/backend/gen/go/billpay/v1"
	ledgerv1 "github.com/borderless/backend/gen/go/ledger/v1"
	quotesv1 "github.com/borderless/backend/gen/go/quotes/v1"
	walletv1 "github.com/borderless/backend/gen/go/wallet/v1"
	"github.com/borderless/backend/libs/config"
	"github.com/borderless/backend/libs/mobilefront"
	"github.com/borderless/backend/libs/observability"
	"github.com/borderless/backend/libs/pgaccess"
	"github.com/borderless/backend/services/billpay/internal/biller"
	"github.com/borderless/backend/services/billpay/internal/billpay"
	"github.com/borderless/backend/services/billpay/internal/clients"
	"github.com/borderless/backend/services/billpay/internal/postgres"
	"github.com/borderless/backend/services/billpay/internal/server"
)

func main() {
	if err := run(); err != nil {
		observability.NewLogger("billpay").Error("exiting", "error", err)
		os.Exit(1)
	}
}

func run() error {
	logger := observability.NewLogger("billpay")
	otelShutdown, err := observability.Setup(context.Background(), "billpay")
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
	walletConn, err := connect("WALLET_ADDR", "wallet:8080")
	if err != nil {
		return err
	}
	ledgerConn, err := connect("LEDGER_ADDR", "ledger:8080")
	if err != nil {
		return err
	}
	quotesConn, err := connect("QUOTES_FX_ADDR", "quotes-fx:8080")
	if err != nil {
		return err
	}

	// The biller network is simulated until an aggregator contract exists.
	// Production refuses to run on the simulation.
	if os.Getenv("BILLER_SIMULATION_ALLOWED") == "false" {
		return errors.New("no biller adapter is configured and simulation is not allowed here")
	}
	logger.Warn("bill payments are simulated: no biller is actually paid")
	store := &postgres.Store{Pool: pool}
	svc := &billpay.Service{
		Store: store, Wallet: clients.Wallet{Client: walletv1.NewWalletServiceClient(walletConn)},
		Ledger: clients.Ledger{Client: ledgerv1.NewLedgerServiceClient(ledgerConn)},
		Rates:  clients.Rates{Quotes: quotesv1.NewQuotesServiceClient(quotesConn)},
		Biller: &biller.Simulated{}, Logger: logger,
	}

	// Payments the process died in, or whose biller timed out, are finished here.
	go func() {
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		for {
			if n, err := svc.Sweep(ctx, 30*time.Second); err != nil {
				logger.Error("sweeping open bill payments failed", "error", err)
			} else if n > 0 {
				logger.Info("finished open bill payments", "count", n)
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()

	grpcServer := grpc.NewServer(observability.GRPCServerOptions()...)
	impl := &server.Server{Svc: svc, Store: store}
	billpayv1.RegisterBillPayServiceServer(grpcServer, impl)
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

		front = mobilefront.Server(":"+config.GetEnvOrDefault("HTTP_PORT", "8081"), "billpay", identityConn, &billpayv1.BillPayService_ServiceDesc, impl, logger)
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
