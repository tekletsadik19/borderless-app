// Package pgaccesstest lets a service's integration tests run as the
// restricted runtime role instead of the schema owner, so a query that
// needs a privilege the service was not granted fails in CI rather than in
// staging.
package pgaccesstest

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/libs/pgaccess"
)

// EnvRuntimeRole turns the behaviour on: set it to any non-empty value.
const EnvRuntimeRole = "BORDERLESS_TEST_AS_RUNTIME_ROLE"

const role = "borderless_runtime_test"

// AsRuntimeRole returns owner unchanged unless EnvRuntimeRole is set.
// Otherwise it grants a throwaway NOLOGIN role exactly what pgaccess.Grant
// gives a service's real runtime role, and returns a pool whose every
// connection runs as that role (SET ROLE, so owner must be a superuser or
// a member of it, as the test database's login is).
//
// Call it after the schema is migrated.
func AsRuntimeRole(t *testing.T, owner *pgxpool.Pool, dsn string, mutable []string) *pgxpool.Pool {
	t.Helper()
	if os.Getenv(EnvRuntimeRole) == "" {
		return owner
	}
	ctx := context.Background()

	// Packages test in parallel against one cluster, and a role is
	// cluster-wide: serialise its creation.
	conn, err := owner.Acquire(ctx)
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock(7466107)`); err != nil {
		t.Fatalf("lock: %v", err)
	}
	defer func() { _, _ = conn.Exec(ctx, `SELECT pg_advisory_unlock(7466107)`) }()
	if _, err := conn.Exec(ctx, `DO $$ BEGIN CREATE ROLE `+role+` NOLOGIN; EXCEPTION WHEN duplicate_object THEN NULL; END $$`); err != nil {
		t.Fatalf("create role: %v", err)
	}

	if err := pgaccess.Grant(ctx, owner, role, mutable); err != nil {
		t.Fatalf("Grant() error = %v", err)
	}

	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse dsn: %v", err)
	}
	cfg.ConnConfig.RuntimeParams["role"] = role
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("open runtime pool: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}
