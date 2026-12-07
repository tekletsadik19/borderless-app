// Command chat is Chat Pay: threads, messages, money requests and media. See this service's README.
package main

import (
	"context"
	"errors"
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

	chatv1 "github.com/borderless/backend/gen/go/chat/v1"
	quotesv1 "github.com/borderless/backend/gen/go/quotes/v1"
	realtimev1 "github.com/borderless/backend/gen/go/realtime/v1"
	transfersv1 "github.com/borderless/backend/gen/go/transfers/v1"
	"github.com/borderless/backend/libs/config"
	"github.com/borderless/backend/libs/connectbridge"
	"github.com/borderless/backend/libs/mobilefront"
	"github.com/borderless/backend/libs/observability"
	"github.com/borderless/backend/libs/pgaccess"
	"github.com/borderless/backend/services/chat/internal/chat"
	"github.com/borderless/backend/services/chat/internal/clients"
	"github.com/borderless/backend/services/chat/internal/postgres"
	"github.com/borderless/backend/services/chat/internal/server"
)

func main() {
	if err := run(); err != nil {
		observability.NewLogger("chat").Error("exiting", "error", err)
		os.Exit(1)
	}
}

func run() error {
	logger := observability.NewLogger("chat")
	otelShutdown, err := observability.Setup(context.Background(), "chat")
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
	var conns []*grpc.ClientConn
	defer func() {
		for _, c := range conns {
			_ = c.Close()
		}
	}()
	connect := func(envKey, fallback string) (*grpc.ClientConn, error) {
		c, err := dial(envKey, fallback)
		if err == nil {
			conns = append(conns, c)
		}
		return c, err
	}
	quotesConn, err := connect("QUOTES_FX_ADDR", "quotes-fx:8080")
	if err != nil {
		return err
	}
	transfersConn, err := connect("TRANSFERS_ADDR", "transfers:8080")
	if err != nil {
		return err
	}

	// Uploads are scanned by a stand-in until a real scanner is wired. Production
	// refuses to run on it, so no unscanned file is ever stored there.
	if os.Getenv("CHAT_SCANNER_SIMULATION_ALLOWED") == "false" {
		return errors.New("no malware scanner is configured and simulation is not allowed here")
	}
	// Live delivery is optional: without a gateway, clients just poll ListMessages.
	var publisher chat.Publisher
	if addr := os.Getenv("REALTIME_ADDR"); addr != "" {
		realtimeConn, err := connect("REALTIME_ADDR", addr)
		if err != nil {
			return err
		}
		publisher = clients.Realtime{Client: realtimev1.NewRealtimeServiceClient(realtimeConn)}
	}
	svc := &chat.Service{
		Store:     &postgres.Store{Pool: pool},
		Transfers: clients.Transfers{Quotes: quotesv1.NewQuotesServiceClient(quotesConn), Transfers: transfersv1.NewTransfersServiceClient(transfersConn)},
		Scanner:   chat.SimulatedScanner{}, Publisher: publisher, Logger: logger,
	}

	grpcServer := grpc.NewServer(observability.GRPCServerOptions()...)
	impl := &server.Server{Svc: svc}
	chatv1.RegisterChatServiceServer(grpcServer, impl)
	healthServer := health.NewServer()
	healthServer.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
	healthpb.RegisterHealthServer(grpcServer, healthServer)
	reflection.Register(grpcServer)

	// The mobile-facing front: Connect over HTTP, authenticated by the user's
	// bearer token (identity-auth checks it on every request). Off unless
	// IDENTITY_ADDR is set, so it can never run unauthenticated.
	var front *http.Server
	if identityAddr := os.Getenv("IDENTITY_ADDR"); identityAddr != "" {
		identityConn, err := connect("IDENTITY_ADDR", identityAddr)
		if err != nil {
			return err
		}

		front = mobilefront.Server(":"+config.GetEnvOrDefault("HTTP_PORT", "8081"), "chat", identityConn, &chatv1.ChatService_ServiceDesc, impl, logger, connectbridge.MaxBodyBytes(6<<20))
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
