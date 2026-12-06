// Command savings serves proto/borderless/savings/v1: letting users move
// money between Wallet and Savings and earn a variable yield on it. See
// this service's README and docs/product for the Savings spec.
//
// Money moves through the ledger (double-entry) and the yield partner
// (via partner-adapters, simulated until a contract exists). A daily
// accrual job credits yield; it is idempotent per account and day.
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

	compliancev1 "github.com/borderless/backend/gen/go/compliance/v1"
	identityv1 "github.com/borderless/backend/gen/go/identity/v1"
	ledgerv1 "github.com/borderless/backend/gen/go/ledger/v1"
	partneradaptersv1 "github.com/borderless/backend/gen/go/partneradapters/v1"
	savingsv1 "github.com/borderless/backend/gen/go/savings/v1"
	"github.com/borderless/backend/libs/bearerauth"
	"github.com/borderless/backend/libs/config"
	"github.com/borderless/backend/libs/connectbridge"
	"github.com/borderless/backend/libs/observability"
	"github.com/borderless/backend/libs/pgaccess"
	"github.com/borderless/backend/services/savings/internal/clients"
	"github.com/borderless/backend/services/savings/internal/postgres"
	"github.com/borderless/backend/services/savings/internal/savings"
	"github.com/borderless/backend/services/savings/internal/server"
)

func main() {
	if err := run(); err != nil {
		observability.NewLogger("savings").Error("exiting", "error", err)
		os.Exit(1)
	}
}

// run contains everything that needs its deferred cleanup to execute
// before the process exits; see the ledger service for the rationale.
func run() error {
	logger := observability.NewLogger("savings")

	otelShutdown, err := observability.Setup(context.Background(), "savings")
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
	complianceConn, err := dial("COMPLIANCE_ADDR", "compliance:8080")
	if err != nil {
		return err
	}
	defer func() { _ = complianceConn.Close() }()

	partnerID := config.GetEnvOrDefault("YIELD_PARTNER_ID", "sim_yield")
	svc := savings.New(
		postgres.NewRepository(pool),
		clients.Ledger{Client: ledgerv1.NewLedgerServiceClient(ledgerConn)},
		clients.Yield{Client: partneradaptersv1.NewPartnerAdaptersServiceClient(partnersConn), PartnerID: partnerID},
		clients.Compliance{Client: compliancev1.NewComplianceServiceClient(complianceConn)},
		savings.Config{
			PartnerID:  partnerID,
			Currencies: []string{"EUR"},
			// Enforced unless explicitly turned off (WALLET_FUNDS_CHECK=off).
			EnforceWalletFunds: !strings.EqualFold(os.Getenv("WALLET_FUNDS_CHECK"), "off"),
		},
		nil,
	)

	grpcServer := grpc.NewServer(observability.GRPCServerOptions()...)
	savingsSrv := server.New(svc, strings.EqualFold(os.Getenv("ALLOW_DEMO_USER"), "true"))
	savingsv1.RegisterSavingsServiceServer(grpcServer, savingsSrv)

	// The mobile-facing front: Connect over HTTP, authenticated by the
	// user's bearer token, which identity-auth verifies on every request.
	// Off unless IDENTITY_ADDR is set, so it can never run unauthenticated.
	var httpServer *http.Server
	if identityAddr := os.Getenv("IDENTITY_ADDR"); identityAddr != "" {
		identityConn, err := dial("IDENTITY_ADDR", identityAddr)
		if err != nil {
			return err
		}
		defer func() { _ = identityConn.Close() }()
		mux := http.NewServeMux()
		mux.Handle("/"+savingsv1.SavingsService_ServiceDesc.ServiceName+"/", connectbridge.Handler(
			&savingsv1.SavingsService_ServiceDesc, savingsSrv,
			bearerauth.Interceptor(bearerauth.Identity{Client: identityv1.NewTokenIntrospectionServiceClient(identityConn)}), logger))
		mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
		httpServer = &http.Server{
			Addr:              ":" + config.GetEnvOrDefault("HTTP_PORT", "8081"),
			Handler:           observability.HTTPHandler(mux, "savings-http"),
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

	reflection.Register(grpcServer) // grpcurl/local debugging; harmless in staging, disable before a real prod launch if that ever matters.

	port := config.GetEnvOrDefault("PORT", "8080")
	var lc net.ListenConfig
	lis, err := lc.Listen(ctx, "tcp", ":"+port)
	if err != nil {
		return err
	}

	// Accrual runs on a timer and is idempotent per (account, day), so a
	// restart or an overlapping run never double-credits. The job is
	// re-run hourly so a day that failed partway is completed.
	go accrualLoop(ctx, svc, logger)
	go maintenanceLoop(ctx, svc, logger, "EUR")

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
	if httpServer != nil {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdownCtx)
	}
	grpcServer.GracefulStop()
	return nil
}

type accruer interface {
	AccrueDay(ctx context.Context, day time.Time) (savings.AccrualSummary, error)
}

type maintainer interface {
	RecoverPending(ctx context.Context, olderThan time.Duration) (savings.RecoverSummary, error)
	Reconcile(ctx context.Context, currency string) (savings.Reconciliation, error)
}

type infoLogger interface {
	Info(msg string, args ...any)
	Error(msg string, args ...any)
}

func accrualLoop(ctx context.Context, svc accruer, logger infoLogger) {
	runOnce := func() {
		sum, err := svc.AccrueDay(ctx, time.Now())
		if err != nil {
			logger.Error("yield accrual failed", "error", err)
			return
		}
		logger.Info("yield accrual", "credited", sum.Credited, "skipped", sum.Skipped, "failed", sum.Failed)
	}
	runOnce()
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			runOnce()
		}
	}
}

// maintenanceLoop resumes moves stuck pending and checks that what we
// owe users matches what the partner holds. A discrepancy with nothing
// in flight is logged at error level so an alert can key on it.
func maintenanceLoop(ctx context.Context, svc maintainer, logger infoLogger, currency string) {
	runOnce := func() {
		rec, err := svc.RecoverPending(ctx, 2*time.Minute)
		if err != nil {
			logger.Error("pending move recovery failed", "error", err)
		} else if rec.Resolved+rec.StillPending > 0 {
			logger.Info("pending move recovery", "resolved", rec.Resolved, "still_pending", rec.StillPending)
		}

		r, err := svc.Reconcile(ctx, currency)
		switch {
		case err != nil:
			logger.Error("reconciliation failed", "error", err)
		case r.Drift != 0 && r.PendingMoves == 0:
			logger.Error("savings reconciliation drift", "currency", r.Currency, "owed", r.Owed, "partner_held", r.PartnerHeld, "drift", r.Drift)
		}
	}
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			runOnce()
		}
	}
}
