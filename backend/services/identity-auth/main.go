// Command identity-auth owns onboarding, authentication, device binding
// and account freezing. It issues the EdDSA access tokens the rest of
// the platform verifies, and serves token introspection to them. See
// this service's README.
package main

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"

	identityv1 "github.com/borderless/backend/gen/go/identity/v1"
	"github.com/borderless/backend/libs/config"
	"github.com/borderless/backend/libs/observability"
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
	if err := postgres.Migrate(pool); err != nil {
		return err
	}
	logger.Info("migrations applied")

	svc := auth.New(postgres.NewStore(pool), token.NewSigner(key, time.Now), otp.NewHasher([]byte(otpSecret)), sender, verifier)
	// Sign in with Apple is optional: it needs the app's bundle ID as the
	// expected audience. Without it the RPC answers Unimplemented.
	if clientID := os.Getenv("APPLE_CLIENT_ID"); clientID != "" {
		svc.Apple = &apple.Verifier{Keys: apple.NewJWKSKeys(), ClientID: clientID}
		logger.Info("sign in with apple enabled", "audience", clientID)
	} else {
		logger.Info("sign in with apple disabled (APPLE_CLIENT_ID not set)")
	}
	srv := server.New(svc, logger)

	grpcServer := grpc.NewServer(grpc.UnaryInterceptor(srv.AuthInterceptor))
	identityv1.RegisterIdentityServiceServer(grpcServer, srv)
	identityv1.RegisterTokenIntrospectionServiceServer(grpcServer, srv)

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

	runErr := make(chan error, 1)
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
	grpcServer.GracefulStop()
	return nil
}
