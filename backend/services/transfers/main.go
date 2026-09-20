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
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"

	"github.com/borderless/backend/libs/config"
	"github.com/borderless/backend/libs/observability"

	compliancev1 "github.com/borderless/backend/gen/go/compliance/v1"
	ledgerv1 "github.com/borderless/backend/gen/go/ledger/v1"
	partneradaptersv1 "github.com/borderless/backend/gen/go/partneradapters/v1"
	quotesv1 "github.com/borderless/backend/gen/go/quotes/v1"
	transfersv1 "github.com/borderless/backend/gen/go/transfers/v1"
	"github.com/borderless/backend/services/transfers/internal/clients"
	"github.com/borderless/backend/services/transfers/internal/saga"
	"github.com/borderless/backend/services/transfers/internal/server"
)

func main() {
	if err := run(); err != nil {
		observability.NewLogger("transfers").Error("exiting", "error", err)
		os.Exit(1)
	}
}

// run contains everything that needs its deferred cleanup to actually
// execute before the process exits — os.Exit skips deferred calls, so
// main() only ever calls it after run() has already returned and every
// defer in this function has already fired.
func run() error {
	logger := observability.NewLogger("transfers")

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	temporalHost := config.GetEnvOrDefault("TEMPORAL_HOST_PORT", "localhost:7233")
	temporalClient, err := client.Dial(client.Options{HostPort: temporalHost})
	if err != nil {
		return err
	}
	defer temporalClient.Close()

	// Plaintext gRPC to sibling services inside the cluster; transport
	// security between services is the service mesh's job (mTLS via
	// Linkerd in staging/prod), not this process's.
	dial := func(envKey, fallback string) (*grpc.ClientConn, error) {
		return grpc.NewClient(config.GetEnvOrDefault(envKey, fallback), grpc.WithTransportCredentials(insecure.NewCredentials()))
	}
	quotesConn, err := dial("QUOTES_FX_ADDR", "quotes-fx:8080")
	if err != nil {
		return err
	}
	defer func() { _ = quotesConn.Close() }()
	complianceConn, err := dial("COMPLIANCE_ADDR", "compliance:8080")
	if err != nil {
		return err
	}
	defer func() { _ = complianceConn.Close() }()
	partnersConn, err := dial("PARTNER_ADAPTERS_ADDR", "partner-adapters:8080")
	if err != nil {
		return err
	}
	defer func() { _ = partnersConn.Close() }()
	ledgerConn, err := dial("LEDGER_ADDR", "ledger:8080")
	if err != nil {
		return err
	}
	defer func() { _ = ledgerConn.Close() }()

	// The worker executes the saga's workflow and activities; the gRPC
	// server (below) only starts/queries/streams workflow executions.
	// Both run in this one process for now — splitting worker and API
	// into separate deployables is a later scaling concern, not a
	// Phase 1 one.
	w := worker.New(temporalClient, server.TaskQueue, worker.Options{})
	w.RegisterWorkflow(saga.TransferWorkflow)
	w.RegisterActivity(&saga.Activities{
		Quotes:     clients.Quotes{Client: quotesv1.NewQuotesServiceClient(quotesConn)},
		Compliance: clients.Compliance{Client: compliancev1.NewComplianceServiceClient(complianceConn)},
		Partners:   clients.Partners{Client: partneradaptersv1.NewPartnerAdaptersServiceClient(partnersConn)},
		Ledger:     clients.Ledger{Client: ledgerv1.NewLedgerServiceClient(ledgerConn)},
	})

	// Start (non-blocking) + defer Stop, not Run(interruptCh) — Run's
	// own signal handling would race with the ctx-based shutdown below
	// over which one wins first. See the Worker interface's doc: "Users
	// are encouraged to use Start() instead ... if they plan to
	// manually Stop()."
	if err := w.Start(); err != nil {
		return err
	}
	defer w.Stop()

	grpcServer := grpc.NewServer()
	transfersv1.RegisterTransfersServiceServer(grpcServer, server.New(temporalClient))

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

	logger.Info("started temporal worker", "task_queue", server.TaskQueue)

	runErr := make(chan error, 1)
	go func() {
		logger.Info("starting grpc server", "port", port)
		if err := grpcServer.Serve(lis); err != nil {
			runErr <- err
			return
		}
		runErr <- nil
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
