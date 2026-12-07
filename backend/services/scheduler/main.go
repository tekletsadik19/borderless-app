// Command scheduler runs the things that happen later: recurring transfers
// and rate alerts. See this service's README.
package main

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"

	notificationsv1 "github.com/borderless/backend/gen/go/notifications/v1"
	quotesv1 "github.com/borderless/backend/gen/go/quotes/v1"
	schedulerv1 "github.com/borderless/backend/gen/go/scheduler/v1"
	transfersv1 "github.com/borderless/backend/gen/go/transfers/v1"
	"github.com/borderless/backend/libs/config"
	"github.com/borderless/backend/libs/mobilefront"
	"github.com/borderless/backend/libs/observability"
	"github.com/borderless/backend/libs/pgaccess"
	"github.com/borderless/backend/services/scheduler/internal/clients"
	"github.com/borderless/backend/services/scheduler/internal/plan"
	"github.com/borderless/backend/services/scheduler/internal/postgres"
	"github.com/borderless/backend/services/scheduler/internal/server"
)

func main() {
	if err := run(); err != nil {
		observability.NewLogger("scheduler").Error("exiting", "error", err)
		os.Exit(1)
	}
}

func run() error {
	logger := observability.NewLogger("scheduler")
	otelShutdown, err := observability.Setup(context.Background(), "scheduler")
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
	quotesConn, err := dial("QUOTES_FX_ADDR", "quotes-fx:8080")
	if err != nil {
		return err
	}
	defer func() { _ = quotesConn.Close() }()
	transfersConn, err := dial("TRANSFERS_ADDR", "transfers:8080")
	if err != nil {
		return err
	}
	defer func() { _ = transfersConn.Close() }()
	notifyConn, err := dial("NOTIFICATIONS_ADDR", "notifications:8080")
	if err != nil {
		return err
	}
	defer func() { _ = notifyConn.Close() }()

	store := &postgres.Store{Pool: pool}
	quotes := quotesv1.NewQuotesServiceClient(quotesConn)
	notifier := clients.Notifier{Client: notificationsv1.NewNotificationsServiceClient(notifyConn)}
	runner := &plan.Runner{
		Store: store, Exec: clients.Executor{Quotes: quotes, Transfers: transfersv1.NewTransfersServiceClient(transfersConn)},
		Notify: notifier, Now: time.Now, Logger: logger,
	}
	alerts := &plan.Alerts{Store: store, Rates: clients.Rates{Quotes: quotes}, Notify: notifier, Logger: logger}

	go loop(ctx, logger, "recurring transfers", 30*time.Second, func(ctx context.Context) (int, error) { return runner.RunDue(ctx) })
	go loop(ctx, logger, "rate alerts", time.Minute, alerts.Evaluate)

	grpcServer := grpc.NewServer(observability.GRPCServerOptions()...)
	impl := &server.Server{Store: store}
	schedulerv1.RegisterSchedulerServiceServer(grpcServer, impl)
	healthServer := health.NewServer()
	healthServer.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
	healthpb.RegisterHealthServer(grpcServer, healthServer)
	reflection.Register(grpcServer)

	// The mobile-facing front: Connect over HTTP, authenticated by the user's
	// bearer token (identity-auth checks it on every request). Off unless
	// IDENTITY_ADDR is set, so it can never run unauthenticated.
	var front *http.Server
	if identityAddr := os.Getenv("IDENTITY_ADDR"); identityAddr != "" {
		identityConn, err := dial("IDENTITY_ADDR", identityAddr)
		if err != nil {
			return err
		}
		defer func() { _ = identityConn.Close() }()
		front = mobilefront.Server(":"+config.GetEnvOrDefault("HTTP_PORT", "8081"), "scheduler", identityConn, &schedulerv1.SchedulerService_ServiceDesc, impl, logger)
	} else {
		logger.Info("mobile HTTP front disabled (IDENTITY_ADDR not set)")
	}

	var lc net.ListenConfig
	lis, err := lc.Listen(ctx, "tcp", ":"+config.GetEnvOrDefault("PORT", "8080"))
	if err != nil {
		return err
	}
	runErr := make(chan error, 2)
	go func() {
		logger.Info("starting grpc server", "addr", lis.Addr().String())
		runErr <- grpcServer.Serve(lis)
	}()
	if front != nil {
		go func() {
			logger.Info("starting mobile http front", "addr", front.Addr)
			runErr <- front.ListenAndServe()
		}()
	}
	select {
	case err := <-runErr:
		return err
	case <-ctx.Done():
	}
	logger.Info("shutting down")
	if front != nil {
		shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = front.Shutdown(shutCtx)
	}
	grpcServer.GracefulStop()
	return nil
}

// loop runs work every interval until ctx ends. Replicas can all run it: the
// claims in the store keep them from doing the same occurrence twice.
func loop(ctx context.Context, logger *slog.Logger, name string, every time.Duration, work func(context.Context) (int, error)) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		if n, err := work(ctx); err != nil {
			logger.Error("scheduler loop failed", "loop", name, "error", err)
		} else if n > 0 {
			logger.Info("scheduler loop finished work", "loop", name, "count", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
