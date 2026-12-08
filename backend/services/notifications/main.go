// Command notifications turns domain events into push notifications in the
// person's language, honouring their settings and quiet hours, once per
// event. Internal gRPC only; see this service's README.
package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"

	notificationsv1 "github.com/borderless/backend/gen/go/notifications/v1"
	privacyv1 "github.com/borderless/backend/gen/go/privacy/v1"
	"github.com/borderless/backend/libs/config"
	"github.com/borderless/backend/libs/observability"
	"github.com/borderless/backend/libs/pgaccess"
	"github.com/borderless/backend/libs/piivault"
	"github.com/borderless/backend/services/notifications/internal/notify"
	"github.com/borderless/backend/services/notifications/internal/postgres"
	"github.com/borderless/backend/services/notifications/internal/provider"
	"github.com/borderless/backend/services/notifications/internal/server"
)

func main() {
	if err := run(); err != nil {
		observability.NewLogger("notifications").Error("exiting", "error", err)
		os.Exit(1)
	}
}

func run() error {
	logger := observability.NewLogger("notifications")

	otelShutdown, err := observability.Setup(context.Background(), "notifications")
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
	pii, err := newPIIConfig(ctx, pool, logger)
	if err != nil {
		return err
	}
	defer closePIIWrapper(pii.wrapper)
	store, err := postgres.NewSecureStore(pool, pii.vault, pii.blindKey)
	if err != nil {
		return err
	}
	if strings.EqualFold(os.Getenv("PII_BACKFILL"), "true") {
		logger.Warn("PII_BACKFILL enabled: sealing legacy device tokens")
		if err := store.BackfillPII(ctx); err != nil {
			return err
		}
		if err := store.VerifyPII(ctx); err != nil {
			return fmt.Errorf("notifications PII backfill did not complete: %w", err)
		}
		logger.Info("PII_BACKFILL complete")
		return nil
	}
	if err := store.VerifyPII(ctx); err != nil {
		return fmt.Errorf("notifications PII migration incomplete; run PII_BACKFILL=true: %w", err)
	}
	if strings.EqualFold(os.Getenv("PII_VERIFY"), "true") {
		logger.Warn("PII_VERIFY enabled: checking for legacy device tokens")
		if err := store.VerifyPII(ctx); err != nil {
			return err
		}
		logger.Info("PII_VERIFY complete: no legacy plaintext device tokens remain")
		return nil
	}

	prov, err := newProvider(logger)
	if err != nil {
		return err
	}
	svc := &notify.Service{Store: store, Provider: prov, Now: time.Now}

	// Notifications held back by quiet hours go out when they end.
	go func() {
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		for {
			if n, err := svc.SendDue(ctx, 100); err != nil {
				logger.Error("sending deferred notifications failed", "error", err)
			} else if n > 0 {
				logger.Info("sent deferred notifications", "count", n)
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()

	grpcServer := grpc.NewServer(observability.GRPCServerOptions()...)
	shredToken, err := piiShredToken()
	if err != nil {
		return err
	}
	notificationsv1.RegisterNotificationsServiceServer(grpcServer, &server.Server{Svc: svc, Store: store})
	privacyv1.RegisterPrivacyServiceServer(grpcServer, &server.Privacy{Shredder: store, Token: shredToken})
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
			logger.Warn("DEVELOPMENT MODE: notifications PII uses a local development key")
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
		wrapper, err = piivault.NewLocalWrapper(config.GetEnvOrDefault("PII_KEK_NAME", "notifications-env-1"), kek)
	}
	if err != nil {
		return nil, err
	}
	return &piiConfig{vault: piivault.New(pool, wrapper, 5*time.Minute), blindKey: blind, wrapper: wrapper}, nil
}

func piiShredToken() (string, error) {
	if token := os.Getenv("PII_SHRED_TOKEN"); token != "" {
		return token, nil
	}
	if strings.EqualFold(os.Getenv("ALLOW_DEV_PII_KEY"), "true") {
		return "borderless-dev-notifications-pii-shred-token", nil
	}
	return "", errors.New("PII_SHRED_TOKEN is required outside local development")
}

// newProvider picks APNs when its credentials are configured, otherwise the
// simulator: and refuses the simulator where it is not allowed (production),
// so a deployment with no push credentials fails to start instead of
// silently dropping every notification.
func newProvider(logger *slog.Logger) (notify.Provider, error) {
	keyFile := os.Getenv("APNS_KEY_FILE")
	if keyFile == "" {
		if os.Getenv("NOTIFICATIONS_SIMULATION_ALLOWED") == "false" {
			return nil, errors.New("no push provider is configured (APNS_KEY_FILE) and simulation is not allowed here")
		}
		logger.Warn("push notifications are simulated: nothing is delivered")
		return provider.Simulated{Logger: logger}, nil
	}
	raw, err := os.ReadFile(keyFile) // #nosec G304 G703 -- operator-configured path to a mounted secret
	if err != nil {
		return nil, fmt.Errorf("APNS_KEY_FILE: %w", err)
	}
	key, err := provider.ParseKey(raw)
	if err != nil {
		return nil, err
	}
	endpoint := provider.APNsProduction
	if os.Getenv("APNS_SANDBOX") == "true" {
		endpoint = provider.APNsSandbox
	}
	return &provider.APNs{
		Endpoint: endpoint, Key: key,
		KeyID: config.MustGetEnv("APNS_KEY_ID"), TeamID: config.MustGetEnv("APNS_TEAM_ID"), Topic: config.MustGetEnv("APNS_TOPIC"),
	}, nil
}
