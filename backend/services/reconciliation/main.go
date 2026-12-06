// Command reconciliation proves, per payout partner and value date, that
// the partner's statement, the payouts we instructed and our ledger
// bookings agree, and keeps the evidence. It runs the daily
// reconciliations itself and serves an internal API for the back office.
// See this service's README.
package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"

	auditv1 "github.com/borderless/backend/gen/go/audit/v1"
	ledgerv1 "github.com/borderless/backend/gen/go/ledger/v1"
	partneradaptersv1 "github.com/borderless/backend/gen/go/partneradapters/v1"
	reconciliationv1 "github.com/borderless/backend/gen/go/reconciliation/v1"
	"github.com/borderless/backend/libs/config"
	"github.com/borderless/backend/libs/observability"
	"github.com/borderless/backend/libs/pgaccess"
	"github.com/borderless/backend/services/reconciliation/internal/clients"
	"github.com/borderless/backend/services/reconciliation/internal/postgres"
	"github.com/borderless/backend/services/reconciliation/internal/runner"
	"github.com/borderless/backend/services/reconciliation/internal/safeguarding"
	"github.com/borderless/backend/services/reconciliation/internal/server"
)

// defaultPartners are the payout rails at launch (recipients.v1.PayoutRail).
const defaultPartners = "telebirr,mpesa,kacha,yaya,bank,cbeBirr,cashPickup"

func main() {
	if err := run(); err != nil {
		observability.NewLogger("reconciliation").Error("exiting", "error", err)
		os.Exit(1)
	}
}

func run() error {
	logger := observability.NewLogger("reconciliation")

	otelShutdown, err := observability.Setup(context.Background(), "reconciliation")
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

	dial := func(addr string) (*grpc.ClientConn, error) {
		return grpc.NewClient(addr, append(observability.GRPCDialOptions(), grpc.WithTransportCredentials(insecure.NewCredentials()))...)
	}
	partnersConn, err := dial(config.GetEnvOrDefault("PARTNER_ADAPTERS_ADDR", "partner-adapters:8080"))
	if err != nil {
		return err
	}
	defer func() { _ = partnersConn.Close() }()
	ledgerConn, err := dial(config.GetEnvOrDefault("LEDGER_ADDR", "ledger:8080"))
	if err != nil {
		return err
	}
	defer func() { _ = ledgerConn.Close() }()
	auditConn, err := dial(config.GetEnvOrDefault("AUDIT_ADDR", "audit:8080"))
	if err != nil {
		return err
	}
	defer func() { _ = auditConn.Close() }()

	store := &postgres.Store{Pool: pool}
	r := &runner.Runner{
		Sources: clients.Sources{
			Partners: partneradaptersv1.NewPartnerAdaptersServiceClient(partnersConn),
			Ledger:   ledgerv1.NewLedgerServiceClient(ledgerConn),
		},
		Store:  store,
		Logger: logger,
	}

	every, err := time.ParseDuration(config.GetEnvOrDefault("RECON_EVERY", "1h"))
	if err != nil {
		return err
	}
	if every > 0 {
		var partners []string
		for _, p := range strings.Split(config.GetEnvOrDefault("RECON_PARTNERS", defaultPartners), ",") {
			if p = strings.TrimSpace(p); p != "" {
				partners = append(partners, p)
			}
		}
		go (&runner.Scheduler{Runner: r, Pool: pool, Partners: partners, Every: every}).Run(ctx)
	} else {
		logger.Warn("scheduled reconciliation disabled (RECON_EVERY=0)")
	}

	// Safeguarding: every hour, check yesterday per currency until a final
	// result is in (the bank's camt.053 may arrive late), one replica at a time.
	tolerance, err := strconv.ParseInt(config.GetEnvOrDefault("SAFEGUARDING_EXCESS_TOLERANCE_MINOR", "100000"), 10, 64)
	if err != nil {
		return fmt.Errorf("SAFEGUARDING_EXCESS_TOLERANCE_MINOR: %w", err)
	}
	sg := &safeguarding.Checker{
		Required: clients.Owed{Ledger: ledgerv1.NewLedgerServiceClient(ledgerConn)},
		Store:    store, Logger: logger, ExcessTolerance: tolerance,
	}
	if every > 0 {
		currencies := splitList(config.GetEnvOrDefault("SAFEGUARDING_CURRENCIES", "EUR"))
		go func() {
			t := time.NewTicker(every)
			defer t.Stop()
			for {
				if _, err := store.WithLock(ctx, "reconciliation:safeguarding", func(ctx context.Context) error { return sg.Daily(ctx, currencies) }); err != nil && ctx.Err() == nil {
					logger.Error("safeguarding check failed to run", "error", err)
				}
				select {
				case <-ctx.Done():
					return
				case <-t.C:
				}
			}
		}()
	}

	grpcServer := grpc.NewServer(observability.GRPCServerOptions()...)
	reconciliationv1.RegisterReconciliationServiceServer(grpcServer, &server.Server{
		Runner: r, Store: store, Logger: logger,
		Audit:        clients.Audit{Client: auditv1.NewAuditServiceClient(auditConn)},
		Safeguarding: sg,
	})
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

func splitList(v string) []string {
	var out []string
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
