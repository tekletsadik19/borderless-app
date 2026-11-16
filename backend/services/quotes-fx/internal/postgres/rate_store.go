package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// CurrencyPairEURETB is the only pair this service handles today.
const CurrencyPairEURETB = "EUR/ETB"

// RateStore is the Postgres-backed implementation of
// internal/quotes.RateSource, plus admin write access.
type RateStore struct {
	pool *pgxpool.Pool
}

// NewRateStore returns a RateStore backed by the given pool.
func NewRateStore(pool *pgxpool.Pool) *RateStore {
	return &RateStore{pool: pool}
}

// CurrentRate implements quotes.RateSource for CurrencyPairEURETB: the
// newest row in the pair's append-only history.
func (s *RateStore) CurrentRate(ctx context.Context) (float64, error) {
	var rate float64
	err := s.pool.QueryRow(ctx, `
		SELECT rate FROM rates WHERE currency_pair = $1 ORDER BY id DESC LIMIT 1
	`, CurrencyPairEURETB).Scan(&rate)
	if err != nil {
		return 0, fmt.Errorf("postgres: get rate: %w", err)
	}
	return rate, nil
}

// UpdateRate sets the current EUR/ETB rate by appending to the rate
// history; earlier rates are never overwritten (the database refuses
// UPDATE and DELETE on rates). Operator tooling only (no
// gRPC RPC exposes this yet) — see this service's README.
func (s *RateStore) UpdateRate(ctx context.Context, rate float64) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO rates (currency_pair, rate) VALUES ($1, $2)
	`, CurrencyPairEURETB, rate)
	if err != nil {
		return fmt.Errorf("postgres: update rate: %w", err)
	}
	return nil
}
