// Command compliance runs the checks the transfer saga performs before
// releasing funds — sanctions screening of the sender and beneficiary,
// then the amount-threshold and velocity rules — the sanctions/PEP
// screening service itself (onboarding, beneficiaries, the daily
// re-screen and list freshness), and owns each user's
// identity-verification (KYC) state. See internal/compliance,
// internal/screening and internal/kyc for the domain logic and
// internal/server for the gRPC surface.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"

	"github.com/borderless/backend/libs/bearerauth"
	"github.com/borderless/backend/libs/config"
	"github.com/borderless/backend/libs/connectbridge"
	"github.com/borderless/backend/libs/observability"
	"github.com/borderless/backend/libs/pgaccess"

	auditv1 "github.com/borderless/backend/gen/go/audit/v1"
	compliancev1 "github.com/borderless/backend/gen/go/compliance/v1"
	identityv1 "github.com/borderless/backend/gen/go/identity/v1"
	kycv1 "github.com/borderless/backend/gen/go/kyc/v1"
	partneradaptersv1 "github.com/borderless/backend/gen/go/partneradapters/v1"
	screeningv1 "github.com/borderless/backend/gen/go/screening/v1"
	"github.com/borderless/backend/services/compliance/internal/clients"
	"github.com/borderless/backend/services/compliance/internal/compliance"
	"github.com/borderless/backend/services/compliance/internal/kyc"
	"github.com/borderless/backend/services/compliance/internal/postgres"
	"github.com/borderless/backend/services/compliance/internal/screening"
	"github.com/borderless/backend/services/compliance/internal/screening/simulated"
	"github.com/borderless/backend/services/compliance/internal/screening/yente"
	"github.com/borderless/backend/services/compliance/internal/server"
)

// maxUploadBytes bounds a mobile request: one KYC photo plus framing.
const maxUploadBytes = kyc.MaxPhotoBytes + 1<<20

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

	dial := func(addr string) (*grpc.ClientConn, error) {
		return grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	}
	auditConn, err := dial(config.GetEnvOrDefault("AUDIT_ADDR", "audit:8080"))
	if err != nil {
		return err
	}
	defer func() { _ = auditConn.Close() }()

	screeningSvc, err := newScreeningService(pool, logger, auditv1.NewAuditServiceClient(auditConn))
	if err != nil {
		return err
	}

	every, err := time.ParseDuration(config.GetEnvOrDefault("SCREENING_EVERY", "15m"))
	if err != nil {
		return fmt.Errorf("SCREENING_EVERY: %w", err)
	}
	if every > 0 {
		batch, err := strconv.Atoi(config.GetEnvOrDefault("SCREENING_BATCH", "100"))
		if err != nil || batch <= 0 {
			return fmt.Errorf("SCREENING_BATCH: a positive integer is required")
		}
		go (&screening.Scheduler{Service: screeningSvc, Locker: postgres.Locker{Pool: pool}, Every: every, Batch: batch}).Run(ctx)
	} else {
		// Without the scheduler no list version is ever recorded, so every
		// payout is held as "lists stale": fail closed, never open.
		logger.Warn("sanctions list refresh and daily re-screen disabled (SCREENING_EVERY=0)")
	}

	// The KYC vendor, through partner-adapters. Connected lazily, so
	// compliance still starts (and checks transfers) while it is down.
	partnersConn, err := dial(config.GetEnvOrDefault("PARTNER_ADAPTERS_ADDR", "partner-adapters:8080"))
	if err != nil {
		return err
	}
	defer func() { _ = partnersConn.Close() }()

	kycPartner := config.GetEnvOrDefault("KYC_PARTNER_ID", "sumsub")
	svc := compliance.New(postgres.NewStore(pool), uuid.NewString, time.Now)
	svc.Parties = screeningSvc
	kycSvc := &kyc.Service{
		Store:     postgres.NewKycStore(pool),
		Vendor:    clients.KycVendor{Client: partneradaptersv1.NewPartnerAdaptersServiceClient(partnersConn), PartnerID: kycPartner},
		PartnerID: kycPartner,
		NewID:     uuid.NewString,
		Now:       time.Now,
	}

	grpcServer := grpc.NewServer(grpc.MaxRecvMsgSize(maxUploadBytes))
	compliancev1.RegisterComplianceServiceServer(grpcServer, &server.Server{Compliance: svc, Kyc: kycSvc})
	screeningv1.RegisterScreeningServiceServer(grpcServer, &server.Screening{Svc: screeningSvc, Logger: logger})
	kycServer := &server.KycServer{Svc: kycSvc, AllowDemoUser: strings.EqualFold(os.Getenv("ALLOW_DEMO_USER"), "true"), Logger: logger}
	kycv1.RegisterKycServiceServer(grpcServer, kycServer)

	// The mobile-facing front: KycService only, never ComplianceService
	// (ClearHold and RecordKycReview are internal), over Connect,
	// authenticated by the user's bearer token, which identity-auth
	// verifies on every request. Off unless IDENTITY_ADDR is set, so it can
	// never run unauthenticated.
	var httpServer *http.Server
	if identityAddr := os.Getenv("IDENTITY_ADDR"); identityAddr != "" {
		identityConn, err := dial(identityAddr)
		if err != nil {
			return err
		}
		defer func() { _ = identityConn.Close() }()
		mux := http.NewServeMux()
		mux.Handle("/"+kycv1.KycService_ServiceDesc.ServiceName+"/", connectbridge.Handler(
			&kycv1.KycService_ServiceDesc, kycServer,
			bearerauth.Interceptor(bearerauth.Identity{Client: identityv1.NewTokenIntrospectionServiceClient(identityConn)}), logger,
			connectbridge.MaxBodyBytes(maxUploadBytes)))
		mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
		httpServer = &http.Server{
			Addr:              ":" + config.GetEnvOrDefault("HTTP_PORT", "8081"),
			Handler:           mux,
			ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout:       60 * time.Second, // a photo over a slow mobile link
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

// newScreeningService wires sanctions screening from the environment.
func newScreeningService(pool *pgxpool.Pool, logger *slog.Logger, audit auditv1.AuditServiceClient) (*screening.Service, error) {
	thresholds := screening.Thresholds{
		Hit:    envFloat("SCREENING_HIT_THRESHOLD", screening.DefaultThresholds.Hit),
		Review: envFloat("SCREENING_REVIEW_THRESHOLD", screening.DefaultThresholds.Review),
	}
	if err := thresholds.Validate(); err != nil {
		return nil, err
	}
	maxAge, err := time.ParseDuration(config.GetEnvOrDefault("SANCTIONS_LIST_MAX_AGE", screening.DefaultMaxListAge.String()))
	if err != nil || maxAge <= 0 {
		return nil, fmt.Errorf("SANCTIONS_LIST_MAX_AGE: a positive duration is required")
	}
	screener, err := newScreener(logger, thresholds)
	if err != nil {
		return nil, err
	}
	return &screening.Service{
		Screener:   screener,
		Store:      postgres.NewScreeningStore(pool),
		Audit:      clients.Audit{Client: audit},
		Thresholds: thresholds,
		Datasets: screening.Datasets{
			Customer:    config.GetEnvOrDefault("SCREENING_CUSTOMER_DATASET", screening.DefaultDatasets.Customer),
			Beneficiary: config.GetEnvOrDefault("SCREENING_BENEFICIARY_DATASET", screening.DefaultDatasets.Beneficiary),
		},
		MaxListAge: maxAge,
		Logger:     logger,
		Now:        time.Now,
		NewID:      uuid.NewString,
		NewAuditID: func() string { return uuid.Must(uuid.NewV7()).String() },
	}, nil
}

// newScreener picks the matching engine: the simulated list unless
// SCREENING_PROVIDER=yente.
func newScreener(logger *slog.Logger, t screening.Thresholds) (screening.Screener, error) {
	switch provider := config.GetEnvOrDefault("SCREENING_PROVIDER", "simulated"); provider {
	case "simulated":
		logger.Warn("sanctions screening is SIMULATED: a built-in list of fictional people, not real sanctions lists")
		return simulated.Screener{}, nil
	case "yente":
		timeout, err := time.ParseDuration(config.GetEnvOrDefault("YENTE_TIMEOUT", "10s"))
		if err != nil || timeout <= 0 {
			return nil, fmt.Errorf("YENTE_TIMEOUT: a positive duration is required")
		}
		base := os.Getenv("YENTE_URL")
		if base == "" {
			return nil, fmt.Errorf("SCREENING_PROVIDER=yente needs YENTE_URL")
		}
		return &yente.Client{
			BaseURL:   base,
			APIKey:    os.Getenv("YENTE_API_KEY"),
			Algorithm: config.GetEnvOrDefault("YENTE_ALGORITHM", "logic-v2"),
			Cutoff:    t.Review,
			HTTP:      &http.Client{Timeout: timeout},
		}, nil
	default:
		return nil, fmt.Errorf("SCREENING_PROVIDER %q: want simulated or yente", provider)
	}
}

// envFloat reads a float variable; an unparsable value becomes -1, which
// Thresholds.Validate refuses, so a typo stops the service rather than
// silently using the default.
func envFloat(key string, fallback float64) float64 {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return -1
	}
	return f
}
