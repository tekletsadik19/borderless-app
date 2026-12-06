// Package postgres provides the ledger service's Postgres connection
// pool, migration runner, and ledger.Repository implementation.
package postgres

import (
	"context"
	"embed"
	"errors"
	"fmt"

	"github.com/golang-migrate/migrate/v4"
	pgxmigrate "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/libs/observability"
	"github.com/jackc/pgx/v5/stdlib"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// NewPool opens a connection pool against the given DSN
// (postgres://user:pass@host:port/dbname).
func NewPool(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("postgres: parse dsn: %w", err)
	}
	observability.InstrumentPgx(cfg)
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("postgres: open pool: %w", err)
	}

	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("postgres: ping: %w", err)
	}

	return pool, nil
}

// Migrate applies every pending migration in
// internal/postgres/migrations, reusing the given pool's connections
// rather than opening a second one. Called once at service startup —
// a service with a schema mismatch should fail to start, not fail
// confusingly on its first request.
func Migrate(pool *pgxpool.Pool) error {
	source, err := iofs.New(migrationsFS, "migrations")
	if err != nil {
		return fmt.Errorf("postgres: load embedded migrations: %w", err)
	}

	// golang-migrate's pgx/v5 driver wants a database/sql handle;
	// stdlib.OpenDBFromPool adapts our pgxpool.Pool to one without
	// opening a separate connection pool.
	db := stdlib.OpenDBFromPool(pool)
	defer func() { _ = db.Close() }()

	driver, err := pgxmigrate.WithInstance(db, &pgxmigrate.Config{})
	if err != nil {
		return fmt.Errorf("postgres: init migrate driver: %w", err)
	}

	m, err := migrate.NewWithInstance("iofs", source, "pgx5", driver)
	if err != nil {
		return fmt.Errorf("postgres: init migrator: %w", err)
	}
	defer func() { _, _ = m.Close() }()

	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("postgres: apply migrations: %w", err)
	}

	return nil
}

// MutableTables lists the tables this service updates; the runtime
// database role is granted UPDATE on these and only SELECT and INSERT on
// everything else (see libs/pgaccess). Keep it exact: the integration tests
// can run as that role, so a missing table fails CI rather than staging.
//
// accounts, and only for its row lock: a guarded debit takes SELECT ... FOR
// UPDATE on the account so concurrent debits cannot overdraw it, and
// Postgres requires UPDATE for that. No account column is ever written.
// ledger_entries is inserted and read, never changed (a trigger enforces it).
var MutableTables = []string{"accounts"}
