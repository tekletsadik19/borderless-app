// Command realtime-gateway delivers events to the apps over WebSocket. See this
// service's README.
package main

import (
	"context"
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

	identityv1 "github.com/borderless/backend/gen/go/identity/v1"
	realtimev1 "github.com/borderless/backend/gen/go/realtime/v1"
	"github.com/borderless/backend/libs/bearerauth"
	"github.com/borderless/backend/libs/config"
	"github.com/borderless/backend/libs/observability"
	"github.com/borderless/backend/services/realtime-gateway/internal/hub"
	"github.com/borderless/backend/services/realtime-gateway/internal/server"
)

func main() {
	if err := run(); err != nil {
		observability.NewLogger("realtime-gateway").Error("exiting", "error", err)
		os.Exit(1)
	}
}

func run() error {
	logger := observability.NewLogger("realtime-gateway")
	otelShutdown, err := observability.Setup(context.Background(), "realtime-gateway")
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

	identityConn, err := grpc.NewClient(config.GetEnvOrDefault("IDENTITY_ADDR", "identity-auth:8080"),
		append(observability.GRPCDialOptions(), grpc.WithTransportCredentials(insecure.NewCredentials()))...)
	if err != nil {
		return err
	}
	defer func() { _ = identityConn.Close() }()

	gw := &server.Gateway{
		Hub: hub.New(), Logger: logger,
		Auth: bearerauth.Identity{Client: identityv1.NewTokenIntrospectionServiceClient(identityConn)},
	}

	grpcServer := grpc.NewServer(observability.GRPCServerOptions()...)
	realtimev1.RegisterRealtimeServiceServer(grpcServer, gw)
	healthServer := health.NewServer()
	healthServer.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
	healthpb.RegisterHealthServer(grpcServer, healthServer)
	reflection.Register(grpcServer)

	mux := http.NewServeMux()
	mux.HandleFunc("/ws", gw.ServeWS)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	// No WriteTimeout: a WebSocket is long-lived; every write sets its own.
	httpServer := &http.Server{
		Addr: ":" + config.GetEnvOrDefault("HTTP_PORT", "8081"), Handler: observability.HTTPHandler(mux, "realtime-gateway-http"),
		ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 120 * time.Second,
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
	go func() {
		logger.Info("starting websocket server", "addr", httpServer.Addr)
		runErr <- httpServer.ListenAndServe()
	}()
	select {
	case err := <-runErr:
		return err
	case <-ctx.Done():
	}
	logger.Info("shutting down")
	shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = httpServer.Shutdown(shutCtx)
	grpcServer.GracefulStop()
	return nil
}
