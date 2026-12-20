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
	"encoding/base64"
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
	"github.com/borderless/backend/libs/piivault"

	auditv1 "github.com/borderless/backend/gen/go/audit/v1"
	compliancev1 "github.com/borderless/backend/gen/go/compliance/v1"
	identityv1 "github.com/borderless/backend/gen/go/identity/v1"
	kycv1 "github.com/borderless/backend/gen/go/kyc/v1"
	partneradaptersv1 "github.com/borderless/backend/gen/go/partneradapters/v1"
	privacyv1 "github.com/borderless/backend/gen/go/privacy/v1"
	screeningv1 "github.com/borderless/backend/gen/go/screening/v1"
	"github.com/borderless/backend/services/compliance/internal/clients"
	"github.com/borderless/backend/services/compliance/internal/compliance"
	"github.com/borderless/backend/services/compliance/internal/kyc"
	"github.com/borderless/backend/services/compliance/internal/limits"
	"github.com/borderless/backend/services/compliance/internal/monitoring"
	"github.com/borderless/backend/services/compliance/internal/postgres"
	"github.com/borderless/backend/services/compliance/internal/privacy"
	"github.com/borderless/backend/services/compliance/internal/screening"
	"github.com/borderless/backend/services/compliance/internal/screening/simulated"
	"github.com/borderless/backend/services/compliance/internal/screening/yente"
	"github.com/borderless/backend/services/compliance/internal/server"
	"github.com/borderless/backend/services/compliance/internal/travel"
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

	otelShutdown, err := observability.Setup(context.Background(), "compliance")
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

	dial := func(addr string) (*grpc.ClientConn, error) {
		return grpc.NewClient(addr, append(observability.GRPCDialOptions(), grpc.WithTransportCredentials(insecure.NewCredentials()))...)
	}
	auditConn, err := dial(config.GetEnvOrDefault("AUDIT_ADDR", "audit:8080"))
	if err != nil {
		return err
	}
	defer func() { _ = auditConn.Close() }()

	// Screening evidence uses the same compliance subject key as KYC/TFR, so
	// one privacy shred destroys every compliance-held personal field while
	// preserving append-only screening and audit facts.
	wrapper, err := newKeyWrapper(ctx, logger)
	if err != nil {
		return err
	}
	defer closePIIWrapper(wrapper)
	vault := piivault.New(pool, wrapper, 5*time.Minute)

	screeningSvc, _, err := newScreeningService(pool, vault, logger, auditv1.NewAuditServiceClient(auditConn))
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
	identityPrivacyConn, err := dial(config.GetEnvOrDefault("IDENTITY_ADDR", "identity-auth:8080"))
	if err != nil {
		return err
	}
	defer func() { _ = identityPrivacyConn.Close() }()
	recipientsPrivacyConn, err := dial(config.GetEnvOrDefault("RECIPIENTS_ADDR", "recipients:8080"))
	if err != nil {
		return err
	}
	defer func() { _ = recipientsPrivacyConn.Close() }()
	notificationsPrivacyConn, err := dial(config.GetEnvOrDefault("NOTIFICATIONS_ADDR", "notifications:8080"))
	if err != nil {
		return err
	}
	defer func() { _ = notificationsPrivacyConn.Close() }()
	identityShredToken, recipientsShredToken, notificationsShredToken, err := piiShredTokens()
	if err != nil {
		return err
	}

	kycPartner := config.GetEnvOrDefault("KYC_PARTNER_ID", "sumsub")
	svc := compliance.New(postgres.NewStore(pool), uuid.NewString, time.Now)
	svc.Parties = screeningSvc
	kycSvc := &kyc.Service{
		Store:     postgres.NewKycStore(pool),
		Sealer:    vault,
		Vendor:    clients.KycVendor{Client: partneradaptersv1.NewPartnerAdaptersServiceClient(partnersConn), PartnerID: kycPartner},
		PartnerID: kycPartner,
		NewID:     uuid.NewString,
		Now:       time.Now,
	}

	// Transfer of Funds Regulation: every payout carries the payer's and
	// payee's information, recorded when the transfer is checked.
	travelSvc := &travel.Service{Store: postgres.NewTravelStore(pool), Identities: kycSvc, Sealer: vault}
	svc.Travel = travelSvc

	// Limits by account tier and payout partner. LIMITS_POLICY (JSON) replaces
	// the built-in table; an invalid one stops the service, never loosens it.
	policy := limits.DefaultPolicy()
	if raw := config.GetEnvOrDefault("LIMITS_POLICY", ""); raw != "" {
		if policy, err = limits.ParsePolicy([]byte(raw)); err != nil {
			return err
		}
	}
	limitsStore := postgres.NewLimitsStore(pool)
	svc.Limits = &limits.Engine{Policy: policy, Spends: limitsStore, Tiers: limitsStore, Now: time.Now}

	// Privacy: a closed or erasure-requested account stops sending money, and
	// its key is destroyed when the AML retention period has passed.
	privacySvc := &privacy.Service{
		Store: postgres.NewPrivacyStore(pool),
		Shredder: privacy.NewRemoteShredder(vault,
			privacy.RemoteTarget{Client: privacyv1.NewPrivacyServiceClient(identityPrivacyConn), Token: identityShredToken},
			privacy.RemoteTarget{Client: privacyv1.NewPrivacyServiceClient(recipientsPrivacyConn), Token: recipientsShredToken},
			privacy.RemoteTarget{Client: privacyv1.NewPrivacyServiceClient(notificationsPrivacyConn), Token: notificationsShredToken}),
		Travel: travelSvc, Identity: kycSvc, Now: time.Now,
	}
	svc.Accounts = privacySvc
	go runErasures(ctx, logger, privacySvc, postgres.Locker{Pool: pool})

	// Transaction monitoring: versioned rules, risk score, cases.
	monitor := &monitoring.Engine{
		Store: postgres.NewMonitoringStore(pool, vault), Rules: monitoring.DefaultRules(),
		Corridor: map[string]monitoring.Risk{}, NewID: uuid.NewString, Now: time.Now,
	}
	svc.Monitor = monitor

	grpcServer := grpc.NewServer(append(observability.GRPCServerOptions(), grpc.MaxRecvMsgSize(maxUploadBytes))...)
	compliancev1.RegisterComplianceServiceServer(grpcServer, &server.Server{Compliance: svc, Kyc: kycSvc, Travel: travelSvc, Tiers: limitsStore, Monitoring: monitor})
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
			Handler:           observability.HTTPHandler(mux, "compliance-http"),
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

// devKEK is the key-encryption key used when ALLOW_DEV_PII_KEY=true and
// PII_KEK is not set: local development only. It protects nothing.
var devKEK = []byte("borderless-dev-only-pii-kek-0001")

// newKeyWrapper builds the key-encryption key from the environment.
// PII_KEK is a base64 32-byte key from the secret store, PII_KEK_NAME names
// it (stored with each wrapped key, so a rotation can be told apart). With
// neither, the service refuses to start unless ALLOW_DEV_PII_KEY=true.
// Production uses Cloud KMS (piivault.KMSWrapper); the stored format does not
// change between the local compatibility wrapper and KMS.
func closePIIWrapper(wrapper piivault.KeyWrapper) {
	if closer, ok := wrapper.(interface{ Close() error }); ok {
		_ = closer.Close()
	}
}

func newKeyWrapper(ctx context.Context, logger *slog.Logger) (piivault.KeyWrapper, error) {
	if strings.EqualFold(os.Getenv("PII_REQUIRE_KMS"), "true") && os.Getenv("PII_KMS_KEY_NAME") == "" {
		return nil, errors.New("PII_KMS_KEY_NAME is required when PII_REQUIRE_KMS=true")
	}
	if kmsName := os.Getenv("PII_KMS_KEY_NAME"); kmsName != "" {
		return piivault.NewKMSWrapper(ctx, kmsName)
	}
	name := config.GetEnvOrDefault("PII_KEK_NAME", "env-1")
	if raw := os.Getenv("PII_KEK"); raw != "" {
		key, err := base64.StdEncoding.DecodeString(raw)
		if err != nil {
			return nil, fmt.Errorf("PII_KEK: not base64: %w", err)
		}
		return piivault.NewLocalWrapper(name, key)
	}
	if !strings.EqualFold(os.Getenv("ALLOW_DEV_PII_KEY"), "true") {
		return nil, errors.New("PII_KEK or PII_KMS_KEY_NAME is required; set ALLOW_DEV_PII_KEY=true only for local development")
	}
	logger.Warn("personal data is sealed with a DEVELOPMENT key (ALLOW_DEV_PII_KEY): never use this outside local development")
	return piivault.NewLocalWrapper("dev", devKEK)
}

func piiShredTokens() (identity, recipients, notifications string, err error) {
	identity = os.Getenv("IDENTITY_PII_SHRED_TOKEN")
	recipients = os.Getenv("RECIPIENTS_PII_SHRED_TOKEN")
	notifications = os.Getenv("NOTIFICATIONS_PII_SHRED_TOKEN")
	if identity != "" && recipients != "" && notifications != "" {
		return identity, recipients, notifications, nil
	}
	if strings.EqualFold(os.Getenv("ALLOW_DEV_PII_KEY"), "true") {
		if identity == "" {
			identity = "borderless-dev-identity-pii-shred-token"
		}
		if recipients == "" {
			recipients = "borderless-dev-recipients-pii-shred-token"
		}
		if notifications == "" {
			notifications = "borderless-dev-notifications-pii-shred-token"
		}
		return identity, recipients, notifications, nil
	}
	return "", "", "", errors.New("IDENTITY_PII_SHRED_TOKEN, RECIPIENTS_PII_SHRED_TOKEN and NOTIFICATIONS_PII_SHRED_TOKEN are required outside local development")
}

// newScreeningService wires sanctions screening from the environment.
func newScreeningService(pool *pgxpool.Pool, vault *piivault.Vault, logger *slog.Logger, audit auditv1.AuditServiceClient) (*screening.Service, *postgres.ScreeningStore, error) {
	thresholds := screening.Thresholds{
		Hit:    envFloat("SCREENING_HIT_THRESHOLD", screening.DefaultThresholds.Hit),
		Review: envFloat("SCREENING_REVIEW_THRESHOLD", screening.DefaultThresholds.Review),
	}
	if err := thresholds.Validate(); err != nil {
		return nil, nil, err
	}
	maxAge, err := time.ParseDuration(config.GetEnvOrDefault("SANCTIONS_LIST_MAX_AGE", screening.DefaultMaxListAge.String()))
	if err != nil || maxAge <= 0 {
		return nil, nil, fmt.Errorf("SANCTIONS_LIST_MAX_AGE: a positive duration is required")
	}
	screener, err := newScreener(logger, thresholds)
	if err != nil {
		return nil, nil, err
	}
	store, err := postgres.NewSecureScreeningStore(pool, vault)
	if err != nil {
		return nil, nil, err
	}
	return &screening.Service{
		Screener:   screener,
		Store:      store, // the vault-backed store: the plain one cannot seal evidence and fails every save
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
	}, store, nil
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

// runErasures destroys the keys of people whose retention has ended, hourly,
// one replica at a time.
func runErasures(ctx context.Context, logger *slog.Logger, svc *privacy.Service, locker screening.Locker) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		unlock, ok, err := locker.TryLock(ctx, "compliance:erasure")
		if err == nil && ok {
			n, perr := svc.ProcessDue(ctx, 100)
			unlock()
			if perr != nil {
				logger.Error("erasure run failed", "error", perr)
			} else if n > 0 {
				logger.Info("erased subjects whose retention ended", "count", n)
			}
		} else if err != nil {
			logger.Error("erasure lock failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
