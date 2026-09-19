// Command transfers is the mobile-facing surface of the Temporal
// transfer saga. See internal/saga for the workflow itself and
// internal/server for the gRPC adapter over it.
package main

import (
	"context"
	"net"
	"os"
	"os/signal"
	"syscall"

	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"
	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"

	"github.com/borderless/backend/libs/config"
	"github.com/borderless/backend/libs/observability"

	transfersv1 "github.com/borderless/backend/gen/go/transfers/v1"
	"github.com/borderless/backend/services/transfers/internal/saga"
	"github.com/borderless/backend/services/transfers/internal/server"
)

func main() {
	logger := observability.NewLogger("transfers")

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	temporalHost := config.GetEnvOrDefault("TEMPORAL_HOST_PORT", "localhost:7233")
	temporalClient, err := client.Dial(client.Options{HostPort: temporalHost})
	if err != nil {
		logger.Error("failed to connect to temporal", "error", err)
		os.Exit(1)
	}
	defer temporalClient.Close()

	// The worker executes the saga's workflow and activities; the gRPC
	// server (below) only starts/queries/streams workflow executions.
	// Both run in this one process for now — splitting worker and API
	// into separate deployables is a later scaling concern, not a
	// Phase 1 one.
	w := worker.New(temporalClient, server.TaskQueue, worker.Options{})
	w.RegisterWorkflow(saga.TransferWorkflow)
	w.RegisterActivity(&saga.Activities{})

	go func() {
		logger.Info("starting temporal worker", "task_queue", server.TaskQueue)
		if err := w.Run(worker.InterruptCh()); err != nil {
			logger.Error("worker stopped with error", "error", err)
			os.Exit(1)
		}
	}()

	grpcServer := grpc.NewServer()
	transfersv1.RegisterTransfersServiceServer(grpcServer, server.New(temporalClient))

	healthServer := health.NewServer()
	healthServer.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
	healthpb.RegisterHealthServer(grpcServer, healthServer)

	reflection.Register(grpcServer) // grpcurl/local debugging; harmless in staging, disable before a real prod launch if that ever matters.

	port := config.GetEnvOrDefault("PORT", "8080")
	lis, err := net.Listen("tcp", ":"+port)
	if err != nil {
		logger.Error("failed to listen", "error", err)
		os.Exit(1)
	}

	go func() {
		logger.Info("starting grpc server", "port", port)
		if err := grpcServer.Serve(lis); err != nil {
			logger.Error("grpc server error", "error", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()

	logger.Info("shutting down")
	grpcServer.GracefulStop()
}
