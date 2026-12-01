// Package pgaccess lets a service run with a narrower database login than
// the one that owns its schema.
//
// Left alone, every service connects as the owner of its own tables, so a
// bug or a stolen credential could rewrite anything the service can reach.
// With this package a service has two logins:
//
//   - the owner migrates the schema and grants the runtime role its access;
//   - the runtime role serves requests, and can only SELECT and INSERT,
//     plus UPDATE on the few tables the service genuinely edits.
//
// The append-only triggers in each service's migrations hold regardless of
// role; this narrows what the running service may do on top of them.
//
// It relies on Postgres 15+, where ordinary roles may not CREATE in the
// public schema; on older versions the runtime role could still create
// tables. The repo targets Postgres 16.
//
// Behaviour is selected by environment, and the default (neither variable
// set) is the one local development has always had: migrate at startup,
// then serve.
//
//	RUN_MIGRATIONS=false  serve without migrating (the pod uses the runtime role)
//	MIGRATE_ONLY=true     migrate, then exit (the migration Job uses the owner role).
//	                      If RUNTIME_DB_ROLE is set it also grants that role its
//	                      access, and if RUNTIME_DB_PASSWORD is set too it first
//	                      creates the role (or resets its password) as a plain
//	                      login with no privileges of its own. The role is made
//	                      here, not by the platform, because Cloud SQL gives
//	                      every login created through its API superuser-like
//	                      membership, which would defeat the point.
package pgaccess

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Prepare runs the startup database work selected by the environment and
// reports whether the caller should go on to serve. mutable lists the
// tables the service updates; every other table is insert/select-only for
// the runtime role.
func Prepare(ctx context.Context, logger *slog.Logger, pool *pgxpool.Pool, migrate func(*pgxpool.Pool) error, mutable []string) (serve bool, err error) {
	migrateOnly := strings.EqualFold(os.Getenv("MIGRATE_ONLY"), "true")

	if migrateOnly || !strings.EqualFold(os.Getenv("RUN_MIGRATIONS"), "false") {
		if err := migrate(pool); err != nil {
			return false, err
		}
		logger.Info("migrations applied")
	}

	if !migrateOnly {
		return true, nil
	}
	if role := os.Getenv("RUNTIME_DB_ROLE"); role != "" {
		if password := os.Getenv("RUNTIME_DB_PASSWORD"); password != "" {
			if err := EnsureRole(ctx, pool, role, password); err != nil {
				return false, err
			}
		}
		if err := Grant(ctx, pool, role, mutable); err != nil {
			return false, err
		}
		logger.Info("runtime access granted", "role", role)
	}
	return false, nil
}

// EnsureRole creates role as a plain login that can do nothing until Grant
// gives it access, or, if it already exists, resets its password and login
// attributes to the same. It is safe to run on every deploy, which is how a
// rotated password reaches the database.
func EnsureRole(ctx context.Context, pool *pgxpool.Pool, role, password string) error {
	var exists bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = $1)`, role).Scan(&exists); err != nil {
		return fmt.Errorf("pgaccess: look up role: %w", err)
	}
	verb := "CREATE"
	if exists {
		verb = "ALTER"
	}
	// DDL cannot take bind parameters. The role is quoted as an identifier
	// and the password as a string literal with quotes doubled
	// (standard_conforming_strings is on, so backslashes are literal).
	stmt := verb + " ROLE " + pgx.Identifier{role}.Sanitize() +
		" LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT PASSWORD '" + strings.ReplaceAll(password, "'", "''") + "'"
	if _, err := pool.Exec(ctx, stmt); err != nil {
		// Never include stmt: it carries the password.
		return fmt.Errorf("pgaccess: %s role %q: %w", strings.ToLower(verb), role, err)
	}
	return nil
}

// Grant makes role's access to the public schema exactly: SELECT and INSERT
// on every table, UPDATE on the tables in mutable, use of sequences, and
// nothing on schema_migrations. Anything it held before is revoked first, so
// removing a table from mutable takes the privilege away on the next run.
// Run it as the schema owner, after migrating.
func Grant(ctx context.Context, pool *pgxpool.Pool, role string, mutable []string) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("pgaccess: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	for _, stmt := range grantStatements(role, mutable) {
		if _, err := tx.Exec(ctx, stmt); err != nil {
			return fmt.Errorf("pgaccess: %s: %w", stmt, err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("pgaccess: commit: %w", err)
	}
	return nil
}

func grantStatements(role string, mutable []string) []string {
	r := pgx.Identifier{role}.Sanitize()
	stmts := []string{
		"REVOKE ALL ON ALL TABLES IN SCHEMA public FROM " + r,
		"REVOKE ALL ON ALL SEQUENCES IN SCHEMA public FROM " + r,
		"GRANT SELECT, INSERT ON ALL TABLES IN SCHEMA public TO " + r,
	}
	for _, table := range mutable {
		stmts = append(stmts, "GRANT UPDATE ON TABLE "+pgx.Identifier{table}.Sanitize()+" TO "+r)
	}
	return append(stmts,
		"GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO "+r,
		// The migrator's bookkeeping is not the application's business.
		"REVOKE ALL ON TABLE schema_migrations FROM "+r,
	)
}
