package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/borderless/backend/services/back-office/internal/staffauth"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestStaffAuthenticator(t *testing.T) {
	ctx, log := context.Background(), slog.New(slog.DiscardHandler)
	// Never call Google from tests: a local server that fails stands in.
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) }))
	defer down.Close()

	if _, err := staffAuthenticator(ctx, env(nil), log); err == nil {
		t.Fatal("nothing configured must refuse to start")
	}
	if _, err := staffAuthenticator(ctx, env(map[string]string{"IAP_AUDIENCE": "/projects/1/global/backendServices/2", "STAFF_DEV_IDENTITY": "dev@b.example"}), log); err == nil {
		t.Fatal("IAP plus a dev identity must refuse to start")
	}
	if _, err := staffAuthenticator(ctx, env(map[string]string{"STAFF_DEV_IDENTITY": "not an email"}), log); err == nil {
		t.Fatal("bad dev identity must refuse to start")
	}
	a, err := staffAuthenticator(ctx, env(map[string]string{"IAP_AUDIENCE": "/projects/1/global/backendServices/2", "IAP_JWKS_URL": down.URL}), log)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := a.(*staffauth.IAP); !ok {
		t.Fatalf("%T", a)
	}
	// Keys unavailable: requests are refused, not let through.
	if _, err := a.Authenticate(ctx, nil); !errors.Is(err, staffauth.ErrUnauthenticated) {
		t.Fatal(err)
	}
	d, err := staffAuthenticator(ctx, env(map[string]string{"STAFF_DEV_IDENTITY": "dev@b.example"}), log)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := d.(staffauth.Dev); !ok {
		t.Fatalf("%T", d)
	}
}

func TestStaffDirectory(t *testing.T) {
	read := func(string) ([]byte, error) { return []byte(`{"staff": {"a@b.example": ["finance"]}}`), nil }
	if _, err := staffDirectory(env(nil), read); err == nil {
		t.Fatal("no directory must refuse to start")
	}
	if _, err := staffDirectory(env(map[string]string{"STAFF_ROLES_FILE": "/x", "STAFF_ROLES": "{}"}), read); err == nil {
		t.Fatal("both must refuse to start")
	}
	d, err := staffDirectory(env(map[string]string{"STAFF_ROLES_FILE": "/etc/back-office/staff-roles.json"}), read)
	if err != nil || len(d.Roles("a@b.example")) != 1 {
		t.Fatalf("%v %v", d, err)
	}
	if _, err := staffDirectory(env(map[string]string{"STAFF_ROLES": `{"staff": {"a@b.example": ["root"]}}`}), read); err == nil {
		t.Fatal("invalid inline directory must refuse to start")
	}
	if _, err := staffDirectory(env(map[string]string{"STAFF_ROLES_FILE": "/missing"}), func(string) ([]byte, error) { return nil, errors.New("no such file") }); err == nil {
		t.Fatal("unreadable file must refuse to start")
	}
}
