// Command back-office is the staff API: the only way staff act on
// customers. It authenticates staff (Google IAP's signed header in
// production), authorises every RPC by role, applies maker-checker to
// money-moving and risky actions, audits everything, and acts only by
// calling the services that own the data. See this service's README.
package main

import (
	"context"
	"errors"
	"fmt"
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

	auditv1 "github.com/borderless/backend/gen/go/audit/v1"
	backofficev1 "github.com/borderless/backend/gen/go/backoffice/v1"
	compliancev1 "github.com/borderless/backend/gen/go/compliance/v1"
	identityadminv1 "github.com/borderless/backend/gen/go/identityadmin/v1"
	recipientsv1 "github.com/borderless/backend/gen/go/recipients/v1"
	reconciliationv1 "github.com/borderless/backend/gen/go/reconciliation/v1"
	transfersv1 "github.com/borderless/backend/gen/go/transfers/v1"
	walletv1 "github.com/borderless/backend/gen/go/wallet/v1"
	"github.com/borderless/backend/libs/config"
	"github.com/borderless/backend/libs/connectbridge"
	"github.com/borderless/backend/libs/observability"
	"github.com/borderless/backend/libs/pgaccess"
	"github.com/borderless/backend/services/back-office/internal/clients"
	"github.com/borderless/backend/services/back-office/internal/postgres"
	"github.com/borderless/backend/services/back-office/internal/rbac"
	"github.com/borderless/backend/services/back-office/internal/server"
	"github.com/borderless/backend/services/back-office/internal/staffauth"
)

func main() {
	if err := run(); err != nil {
		observability.NewLogger("back-office").Error("exiting", "error", err)
		os.Exit(1)
	}
}

func run() error {
	logger := observability.NewLogger("back-office")

	otelShutdown, err := observability.Setup(context.Background(), "back-office")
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

	// Who is calling, and what they may do. Both fail closed: a missing or
	// contradictory setting stops the service rather than letting anyone in.
	authn, err := staffAuthenticator(ctx, os.Getenv, logger)
	if err != nil {
		return err
	}
	dir, err := staffDirectory(os.Getenv, os.ReadFile)
	if err != nil {
		return err
	}
	if dir.Len() == 0 {
		logger.Warn("staff directory is empty: every staff action will be denied")
	}
	ttl, err := time.ParseDuration(config.GetEnvOrDefault("APPROVAL_TTL", "24h"))
	if err != nil || ttl <= 0 {
		return errors.New("APPROVAL_TTL must be a positive duration such as 24h")
	}

	conns := map[string]*grpc.ClientConn{}
	for name, def := range map[string]string{
		"AUDIT_ADDR": "audit:8080", "IDENTITY_ADDR": "identity-auth:8080", "TRANSFERS_ADDR": "transfers:8080",
		"WALLET_ADDR": "wallet:8080", "RECIPIENTS_ADDR": "recipients:8080", "COMPLIANCE_ADDR": "compliance:8080",
		"RECONCILIATION_ADDR": "reconciliation:8080",
	} {
		conn, err := grpc.NewClient(config.GetEnvOrDefault(name, def), append(observability.GRPCDialOptions(), grpc.WithTransportCredentials(insecure.NewCredentials()))...)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		defer func() { _ = conn.Close() }()
		conns[name] = conn
	}

	audit := clients.Audit{Client: auditv1.NewAuditServiceClient(conns["AUDIT_ADDR"])}
	srv := &server.Server{
		Store:          &postgres.Store{Pool: pool},
		Audit:          audit,
		Identity:       identityadminv1.NewAccountAdminServiceClient(conns["IDENTITY_ADDR"]),
		Transfers:      transfersv1.NewTransfersServiceClient(conns["TRANSFERS_ADDR"]),
		Wallet:         walletv1.NewWalletServiceClient(conns["WALLET_ADDR"]),
		Recipients:     recipientsv1.NewRecipientsServiceClient(conns["RECIPIENTS_ADDR"]),
		Compliance:     compliancev1.NewComplianceServiceClient(conns["COMPLIANCE_ADDR"]),
		Reconciliation: reconciliationv1.NewReconciliationServiceClient(conns["RECONCILIATION_ADDR"]),
		ApprovalTTL:    ttl,
		Logger:         logger,
	}
	interceptor := server.Interceptor(authn, dir, rbac.BackOffice, audit, logger)

	// gRPC on PORT (grpcurl, in-cluster tools) and Connect over HTTP on
	// HTTP_PORT (the staff console behind IAP, #65). The same interceptor
	// guards both: no IAP assertion, no access, whichever port is used.
	grpcServer := grpc.NewServer(append(observability.GRPCServerOptions(), grpc.UnaryInterceptor(interceptor))...)
	backofficev1.RegisterBackOfficeServiceServer(grpcServer, srv)
	healthServer := health.NewServer()
	healthServer.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
	healthpb.RegisterHealthServer(grpcServer, healthServer)
	reflection.Register(grpcServer)

	var lc net.ListenConfig
	lis, err := lc.Listen(ctx, "tcp", ":"+config.GetEnvOrDefault("PORT", "8080"))
	if err != nil {
		return err
	}
	mux := http.NewServeMux()
	mux.Handle("/"+backofficev1.BackOfficeService_ServiceDesc.ServiceName+"/",
		connectbridge.Handler(&backofficev1.BackOfficeService_ServiceDesc, srv, interceptor, logger))
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	httpServer := &http.Server{
		Addr:              ":" + config.GetEnvOrDefault("HTTP_PORT", "8081"),
		Handler:           observability.HTTPHandler(mux, "back-office-http"),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      45 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	runErr := make(chan error, 2)
	go func() {
		logger.Info("starting grpc server", "addr", lis.Addr().String())
		runErr <- grpcServer.Serve(lis)
	}()
	go func() {
		logger.Info("starting connect http server", "addr", httpServer.Addr)
		if err := httpServer.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			runErr <- err
		}
	}()
	select {
	case err := <-runErr:
		return err
	case <-ctx.Done():
	}
	logger.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = httpServer.Shutdown(shutdownCtx)
	grpcServer.GracefulStop()
	return nil
}

// staffAuthenticator picks how staff are authenticated: Google IAP
// (IAP_AUDIENCE) or, for local development only, a fixed identity
// (STAFF_DEV_IDENTITY). Exactly one must be configured.
func staffAuthenticator(ctx context.Context, getenv func(string) string, logger *slog.Logger) (staffauth.Authenticator, error) {
	audience, dev := getenv("IAP_AUDIENCE"), getenv("STAFF_DEV_IDENTITY")
	switch {
	case audience != "" && dev != "":
		return nil, errors.New("IAP_AUDIENCE and STAFF_DEV_IDENTITY are both set: refusing to start with a development login next to IAP")
	case audience != "":
		keys := staffauth.NewJWKSKeys(getenv("IAP_JWKS_URL"))
		if err := keys.Prime(ctx); err != nil {
			// Not fatal: keys are fetched again on the first request, and
			// until then every request is refused (closed, not open).
			logger.Error("could not fetch IAP signing keys yet", "error", err)
		}
		logger.Info("staff authentication: Google IAP", "audience", audience, "hosted_domain", getenv("IAP_HOSTED_DOMAIN"))
		return &staffauth.IAP{Keys: keys, Audience: audience, HostedDomain: getenv("IAP_HOSTED_DOMAIN")}, nil
	case dev != "":
		if _, err := (staffauth.Dev{Default: dev}).Authenticate(ctx, nil); err != nil {
			return nil, errors.New("STAFF_DEV_IDENTITY must be a plain e-mail address")
		}
		logger.Warn("DEVELOPMENT MODE: staff are not authenticated (STAFF_DEV_IDENTITY); never use this with real customers", "identity", dev)
		return staffauth.Dev{Default: dev}, nil
	}
	return nil, errors.New("set IAP_AUDIENCE (production: the IAP backend service audience) or STAFF_DEV_IDENTITY (local development only)")
}

// staffDirectory loads who holds which roles: from the file
// STAFF_ROLES_FILE (a mounted ConfigMap in clusters) or, for local
// development, inline JSON in STAFF_ROLES. Exactly one must be set.
func staffDirectory(getenv func(string) string, readFile func(string) ([]byte, error)) (rbac.Directory, error) {
	file, inline := getenv("STAFF_ROLES_FILE"), getenv("STAFF_ROLES")
	switch {
	case file != "" && inline != "":
		return rbac.Directory{}, errors.New("set STAFF_ROLES_FILE or STAFF_ROLES, not both")
	case file != "":
		data, err := readFile(file)
		if err != nil {
			return rbac.Directory{}, fmt.Errorf("read STAFF_ROLES_FILE: %w", err)
		}
		return rbac.ParseDirectory(data)
	case inline != "":
		return rbac.ParseDirectory([]byte(inline))
	}
	return rbac.Directory{}, errors.New("set STAFF_ROLES_FILE (the staff directory) or STAFF_ROLES (inline, development)")
}
