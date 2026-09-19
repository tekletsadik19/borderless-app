package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/services/quotes-fx/internal/quotes"
)

// QuoteStore is the Postgres-backed implementation of quotes.Store.
type QuoteStore struct {
	pool *pgxpool.Pool
}

// NewQuoteStore returns a QuoteStore backed by the given pool.
func NewQuoteStore(pool *pgxpool.Pool) *QuoteStore {
	return &QuoteStore{pool: pool}
}

var _ quotes.Store = (*QuoteStore)(nil)

// Insert implements quotes.Store.
func (s *QuoteStore) Insert(ctx context.Context, q quotes.Quote) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO quotes
			(id, send_amount_minor_units, send_currency, fee_minor_units, fee_currency,
			 exchange_rate, receive_amount_minor_units, receive_currency, locked, created_at, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
	`, q.ID, q.SendAmount.AmountMinorUnits, q.SendAmount.Currency, q.Fee.AmountMinorUnits, q.Fee.Currency,
		q.ExchangeRate, q.ReceiveAmount.AmountMinorUnits, q.ReceiveAmount.Currency, q.Locked, q.CreatedAt, q.ExpiresAt)
	if err != nil {
		return fmt.Errorf("postgres: insert quote: %w", err)
	}
	return nil
}

// Get implements quotes.Store.
func (s *QuoteStore) Get(ctx context.Context, id string) (quotes.Quote, bool, error) {
	q, err := s.scanOne(ctx, `
		SELECT id, send_amount_minor_units, send_currency, fee_minor_units, fee_currency,
		       exchange_rate, receive_amount_minor_units, receive_currency, locked, created_at, expires_at
		FROM quotes WHERE id = $1
	`, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return quotes.Quote{}, false, nil
	}
	if err != nil {
		return quotes.Quote{}, false, err
	}
	return q, true, nil
}

// Lock implements quotes.Store. The WHERE clause makes the
// not-expired check atomic with the update — a single round trip, not
// a read-then-write race.
func (s *QuoteStore) Lock(ctx context.Context, id string, newExpiresAt time.Time) (quotes.Quote, error) {
	q, err := s.scanOne(ctx, `
		UPDATE quotes SET locked = true, expires_at = $2
		WHERE id = $1 AND expires_at > now()
		RETURNING id, send_amount_minor_units, send_currency, fee_minor_units, fee_currency,
		          exchange_rate, receive_amount_minor_units, receive_currency, locked, created_at, expires_at
	`, id, newExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return quotes.Quote{}, quotes.ErrQuoteExpired
	}
	if err != nil {
		return quotes.Quote{}, err
	}
	return q, nil
}

func (s *QuoteStore) scanOne(ctx context.Context, sql string, args ...any) (quotes.Quote, error) {
	var q quotes.Quote
	err := s.pool.QueryRow(ctx, sql, args...).Scan(
		&q.ID, &q.SendAmount.AmountMinorUnits, &q.SendAmount.Currency,
		&q.Fee.AmountMinorUnits, &q.Fee.Currency,
		&q.ExchangeRate, &q.ReceiveAmount.AmountMinorUnits, &q.ReceiveAmount.Currency,
		&q.Locked, &q.CreatedAt, &q.ExpiresAt,
	)
	if err != nil {
		return quotes.Quote{}, fmt.Errorf("postgres: scan quote: %w", err)
	}
	return q, nil
}
