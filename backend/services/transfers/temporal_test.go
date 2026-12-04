package main

import (
	"testing"
)

func TestTemporalOptions(t *testing.T) {
	local, err := temporalOptions(temporalEnv{})
	if err != nil || local.HostPort != "localhost:7233" || local.Namespace != "default" || local.Credentials != nil || local.ConnectionOptions.TLS != nil {
		t.Fatalf("local dev = %+v, %v", local, err)
	}

	cloud, err := temporalOptions(temporalEnv{HostPort: "ns.acct.tmprl.cloud:7233", Namespace: "ns.acct", APIKey: "key"})
	if err != nil || cloud.Namespace != "ns.acct" || cloud.Credentials == nil || cloud.ConnectionOptions.TLS == nil {
		t.Fatalf("cloud with API key = %+v, %v", cloud, err)
	}

	if _, err := temporalOptions(temporalEnv{APIKey: "key", CertFile: "c.pem", KeyFile: "k.pem"}); err == nil {
		t.Fatal("API key and certificate together were accepted")
	}
	if _, err := temporalOptions(temporalEnv{CertFile: "c.pem"}); err == nil {
		t.Fatal("certificate without a key was accepted")
	}
	if _, err := temporalOptions(temporalEnv{CertFile: "missing.pem", KeyFile: "missing.key"}); err == nil {
		t.Fatal("unreadable certificate was accepted")
	}
}
