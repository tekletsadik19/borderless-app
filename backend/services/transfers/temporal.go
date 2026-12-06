package main

import (
	"crypto/tls"
	"errors"
	"fmt"

	"go.temporal.io/sdk/client"
	temporalotel "go.temporal.io/sdk/contrib/opentelemetry"
	"go.temporal.io/sdk/interceptor"
)

// temporalEnv is how transfers reaches Temporal. Locally a dev server on
// TEMPORAL_HOST_PORT is enough; Temporal Cloud (namespace in
// gcp-europe-west3) also needs the namespace and one way to authenticate:
//
//	TEMPORAL_HOST_PORT   e.g. <namespace>.<account>.tmprl.cloud:7233
//	TEMPORAL_NAMESPACE   e.g. borderless-prod.<account> (default "default")
//	TEMPORAL_API_KEY     a Temporal Cloud API key (from Secret Manager), or
//	TEMPORAL_TLS_CERT_FILE + TEMPORAL_TLS_KEY_FILE   an mTLS client certificate
//
// Setting both an API key and a certificate is refused, so it is always
// clear which credential is in use.
type temporalEnv struct {
	HostPort, Namespace, APIKey, CertFile, KeyFile string
}

func temporalOptions(e temporalEnv) (client.Options, error) {
	opts := client.Options{HostPort: e.HostPort, Namespace: e.Namespace}
	// Workflows and activities join the trace of the request that started
	// them, and calls they make continue it (OpenTelemetry).
	tracing, err := temporalotel.NewTracingInterceptor(temporalotel.TracerOptions{})
	if err != nil {
		return client.Options{}, fmt.Errorf("temporal: tracing interceptor: %w", err)
	}
	opts.Interceptors = []interceptor.ClientInterceptor{tracing}
	if opts.HostPort == "" {
		opts.HostPort = "localhost:7233"
	}
	if opts.Namespace == "" {
		opts.Namespace = "default"
	}
	hasCert := e.CertFile != "" || e.KeyFile != ""
	switch {
	case e.APIKey != "" && hasCert:
		return client.Options{}, errors.New("temporal: set TEMPORAL_API_KEY or a TLS client certificate, not both")
	case e.APIKey != "":
		opts.Credentials = client.NewAPIKeyStaticCredentials(e.APIKey)
		opts.ConnectionOptions.TLS = &tls.Config{MinVersion: tls.VersionTLS12}
	case hasCert:
		if e.CertFile == "" || e.KeyFile == "" {
			return client.Options{}, errors.New("temporal: TEMPORAL_TLS_CERT_FILE and TEMPORAL_TLS_KEY_FILE go together")
		}
		cert, err := tls.LoadX509KeyPair(e.CertFile, e.KeyFile)
		if err != nil {
			return client.Options{}, fmt.Errorf("temporal: load client certificate: %w", err)
		}
		opts.Credentials = client.NewMTLSCredentials(cert)
		opts.ConnectionOptions.TLS = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	return opts, nil
}
