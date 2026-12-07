// Package mobilefront is the public, bearer-authenticated HTTP front a
// mobile-facing service exposes next to its internal gRPC port: Connect over
// HTTP, every request checked with identity-auth, and /healthz for the load
// balancer. It is what the API gateway routes to (port 8081).
package mobilefront

import (
	"log/slog"
	"net/http"
	"time"

	"google.golang.org/grpc"

	identityv1 "github.com/borderless/backend/gen/go/identity/v1"
	"github.com/borderless/backend/libs/bearerauth"
	"github.com/borderless/backend/libs/connectbridge"
	"github.com/borderless/backend/libs/observability"
)

// Server builds the front for one gRPC service. identity is a connection to
// identity-auth. opts tune the bridge (for example connectbridge.MaxBodyBytes).
func Server(addr, name string, identity grpc.ClientConnInterface, desc *grpc.ServiceDesc, impl any, logger *slog.Logger, opts ...connectbridge.Option) *http.Server {
	return ServerWith(addr, name, bearerauth.Identity{Client: identityv1.NewTokenIntrospectionServiceClient(identity)}, desc, impl, logger, opts...)
}

// ServerWith is Server with the token check supplied, for tests.
func ServerWith(addr, name string, auth bearerauth.Introspector, desc *grpc.ServiceDesc, impl any, logger *slog.Logger, opts ...connectbridge.Option) *http.Server {
	mux := http.NewServeMux()
	mux.Handle("/"+desc.ServiceName+"/", connectbridge.Handler(desc, impl, bearerauth.Interceptor(auth), logger, opts...))
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	return &http.Server{
		Addr:              addr,
		Handler:           observability.HTTPHandler(mux, name+"-http"),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      35 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
}
