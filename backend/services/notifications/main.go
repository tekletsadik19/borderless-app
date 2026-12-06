// Command notifications turns domain events into push notifications in the
// person's language, honouring their settings and quiet hours, once per
// event. Internal gRPC only; see this service's README.
package main

import (
	"context"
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

	notificationsv1 "github.com/borderless/backend/gen/go/notifications/v1"
	"github.com/borderless/backend/libs/config"
	"github.com/borderless/backend/libs/observability"
	"github.com/borderless/backend/libs/pgaccess"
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

	prov, err := newProvider(logger)
	if err != nil {
		return err
	}
	store := &postgres.Store{Pool: pool}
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
	notificationsv1.RegisterNotificationsServiceServer(grpcServer, &server.Server{Svc: svc, Store: store})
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
