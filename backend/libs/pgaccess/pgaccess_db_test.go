package pgaccess

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Needs a Postgres whose login may create databases and roles
// (PGACCESS_TEST_DATABASE_URL, any database on it). Skipped when unset.
// It works in a database of its own that it creates and drops, so it can
// never disturb another suite's schema or migration state.
func TestEnsureRoleAndGrant_AgainstARealDatabase(t *testing.T) {
	dsn := os.Getenv("PGACCESS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("PGACCESS_TEST_DATABASE_URL not set — skipping Postgres integration test")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)

	const role = "pgaccess_it_role"
	dbName := "pgaccess_it_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+dbName); err != nil {
		t.Fatalf("create database: %v", err)
	}

	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.Database = dbName
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, "DROP OWNED BY "+role)
		pool.Close()
		_, _ = admin.Exec(ctx, "DROP DATABASE "+dbName+" WITH (FORCE)")
		_, _ = admin.Exec(ctx, "DROP ROLE IF EXISTS "+role)
	})

	for _, q := range []string{
		"CREATE TABLE pgaccess_it_plain (id int)",
		"CREATE TABLE pgaccess_it_mut (id int)",
		"CREATE TABLE pgaccess_it_seq (id bigint GENERATED ALWAYS AS IDENTITY, v int)",
		"CREATE TABLE schema_migrations (version bigint)",
	} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}

	// A password with a quote in it must survive; run twice to prove the
	// second run resets rather than failing on an existing role.
	for _, password := range []string{"first'pw", "second'pw"} {
		if err := EnsureRole(ctx, pool, role, password); err != nil {
			t.Fatalf("EnsureRole() error = %v", err)
		}
	}
	if err := Grant(ctx, pool, role, []string{"pgaccess_it_mut"}); err != nil {
		t.Fatalf("Grant() error = %v", err)
	}

	var attrs struct{ Super, CreateDB, CreateRole, CanLogin bool }
	if err := pool.QueryRow(ctx,
		`SELECT rolsuper, rolcreatedb, rolcreaterole, rolcanlogin FROM pg_roles WHERE rolname = $1`, role,
	).Scan(&attrs.Super, &attrs.CreateDB, &attrs.CreateRole, &attrs.CanLogin); err != nil {
		t.Fatal(err)
	}
	if attrs.Super || attrs.CreateDB || attrs.CreateRole || !attrs.CanLogin {
		t.Fatalf("role attributes = %+v, want a plain login", attrs)
	}

	cfg.ConnConfig.RuntimeParams["role"] = role
	rt, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rt.Close)

	allowed := []string{
		"INSERT INTO pgaccess_it_plain VALUES (1)",
		"SELECT * FROM pgaccess_it_plain",
		"INSERT INTO pgaccess_it_mut VALUES (1)",
		"UPDATE pgaccess_it_mut SET id = 2",
		"INSERT INTO pgaccess_it_seq (v) VALUES (1)", // needs the identity sequence
	}
	for _, q := range allowed {
		if _, err := rt.Exec(ctx, q); err != nil {
			t.Errorf("%q should be allowed: %v", q, err)
		}
	}
	denied := []string{
		"UPDATE pgaccess_it_plain SET id = 2",
		"DELETE FROM pgaccess_it_plain",
		"DELETE FROM pgaccess_it_mut",
		"TRUNCATE pgaccess_it_plain",
		"SELECT * FROM schema_migrations",
		"DROP TABLE pgaccess_it_plain",
	}
	for _, q := range denied {
		if _, err := rt.Exec(ctx, q); err == nil {
			t.Errorf("%q should be denied", q)
		}
	}

	// Removing a table from the mutable list takes UPDATE away again.
	if err := Grant(ctx, pool, role, nil); err != nil {
		t.Fatalf("Grant() error = %v", err)
	}
	if _, err := rt.Exec(ctx, "UPDATE pgaccess_it_mut SET id = 3"); err == nil {
		t.Error("UPDATE on a table no longer listed as mutable should be denied")
	}
}
