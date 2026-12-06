// Command quotes-fx is the sole source of exchange rates and quotes.
// See internal/quotes for the domain logic and internal/server for
// the gRPC surface.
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

	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"

	"github.com/borderless/backend/libs/bearerauth"
	"github.com/borderless/backend/libs/config"
	"github.com/borderless/backend/libs/connectbridge"
	"github.com/borderless/backend/libs/observability"
	"github.com/borderless/backend/libs/pgaccess"

	identityv1 "github.com/borderless/backend/gen/go/identity/v1"
	quotesv1 "github.com/borderless/backend/gen/go/quotes/v1"
	"github.com/borderless/backend/services/quotes-fx/internal/postgres"
	"github.com/borderless/backend/services/quotes-fx/internal/quotes"
	"github.com/borderless/backend/services/quotes-fx/internal/server"
)

func main() {
	if err := run(); err != nil {
		observability.NewLogger("quotes-fx").Error("exiting", "error", err)
		os.Exit(1)
	}
}

// run contains everything that needs its deferred cleanup to actually
// execute before the process exits — os.Exit skips deferred calls, so
// main() only ever calls it after run() has already returned and every
// defer in this function has already fired.
func run() error {
	logger := observability.NewLogger("quotes-fx")

	otelShutdown, err := observability.Setup(context.Background(), "quotes-fx")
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

	dsn := config.MustGetEnv("DATABASE_URL")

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

	rateStore := postgres.NewRateStore(pool)
	quoteStore := postgres.NewQuoteStore(pool)
	svc := quotes.New(rateStore, quoteStore, uuid.NewString, time.Now)

	grpcServer := grpc.NewServer(observability.GRPCServerOptions()...)
	quotesSrv := server.New(svc)
	quotesv1.RegisterQuotesServiceServer(grpcServer, quotesSrv)

	// The mobile-facing front: Connect over HTTP, authenticated by the
	// user's bearer token, which identity-auth verifies on every request.
	// Off unless IDENTITY_ADDR is set, so it can never run unauthenticated.
	var httpServer *http.Server
	if identityAddr := os.Getenv("IDENTITY_ADDR"); identityAddr != "" {
		identityConn, err := grpc.NewClient(identityAddr, append(observability.GRPCDialOptions(), grpc.WithTransportCredentials(insecure.NewCredentials()))...)
		if err != nil {
			return err
		}
		defer func() { _ = identityConn.Close() }()
		mux := http.NewServeMux()
		mux.Handle("/"+quotesv1.QuotesService_ServiceDesc.ServiceName+"/", connectbridge.Handler(
			mobileDesc(), quotesSrv,
			bearerauth.Interceptor(bearerauth.Identity{Client: identityv1.NewTokenIntrospectionServiceClient(identityConn)}), logger))
		mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
		httpServer = &http.Server{
			Addr:              ":" + config.GetEnvOrDefault("HTTP_PORT", "8081"),
			Handler:           observability.HTTPHandler(mux, "quotes-fx-http"),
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

// mobileDesc is the quotes service as the app may see it: getting and locking
// a quote. GetLockedQuote is for the transfer saga, inside the cluster, so it
// is not served on the public front at all.
func mobileDesc() *grpc.ServiceDesc {
	desc := quotesv1.QuotesService_ServiceDesc
	desc.Methods = nil
	for _, m := range quotesv1.QuotesService_ServiceDesc.Methods {
		if m.MethodName == "GetQuote" || m.MethodName == "LockRate" {
			desc.Methods = append(desc.Methods, m)
		}
	}
	return &desc
}
