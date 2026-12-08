// Command recipients serves proto/borderless/recipients/v1: the sender's
// saved recipients and the name check against the payout partner's
// records before the first send. It never moves money. See this
// service's README.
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

	identityv1 "github.com/borderless/backend/gen/go/identity/v1"
	partneradaptersv1 "github.com/borderless/backend/gen/go/partneradapters/v1"
	privacyv1 "github.com/borderless/backend/gen/go/privacy/v1"
	recipientsv1 "github.com/borderless/backend/gen/go/recipients/v1"
	screeningv1 "github.com/borderless/backend/gen/go/screening/v1"
	"github.com/borderless/backend/libs/bearerauth"
	"github.com/borderless/backend/libs/config"
	"github.com/borderless/backend/libs/connectbridge"
	"github.com/borderless/backend/libs/observability"
	"github.com/borderless/backend/libs/pgaccess"
	"github.com/borderless/backend/libs/piivault"
	"github.com/borderless/backend/services/recipients/internal/clients"
	"github.com/borderless/backend/services/recipients/internal/postgres"
	"github.com/borderless/backend/services/recipients/internal/recipients"
	"github.com/borderless/backend/services/recipients/internal/server"
)

func main() {
	if err := run(); err != nil {
		observability.NewLogger("recipients").Error("exiting", "error", err)
		os.Exit(1)
	}
}

// run contains everything that needs its deferred cleanup to execute
// before the process exits; see the ledger service for the rationale.
func run() error {
	logger := observability.NewLogger("recipients")

	otelShutdown, err := observability.Setup(context.Background(), "recipients")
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

	// Sanctions screening of every new recipient (#68). Compliance being
	// unreachable refuses the add: fail closed.
	complianceConn, err := dial(config.GetEnvOrDefault("COMPLIANCE_ADDR", "compliance:8080"))
	if err != nil {
		return err
	}
	defer func() { _ = complianceConn.Close() }()

	pii, err := newPIIConfig(ctx, pool, logger)
	if err != nil {
		return err
	}
	defer closePIIWrapper(pii.wrapper)
	store, err := postgres.NewSecureRepository(pool, pii.vault, pii.blindKey)
	if err != nil {
		return err
	}
	shredToken, err := piiShredToken()
	if err != nil {
		return err
	}
	if strings.EqualFold(os.Getenv("PII_BACKFILL"), "true") {
		logger.Warn("PII_BACKFILL enabled: sealing legacy recipient rows")
		if err := store.BackfillPII(ctx); err != nil {
			return err
		}
		if err := store.VerifyPII(ctx); err != nil {
			return fmt.Errorf("recipients PII backfill did not complete: %w", err)
		}
		logger.Info("PII_BACKFILL complete")
		return nil
	}
	// Do not serve encrypted writes while legacy plaintext rows remain. The
	// legacy unique index and blind-index constraint cannot enforce uniqueness
	// across both representations during the compatibility window.
	if err := store.VerifyPII(ctx); err != nil {
		return fmt.Errorf("recipients PII migration incomplete; run PII_BACKFILL=true: %w", err)
	}
	if strings.EqualFold(os.Getenv("PII_VERIFY"), "true") {
		logger.Warn("PII_VERIFY enabled: checking for legacy plaintext recipient rows")
		if err := store.VerifyPII(ctx); err != nil {
			return err
		}
		logger.Info("PII_VERIFY complete: no legacy plaintext recipient rows remain")
		return nil
	}
	svc := &recipients.Service{
		Store:     store,
		Names:     clients.Names{Client: partneradaptersv1.NewPartnerAdaptersServiceClient(partnersConn)},
		NewID:     uuid.NewString,
		Now:       time.Now,
		Screening: clients.Screening{Client: screeningv1.NewScreeningServiceClient(complianceConn)},
	}

	grpcServer := grpc.NewServer(observability.GRPCServerOptions()...)
	srv := &server.Server{Svc: svc, AllowDemoUser: strings.EqualFold(os.Getenv("ALLOW_DEMO_USER"), "true"), Logger: logger}
	recipientsv1.RegisterRecipientsServiceServer(grpcServer, srv)
	privacyv1.RegisterPrivacyServiceServer(grpcServer, &server.Privacy{Shredder: store, Token: shredToken})

	// The mobile-facing front: Connect over HTTP, authenticated by the
	// user's bearer token, which identity-auth verifies on every request.
	// Off unless IDENTITY_ADDR is set, so it can never run unauthenticated.
	var httpServer *http.Server
	if identityAddr := os.Getenv("IDENTITY_ADDR"); identityAddr != "" {
		identityConn, err := dial(identityAddr)
		if err != nil {
			return err
		}
		defer func() { _ = identityConn.Close() }()
		mux := http.NewServeMux()
		mux.Handle("/"+recipientsv1.RecipientsService_ServiceDesc.ServiceName+"/", connectbridge.Handler(
			&recipientsv1.RecipientsService_ServiceDesc, srv,
			bearerauth.Interceptor(bearerauth.Identity{Client: identityv1.NewTokenIntrospectionServiceClient(identityConn)}), logger))
		mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
		httpServer = &http.Server{
			Addr:              ":" + config.GetEnvOrDefault("HTTP_PORT", "8081"),
			Handler:           observability.HTTPHandler(mux, "recipients-http"),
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
	reflection.Register(grpcServer)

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

type piiConfig struct {
	vault    *piivault.Vault
	blindKey []byte
	wrapper  piivault.KeyWrapper
}

func closePIIWrapper(wrapper piivault.KeyWrapper) {
	if closer, ok := wrapper.(interface{ Close() error }); ok {
		_ = closer.Close()
	}
}

func piiShredToken() (string, error) {
	if token := os.Getenv("PII_SHRED_TOKEN"); token != "" {
		return token, nil
	}
	if strings.EqualFold(os.Getenv("ALLOW_DEV_PII_KEY"), "true") {
		return "borderless-dev-recipients-pii-shred-token", nil
	}
	return "", errors.New("PII_SHRED_TOKEN is required outside local development")
}

func newPIIConfig(ctx context.Context, pool *pgxpool.Pool, logger *slog.Logger) (*piiConfig, error) {
	if strings.EqualFold(os.Getenv("PII_REQUIRE_KMS"), "true") && os.Getenv("PII_KMS_KEY_NAME") == "" {
		return nil, errors.New("PII_KMS_KEY_NAME is required when PII_REQUIRE_KMS=true")
	}
	decode := func(name string) ([]byte, error) {
		raw := os.Getenv(name)
		if raw == "" {
			return nil, fmt.Errorf("%s is required (base64 32-byte key)", name)
		}
		key, err := base64.StdEncoding.DecodeString(raw)
		if err != nil || len(key) < 32 {
			return nil, fmt.Errorf("%s must decode to at least 32 bytes", name)
		}
		return key, nil
	}
	var kek []byte
	var err error
	if os.Getenv("PII_KMS_KEY_NAME") == "" {
		kek, err = decode("PII_KEK")
		if err != nil {
			if !strings.EqualFold(os.Getenv("ALLOW_DEV_PII_KEY"), "true") {
				return nil, err
			}
			logger.Warn("DEVELOPMENT MODE: recipients PII uses a local development key")
			kek = []byte("borderless-dev-only-pii-kek-0001")
		}
	}
	blind, err := decode("PII_BLIND_INDEX_KEY")
	if err != nil {
		if !strings.EqualFold(os.Getenv("ALLOW_DEV_PII_KEY"), "true") {
			return nil, err
		}
		blind = []byte("borderless-dev-only-blind-index-01")
	}
	var wrapper piivault.KeyWrapper
	if kmsName := os.Getenv("PII_KMS_KEY_NAME"); kmsName != "" {
		wrapper, err = piivault.NewKMSWrapper(ctx, kmsName)
	} else {
		wrapper, err = piivault.NewLocalWrapper(config.GetEnvOrDefault("PII_KEK_NAME", "recipients-env-1"), kek)
	}
	if err != nil {
		return nil, err
	}
	return &piiConfig{vault: piivault.New(pool, wrapper, 5*time.Minute), blindKey: blind, wrapper: wrapper}, nil
}
