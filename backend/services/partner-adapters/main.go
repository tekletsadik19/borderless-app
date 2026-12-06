// Command partner-adapters owns every external partner integration
// (SEPA, cards, telebirr, M-Pesa, Kacha, Yaya, KYC vendor, Ethiopian
// bank). See internal/registry for the adapter registry, internal/
// simulated for the only implementations that exist today, and
// internal/server for the gRPC surface.
package main

import (
	"context"
	"errors"
	"log/slog"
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

	"github.com/borderless/backend/libs/adapters"
	"github.com/borderless/backend/libs/config"
	"github.com/borderless/backend/libs/observability"
	"github.com/borderless/backend/libs/pgaccess"

	compliancev1 "github.com/borderless/backend/gen/go/compliance/v1"
	partneradaptersv1 "github.com/borderless/backend/gen/go/partneradapters/v1"
	"github.com/borderless/backend/services/partner-adapters/internal/ops"
	"github.com/borderless/backend/services/partner-adapters/internal/postgres"
	"github.com/borderless/backend/services/partner-adapters/internal/registry"
	"github.com/borderless/backend/services/partner-adapters/internal/server"
	"github.com/borderless/backend/services/partner-adapters/internal/sumsub"
	"github.com/borderless/backend/services/partner-adapters/internal/webhook"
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

	otelShutdown, err := observability.Setup(context.Background(), "partner-adapters")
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

	registryStore := postgres.NewRegistryStore(pool)
	// Production sets PARTNER_SIMULATION_ALLOWED=false: a partner without a
	// live registry row then fails closed instead of being simulated.
	allowSimulation := !strings.EqualFold(strings.TrimSpace(os.Getenv("PARTNER_SIMULATION_ALLOWED")), "false")
	reg := registry.NewWithPolicy(registryStore, allowSimulation)
	if !allowSimulation {
		live, err := registryStore.HasLiveModes(ctx)
		switch {
		case err != nil:
			logger.Error("partner simulation is disabled and the registry could not be read", "error", err)
		case !live:
			logger.Error("partner simulation is disabled and no partner has a LIVE registry row: every partner call will fail until one is configured")
		default:
			logger.Info("partner simulation disabled: only partners with a LIVE registry row are served")
		}
	}
	transactions := postgres.NewTransactionsStore(pool)
	kycStore := postgres.NewKycStore(pool)

	// The real KYC vendor, only when credentials are configured. Without
	// them every KYC partner stays simulated, whatever the registry says
	// (a LIVE mode then fails closed with FAILED_PRECONDITION).
	var kycLive server.LiveKycVendor
	sumsubClient, err := sumsubFromEnv()
	if err != nil {
		return err
	}
	if sumsubClient != nil {
		kycLive = sumsubClient
		logger.Info("sumsub configured", "mode", sumsubClient.Mode())
	}
	srv := server.New(reg, registryStore, transactions, kycStore, kycLive)

	// KYC document uploads carry an image of up to server.MaxKycDocumentBytes.
	grpcServer := grpc.NewServer(append(observability.GRPCServerOptions(), grpc.MaxRecvMsgSize(server.MaxKycDocumentBytes+1<<20))...)
	partneradaptersv1.RegisterPartnerAdaptersServiceServer(grpcServer, srv)

	webhookServer, closeWebhook, err := newWebhookServer(logger, srv, kycStore, sumsubClient)
	if err != nil {
		return err
	}
	defer closeWebhook()
	if webhookServer != nil {
		go func() {
			logger.Info("starting kyc webhook server", "addr", webhookServer.Addr)
			if err := webhookServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				logger.Error("kyc webhook server stopped", "error", err)
			}
		}()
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

	// Ops control panel on its own port so it can be firewalled
	// separately from the service-to-service gRPC port. Disabled unless
	// an admin token is configured: never an unauthenticated panel.
	var opsServer *http.Server
	if token := os.Getenv("OPS_ADMIN_TOKEN"); token != "" {
		if len(token) < 16 {
			return errors.New("OPS_ADMIN_TOKEN must be at least 16 characters")
		}
		opsServer = &http.Server{
			Addr:              ":" + config.GetEnvOrDefault("OPS_PORT", "8090"),
			Handler:           observability.HTTPHandler(ops.New(registryStore, token), "partner-adapters-ops"),
			ReadHeaderTimeout: 5 * time.Second,
		}
		go func() {
			logger.Info("starting ops control panel", "addr", opsServer.Addr)
			if err := opsServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				logger.Error("ops control panel stopped", "error", err)
			}
		}()
	} else {
		logger.Info("ops control panel disabled (OPS_ADMIN_TOKEN not set)")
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
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if opsServer != nil {
		_ = opsServer.Shutdown(shutdownCtx)
	}
	if webhookServer != nil {
		_ = webhookServer.Shutdown(shutdownCtx)
	}
	grpcServer.GracefulStop()
	return nil
}

// sumsubFromEnv builds the Sumsub client from SUMSUB_APP_TOKEN,
// SUMSUB_SECRET_KEY and SUMSUB_LEVEL_NAME (optionally SUMSUB_BASE_URL).
// None set: nil, Sumsub is not configured. Some set: an error, so a
// half-configured deployment fails at startup rather than at the first
// verification.
func sumsubFromEnv() (*sumsub.Client, error) {
	cfg := sumsub.Config{
		BaseURL:   os.Getenv("SUMSUB_BASE_URL"),
		AppToken:  os.Getenv("SUMSUB_APP_TOKEN"),
		SecretKey: os.Getenv("SUMSUB_SECRET_KEY"),
		LevelName: os.Getenv("SUMSUB_LEVEL_NAME"),
	}
	if cfg.AppToken == "" && cfg.SecretKey == "" && cfg.LevelName == "" {
		return nil, nil
	}
	return sumsub.New(cfg, nil, nil)
}

// newWebhookServer serves Sumsub's webhooks on WEBHOOK_PORT (default 8070)
// at /webhooks/sumsub, on their own port so only that path is exposed to
// the internet. It needs Sumsub, SUMSUB_WEBHOOK_SECRET and the compliance
// service (COMPLIANCE_ADDR), which owns the verification state; without a
// secret it is off. The returned close func is always safe to call.
func newWebhookServer(logger *slog.Logger, srv *server.Server, records *postgres.KycStore, client *sumsub.Client) (*http.Server, func(), error) {
	noop := func() {}
	secret := os.Getenv("SUMSUB_WEBHOOK_SECRET")
	if secret == "" {
		logger.Info("kyc webhook server disabled (SUMSUB_WEBHOOK_SECRET not set)")
		return nil, noop, nil
	}
	if client == nil {
		return nil, noop, errors.New("SUMSUB_WEBHOOK_SECRET is set but Sumsub is not configured")
	}
	if len(secret) < 16 {
		return nil, noop, errors.New("SUMSUB_WEBHOOK_SECRET must be at least 16 characters")
	}
	conn, err := grpc.NewClient(config.MustGetEnv("COMPLIANCE_ADDR"), append(observability.GRPCDialOptions(), grpc.WithTransportCredentials(insecure.NewCredentials()))...)
	if err != nil {
		return nil, noop, err
	}
	mux := http.NewServeMux()
	mux.Handle("/webhooks/sumsub", &webhook.Handler{
		PartnerID: server.SumsubPartnerID,
		Secret:    []byte(secret),
		Sandbox:   client.Mode() == adapters.ModeLiveSandbox,
		Records:   records,
		Fetch:     srv.FetchKycReview,
		Sink:      webhook.ComplianceSink{Client: compliancev1.NewComplianceServiceClient(conn)},
		Logger:    logger,
	})
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	return &http.Server{
		Addr:              ":" + config.GetEnvOrDefault("WEBHOOK_PORT", "8070"),
		Handler:           observability.HTTPHandler(mux, "partner-adapters-webhook"),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}, func() { _ = conn.Close() }, nil
}
