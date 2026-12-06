package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/libs/tfr"
	"github.com/borderless/backend/services/compliance/internal/travel"
)

// TravelStore is the Postgres implementation of travel.Store
// (migration 0005).
type TravelStore struct {
	pool *pgxpool.Pool
}

// NewTravelStore returns a TravelStore backed by the given pool.
func NewTravelStore(pool *pgxpool.Pool) *TravelStore { return &TravelStore{pool: pool} }

var _ travel.Store = (*TravelStore)(nil)

// Put implements travel.Store: the first row recorded for a transfer
// wins, and is what is returned.
func (s *TravelStore) Put(ctx context.Context, r travel.Row) (travel.Row, error) {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO transfer_information
			(transfer_id, user_id, band, amount_minor_units, currency, payer_customer_id, payer_account, payer_identity_verified, sealed)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (transfer_id) DO NOTHING
	`, r.TransferID, r.UserID, r.Band.String(), r.AmountMinor, r.Currency, r.PayerCustomerID, r.PayerAccount, r.PayerVerified, r.Sealed)
	if err != nil {
		return travel.Row{}, fmt.Errorf("postgres: record transfer information: %w", err)
	}
	return s.Get(ctx, r.TransferID)
}

// Get implements travel.Store.
func (s *TravelStore) Get(ctx context.Context, transferID string) (travel.Row, error) {
	var r travel.Row
	var band string
	err := s.pool.QueryRow(ctx, `
		SELECT transfer_id, user_id, band, amount_minor_units, currency, payer_customer_id, payer_account, payer_identity_verified, sealed, created_at
		FROM transfer_information WHERE transfer_id = $1
	`, transferID).Scan(&r.TransferID, &r.UserID, &band, &r.AmountMinor, &r.Currency, &r.PayerCustomerID, &r.PayerAccount, &r.PayerVerified, &r.Sealed, &r.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return travel.Row{}, travel.ErrNotFound
	}
	if err != nil {
		return travel.Row{}, fmt.Errorf("postgres: get transfer information: %w", err)
	}
	switch band {
	case tfr.BandBelowThreshold.String():
		r.Band = tfr.BandBelowThreshold
	case tfr.BandAtOrAboveThreshold.String():
		r.Band = tfr.BandAtOrAboveThreshold
	default:
		return travel.Row{}, fmt.Errorf("postgres: transfer information has unknown band %q", band)
	}
	return r, nil
}
