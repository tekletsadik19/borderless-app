// Command identity-auth owns onboarding, authentication, device binding
// and account freezing. It issues the EdDSA access tokens the rest of
// the platform verifies, and serves token introspection to them. See
// this service's README.
package main

import (
	"context"
	"crypto/ed25519"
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

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"

	identityv1 "github.com/borderless/backend/gen/go/identity/v1"
	identityadminv1 "github.com/borderless/backend/gen/go/identityadmin/v1"
	privacyv1 "github.com/borderless/backend/gen/go/privacy/v1"
	"github.com/borderless/backend/libs/config"
	"github.com/borderless/backend/libs/connectbridge"
	"github.com/borderless/backend/libs/observability"
	"github.com/borderless/backend/libs/pgaccess"
	"github.com/borderless/backend/libs/piivault"
	"github.com/borderless/backend/services/identity-auth/internal/apple"
	"github.com/borderless/backend/services/identity-auth/internal/attest"
	"github.com/borderless/backend/services/identity-auth/internal/auth"
	"github.com/borderless/backend/services/identity-auth/internal/otp"
	"github.com/borderless/backend/services/identity-auth/internal/postgres"
	"github.com/borderless/backend/services/identity-auth/internal/server"
	"github.com/borderless/backend/services/identity-auth/internal/token"
)

func main() {
	if err := run(); err != nil {
		observability.NewLogger("identity-auth").Error("exiting", "error", err)
		os.Exit(1)
	}
}

// signingKey loads the production key, or, only in explicit development
// mode, generates an ephemeral one. Anything else refuses to start:
// silently minting tokens with a throwaway key would invalidate every
// session on each restart and hide a missing secret.
func signingKey(dev bool, logger *slog.Logger) (ed25519.PrivateKey, error) {
	if pem := os.Getenv("JWT_PRIVATE_KEY_PEM"); pem != "" {
		return token.ParsePrivateKeyPEM([]byte(pem))
	}
	if !dev {
		return nil, errors.New("JWT_PRIVATE_KEY_PEM is required (set AUTH_ENV=development for an ephemeral key)")
	}
	logger.Warn("DEVELOPMENT MODE: using an ephemeral signing key; tokens die on restart")
	return token.GenerateKey()
}

// run contains everything that needs its deferred cleanup to actually
// execute before the process exits — os.Exit skips deferred calls.
func run() error {
	logger := observability.NewLogger("identity-auth")

	otelShutdown, err := observability.Setup(context.Background(), "identity-auth")
	if err != nil {
		return err
	}
	defer func() {
		flushCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = otelShutdown(flushCtx)
	}()

	dev := os.Getenv("AUTH_ENV") == "development"

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	dsn := config.MustGetEnv("DATABASE_URL")
	otpSecret := config.MustGetEnv("OTP_HMAC_SECRET")
	if len(otpSecret) < 32 {
		return errors.New("OTP_HMAC_SECRET must be at least 32 bytes")
	}
	key, err := signingKey(dev, logger)
	if err != nil {
		return fmt.Errorf("signing key: %w", err)
	}

	// Real SMS/email delivery and App Attest / Play Integrity verifiers
	// need vendor credentials that don't exist yet. Until they do, the
	// simulated ones are allowed in development only.
	if !dev {
		return errors.New("no production OTP sender or device attestation verifier is implemented; run with AUTH_ENV=development")
	}
	var (
		sender   otp.Sender      = otp.LogSender{Logger: logger}
		verifier attest.Verifier = attest.SimulatedVerifier{}
	)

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

	pii, err := newPIIConfig(ctx, pool, dev, logger)
	if err != nil {
		return err
	}
	defer closePIIWrapper(pii.wrapper)
	store, err := postgres.NewSecureStore(pool, pii.vault, pii.blindKey)
	if err != nil {
		return err
	}
	shredToken, err := piiShredToken(dev)
	if err != nil {
		return err
	}
	if strings.EqualFold(os.Getenv("PII_BACKFILL"), "true") {
		logger.Warn("PII_BACKFILL enabled: sealing legacy identifier rows")
		if err := store.BackfillPII(ctx); err != nil {
			return err
		}
		if err := store.VerifyPII(ctx); err != nil {
			return fmt.Errorf("identity-auth PII backfill did not complete: %w", err)
		}
		logger.Info("PII_BACKFILL complete")
		return nil
	}
	// Do not serve encrypted writes while legacy plaintext rows remain. The
	// legacy unique constraint and blind-index constraint cannot enforce
	// uniqueness across both representations during the compatibility window.
	if err := store.VerifyPII(ctx); err != nil {
		return fmt.Errorf("identity-auth PII migration incomplete; run PII_BACKFILL=true: %w", err)
	}
	if strings.EqualFold(os.Getenv("PII_VERIFY"), "true") {
		logger.Warn("PII_VERIFY enabled: checking for legacy plaintext identifier rows")
		if err := store.VerifyPII(ctx); err != nil {
			return err
		}
		logger.Info("PII_VERIFY complete: no legacy plaintext identifier rows remain")
		return nil
	}
	svc := auth.New(store, token.NewSigner(key, time.Now), otp.NewHasher([]byte(otpSecret)), sender, verifier)
	// Sign in with Apple is optional: it needs the app's bundle ID as the
	// expected audience. Without it the RPC answers Unimplemented.
	if clientID := os.Getenv("APPLE_CLIENT_ID"); clientID != "" {
		svc.Apple = &apple.Verifier{Keys: apple.NewJWKSKeys(), ClientID: clientID}
		logger.Info("sign in with apple enabled", "audience", clientID)
	} else {
		logger.Info("sign in with apple disabled (APPLE_CLIENT_ID not set)")
	}
	// Development only: shorten the resend cooldown so automated flows can
	// request several codes. Production always uses the 60s default.
	if raw := os.Getenv("OTP_RESEND_COOLDOWN_SECONDS"); raw != "" {
		secs, err := strconv.Atoi(raw)
		if err != nil || secs < 1 {
			return errors.New("OTP_RESEND_COOLDOWN_SECONDS must be a positive integer")
		}
		svc.ResendCooldown = time.Duration(secs) * time.Second
		logger.Warn("DEVELOPMENT MODE: shortened OTP resend cooldown", "seconds", secs)
	}
	srv := server.New(svc, logger)

	grpcServer := grpc.NewServer(append(observability.GRPCServerOptions(), grpc.UnaryInterceptor(srv.AuthInterceptor))...)
	identityv1.RegisterIdentityServiceServer(grpcServer, srv)
	identityv1.RegisterTokenIntrospectionServiceServer(grpcServer, srv)
	// Staff actions for the back office: internal port only, like
	// introspection; never added to the public Connect front below.
	identityadminv1.RegisterAccountAdminServiceServer(grpcServer, &server.Admin{Auth: svc, Logger: logger})
	privacyv1.RegisterPrivacyServiceServer(grpcServer, &server.Privacy{Shredder: store, Token: shredToken})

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

	// The public face for mobile clients: the Connect protocol over plain
	// HTTP (TLS terminates at the ingress). Only IdentityService is exposed;
	// token introspection stays on the internal gRPC port.
	mux := http.NewServeMux()
	mux.Handle("/"+identityv1.IdentityService_ServiceDesc.ServiceName+"/",
		connectbridge.Handler(&identityv1.IdentityService_ServiceDesc, srv, srv.AuthInterceptor, logger))
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	httpPort := config.GetEnvOrDefault("HTTP_PORT", "8081")
	httpServer := &http.Server{
		Addr:              ":" + httpPort,
		Handler:           observability.HTTPHandler(mux, "identity-auth-http"),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      35 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	runErr := make(chan error, 2)
	go func() {
		logger.Info("starting grpc server", "port", port)
		runErr <- grpcServer.Serve(lis)
	}()
	go func() {
		logger.Info("starting connect http server", "port", httpPort)
		if err := httpServer.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			runErr <- err
		}
	}()

	select {
	case err := <-runErr:
		return err
	case <-ctx.Done():
	}
	logger.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = httpServer.Shutdown(shutdownCtx)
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

func piiShredToken(dev bool) (string, error) {
	if token := os.Getenv("PII_SHRED_TOKEN"); token != "" {
		return token, nil
	}
	if dev && strings.EqualFold(os.Getenv("ALLOW_DEV_PII_KEY"), "true") {
		return "borderless-dev-identity-pii-shred-token", nil
	}
	return "", errors.New("PII_SHRED_TOKEN is required outside local development")
}

func newPIIConfig(ctx context.Context, pool *pgxpool.Pool, dev bool, logger *slog.Logger) (*piiConfig, error) {
	if strings.EqualFold(os.Getenv("PII_REQUIRE_KMS"), "true") && os.Getenv("PII_KMS_KEY_NAME") == "" {
		return nil, errors.New("PII_KMS_KEY_NAME is required when PII_REQUIRE_KMS=true")
	}
	var kek []byte
	var err error
	if os.Getenv("PII_KMS_KEY_NAME") == "" {
		key := os.Getenv("PII_KEK")
		if key == "" {
			if !dev || !strings.EqualFold(os.Getenv("ALLOW_DEV_PII_KEY"), "true") {
				return nil, errors.New("PII_KEK or PII_KMS_KEY_NAME is required; set ALLOW_DEV_PII_KEY=true only in development")
			}
			logger.Warn("DEVELOPMENT MODE: identity PII uses an ephemeral development key")
			key = base64.StdEncoding.EncodeToString([]byte("borderless-dev-only-pii-kek-0001"))
		}
		kek, err = base64.StdEncoding.DecodeString(key)
		if err != nil {
			return nil, fmt.Errorf("PII_KEK: not base64: %w", err)
		}
	}
	var wrapper piivault.KeyWrapper
	if kmsName := os.Getenv("PII_KMS_KEY_NAME"); kmsName != "" {
		wrapper, err = piivault.NewKMSWrapper(ctx, kmsName)
	} else {
		wrapper, err = piivault.NewLocalWrapper(config.GetEnvOrDefault("PII_KEK_NAME", "identity-auth-env-1"), kek)
	}
	if err != nil {
		return nil, err
	}
	rawBlind := os.Getenv("PII_BLIND_INDEX_KEY")
	if rawBlind == "" {
		if !dev || !strings.EqualFold(os.Getenv("ALLOW_DEV_PII_KEY"), "true") {
			return nil, errors.New("PII_BLIND_INDEX_KEY is required (base64 32-byte key)")
		}
		rawBlind = base64.StdEncoding.EncodeToString([]byte("borderless-dev-only-blind-index-01"))
	}
	blind, err := base64.StdEncoding.DecodeString(rawBlind)
	if err != nil || len(blind) < 32 {
		return nil, errors.New("PII_BLIND_INDEX_KEY must decode to at least 32 bytes")
	}
	return &piiConfig{vault: piivault.New(pool, wrapper, 5*time.Minute), blindKey: blind, wrapper: wrapper}, nil
}
