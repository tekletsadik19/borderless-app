// Package postgres provides the partner-adapters service's Postgres
// connection pool, migration runner, and the repositories backing the
// adapter registry, scenario overrides, and transaction records.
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
// rather than opening a second one.
func Migrate(pool *pgxpool.Pool) error {
	source, err := iofs.New(migrationsFS, "migrations")
	if err != nil {
		return fmt.Errorf("postgres: load embedded migrations: %w", err)
	}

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
// adapter_registry and scenario_overrides are operator-edited settings;
// pay_in_transactions and payout_transactions upsert on their idempotency
// key (ON CONFLICT DO UPDATE), which needs UPDATE.
var MutableTables = []string{"adapter_registry", "scenario_overrides", "pay_in_transactions", "payout_transactions"}
