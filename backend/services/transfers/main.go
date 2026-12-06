// Command transfers is the mobile-facing surface of the Temporal
// transfer saga. See internal/saga for the workflow itself and
// internal/server for the gRPC adapter over it.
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

	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"

	"github.com/borderless/backend/libs/bearerauth"
	"github.com/borderless/backend/libs/config"
	"github.com/borderless/backend/libs/connectbridge"
	"github.com/borderless/backend/libs/observability"

	compliancev1 "github.com/borderless/backend/gen/go/compliance/v1"
	identityv1 "github.com/borderless/backend/gen/go/identity/v1"
	ledgerv1 "github.com/borderless/backend/gen/go/ledger/v1"
	notificationsv1 "github.com/borderless/backend/gen/go/notifications/v1"
	partneradaptersv1 "github.com/borderless/backend/gen/go/partneradapters/v1"
	quotesv1 "github.com/borderless/backend/gen/go/quotes/v1"
	recipientsv1 "github.com/borderless/backend/gen/go/recipients/v1"
	transfersv1 "github.com/borderless/backend/gen/go/transfers/v1"
	walletv1 "github.com/borderless/backend/gen/go/wallet/v1"
	"github.com/borderless/backend/services/transfers/internal/clients"
	"github.com/borderless/backend/services/transfers/internal/saga"
	"github.com/borderless/backend/services/transfers/internal/server"
	"github.com/borderless/backend/services/transfers/internal/stuck"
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

	otelShutdown, err := observability.Setup(context.Background(), "transfers")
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

	temporalOpts, err := temporalOptions(temporalEnv{
		HostPort:  os.Getenv("TEMPORAL_HOST_PORT"),
		Namespace: os.Getenv("TEMPORAL_NAMESPACE"),
		APIKey:    os.Getenv("TEMPORAL_API_KEY"),
		CertFile:  os.Getenv("TEMPORAL_TLS_CERT_FILE"),
		KeyFile:   os.Getenv("TEMPORAL_TLS_KEY_FILE"),
	})
	if err != nil {
		return err
	}
	temporalClient, err := client.Dial(temporalOpts)
	if err != nil {
		return err
	}
	defer temporalClient.Close()

	// Plaintext gRPC to sibling services inside the cluster; transport
	// security between services is the service mesh's job (mTLS via
	// Linkerd in staging/prod), not this process's.
	dial := func(envKey, fallback string) (*grpc.ClientConn, error) {
		return grpc.NewClient(config.GetEnvOrDefault(envKey, fallback), append(observability.GRPCDialOptions(), grpc.WithTransportCredentials(insecure.NewCredentials()))...)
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
	walletConn, err := dial("WALLET_ADDR", "wallet:8080")
	if err != nil {
		return err
	}
	defer func() { _ = walletConn.Close() }()
	ledgerConn, err := dial("LEDGER_ADDR", "ledger:8080")
	if err != nil {
		return err
	}
	defer func() { _ = ledgerConn.Close() }()

	// Notifications are optional: with no address the saga simply sends none.
	var notifier saga.NotifierClient
	if addr := os.Getenv("NOTIFICATIONS_ADDR"); addr != "" {
		notifyConn, err := dial("NOTIFICATIONS_ADDR", addr)
		if err != nil {
			return err
		}
		defer func() { _ = notifyConn.Close() }()
		notifier = clients.Notifier{Client: notificationsv1.NewNotificationsServiceClient(notifyConn)}
	}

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
		Wallet:     clients.Wallet{Client: walletv1.NewWalletServiceClient(walletConn)},
		Partners:   clients.Partners{Client: partneradaptersv1.NewPartnerAdaptersServiceClient(partnersConn)},
		Ledger:     clients.Ledger{Client: ledgerv1.NewLedgerServiceClient(ledgerConn)},
		Notifier:   notifier,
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

	grpcServer := grpc.NewServer(observability.GRPCServerOptions()...)
	transfersSrv := server.New(temporalClient)

	// Watch for transfers that have sat in one step too long. Outside the
	// workflow, so it can change without touching a running transfer.
	watchdog := &stuck.Watchdog{
		Source: stuck.TemporalSource{Client: temporalClient}, Now: time.Now, Logger: logger,
		Escalate: stuck.CountEscalation,
	}
	transfersSrv.Stuck = watchdog
	go watchdog.Run(ctx, time.Minute)
	stuck.RegisterGauge(watchdog)
	transfersSrv.AllowDemoUser = os.Getenv("ALLOW_DEMO_USER") != ""
	// Transfers only pay saved recipients. Without RECIPIENTS_ADDR every
	// transfer is refused, unless ALLOW_RAW_RECIPIENTS (local dev only)
	// lets the client name "<partner>:<account>" directly.
	if addr := os.Getenv("RECIPIENTS_ADDR"); addr != "" {
		recipientsConn, err := dial("RECIPIENTS_ADDR", addr)
		if err != nil {
			return err
		}
		defer func() { _ = recipientsConn.Close() }()
		transfersSrv.Recipients = clients.Recipients{Client: recipientsv1.NewRecipientsServiceClient(recipientsConn)}
	} else {
		transfersSrv.AllowRawRecipients = os.Getenv("ALLOW_RAW_RECIPIENTS") == "true"
		logger.Warn("RECIPIENTS_ADDR not set: transfers are refused unless ALLOW_RAW_RECIPIENTS=true", "allow_raw", transfersSrv.AllowRawRecipients)
	}
	transfersv1.RegisterTransfersServiceServer(grpcServer, transfersSrv)

	// The mobile-facing front: Connect over HTTP, authenticated by the
	// user's bearer token, which identity-auth verifies on every request.
	// Off unless IDENTITY_ADDR is set, so it can never run unauthenticated.
	// Only unary calls are served here; the app polls GetTransfer.
	var httpServer *http.Server
	if identityAddr := os.Getenv("IDENTITY_ADDR"); identityAddr != "" {
		identityConn, err := dial("IDENTITY_ADDR", identityAddr)
		if err != nil {
			return err
		}
		defer func() { _ = identityConn.Close() }()
		mux := http.NewServeMux()
		mux.Handle("/"+transfersv1.TransfersService_ServiceDesc.ServiceName+"/", connectbridge.Handler(
			&transfersv1.TransfersService_ServiceDesc, transfersSrv,
			bearerauth.Interceptor(bearerauth.Identity{Client: identityv1.NewTokenIntrospectionServiceClient(identityConn)}), logger))
		mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
		httpServer = &http.Server{
			Addr:              ":" + config.GetEnvOrDefault("HTTP_PORT", "8081"),
			Handler:           observability.HTTPHandler(mux, "transfers-http"),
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

	reflection.Register(grpcServer) // grpcurl/local debugging; harmless in staging, disable before a real prod launch if that ever matters.

	port := config.GetEnvOrDefault("PORT", "8080")
	var lc net.ListenConfig
	lis, err := lc.Listen(ctx, "tcp", ":"+port)
	if err != nil {
		return err
	}

	logger.Info("started temporal worker", "task_queue", server.TaskQueue)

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
	if httpServer != nil {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdownCtx)
	}
	grpcServer.GracefulStop()
	return nil
}
