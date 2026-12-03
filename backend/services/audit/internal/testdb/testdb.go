// Package testdb gives the audit service's integration tests a fresh,
// migrated database each: the chain is global to a database, so tests that
// count or break it cannot share one.
package testdb

import (
	"context"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/libs/pgaccess/pgaccesstest"
	"github.com/borderless/backend/services/audit/internal/postgres"
)

// EnvDSN names the Postgres the tests use: a login that may create
// databases. Tests skip when it is unset.
const EnvDSN = "AUDIT_TEST_DATABASE_URL"

// New creates a throwaway migrated database and returns a pool as its
// owner (for tests that tamper with it) and a pool as the service's
// runtime role (the owner pool again unless BORDERLESS_TEST_AS_RUNTIME_ROLE
// is set). The database is dropped when the test ends.
func New(t *testing.T) (owner, runtime *pgxpool.Pool) {
	t.Helper()
	dsn := os.Getenv(EnvDSN)
	if dsn == "" {
		t.Skip(EnvDSN + " not set — skipping Postgres integration test")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	name := "audit_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	dbDSN := u.String()
	owner, err = postgres.NewPool(ctx, dbDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		owner.Close()
		_, _ = admin.Exec(context.Background(), "DROP DATABASE "+name+" WITH (FORCE)")
	})
	if err := postgres.Migrate(owner); err != nil {
		t.Fatal(err)
	}
	return owner, pgaccesstest.AsRuntimeRole(t, owner, dbDSN, postgres.MutableTables)
}
