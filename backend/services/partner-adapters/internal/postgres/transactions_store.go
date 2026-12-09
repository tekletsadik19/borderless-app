package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrNotFound is returned when a lookup by ID matches no record.
var ErrNotFound = errors.New("postgres: not found")

// ErrIdempotencyConflict means a caller reused a durable partner-attempt key
// for different economic parameters. Returning the original row would make a
// retry look successful while silently accepting a changed request.
var ErrIdempotencyConflict = errors.New("postgres: idempotency key conflicts with existing transaction")

// PayInRecord is a persisted pay-in attempt, real or simulated.
type PayInRecord struct {
	ID               string
	IdempotencyKey   string
	PartnerID        string
	TransferID       string
	AmountMinorUnits int64
	Currency         string
	Status           string // PENDING | SETTLED | FAILED
	Simulated        bool
	FailureReason    string
}

// PayoutRecord is a persisted payout attempt, real or simulated.
type PayoutRecord struct {
	ID               string
	IdempotencyKey   string
	PartnerID        string
	TransferID       string
	RecipientRef     string
	AmountMinorUnits int64
	Currency         string
	Status           string // PENDING | PAID | FAILED
	Simulated        bool
	FailureReason    string
	CreatedAt        time.Time // set on reads
}

// TransactionsStore persists and retrieves pay-in/payout attempt
// records — the durable log GetPayInStatus/GetPayoutStatus read from.
type TransactionsStore struct {
	pool *pgxpool.Pool
}

// NewTransactionsStore returns a TransactionsStore backed by the given pool.
func NewTransactionsStore(pool *pgxpool.Pool) *TransactionsStore {
	return &TransactionsStore{pool: pool}
}

// InsertPayIn records a pay-in attempt. A retried attempt with the
// same (idempotency_key, partner_id) returns the original record
// instead of erroring or inserting a duplicate.
func (s *TransactionsStore) InsertPayIn(ctx context.Context, rec PayInRecord) (PayInRecord, error) {
	var out PayInRecord
	err := s.pool.QueryRow(ctx, `
		INSERT INTO pay_in_transactions
			(id, idempotency_key, partner_id, transfer_id, amount_minor_units, currency, status, simulated, failure_reason)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (idempotency_key, partner_id) DO UPDATE SET idempotency_key = EXCLUDED.idempotency_key
		RETURNING id, idempotency_key, partner_id, transfer_id, amount_minor_units, currency, status, simulated, failure_reason
	`, rec.ID, rec.IdempotencyKey, rec.PartnerID, rec.TransferID, rec.AmountMinorUnits, rec.Currency, rec.Status, rec.Simulated, rec.FailureReason,
	).Scan(&out.ID, &out.IdempotencyKey, &out.PartnerID, &out.TransferID, &out.AmountMinorUnits, &out.Currency, &out.Status, &out.Simulated, &out.FailureReason)
	if err != nil {
		return PayInRecord{}, fmt.Errorf("postgres: insert pay-in: %w", err)
	}
	if out.TransferID != rec.TransferID || out.AmountMinorUnits != rec.AmountMinorUnits || out.Currency != rec.Currency || out.Simulated != rec.Simulated {
		return PayInRecord{}, ErrIdempotencyConflict
	}
	return out, nil
}

// GetPayIn looks up a pay-in record by ID.
func (s *TransactionsStore) GetPayIn(ctx context.Context, id string) (PayInRecord, error) {
	var out PayInRecord
	err := s.pool.QueryRow(ctx, `
		SELECT id, idempotency_key, partner_id, transfer_id, amount_minor_units, currency, status, simulated, failure_reason
		FROM pay_in_transactions WHERE id = $1
	`, id).Scan(&out.ID, &out.IdempotencyKey, &out.PartnerID, &out.TransferID, &out.AmountMinorUnits, &out.Currency, &out.Status, &out.Simulated, &out.FailureReason)
	if errors.Is(err, pgx.ErrNoRows) {
		return PayInRecord{}, ErrNotFound
	}
	if err != nil {
		return PayInRecord{}, fmt.Errorf("postgres: get pay-in: %w", err)
	}
	return out, nil
}

// InsertPayout records a payout attempt, mirroring InsertPayIn.
func (s *TransactionsStore) InsertPayout(ctx context.Context, rec PayoutRecord) (PayoutRecord, error) {
	var out PayoutRecord
	err := s.pool.QueryRow(ctx, `
		INSERT INTO payout_transactions
			(id, idempotency_key, partner_id, transfer_id, recipient_ref, amount_minor_units, currency, status, simulated, failure_reason)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		ON CONFLICT (idempotency_key, partner_id) DO UPDATE SET idempotency_key = EXCLUDED.idempotency_key
		RETURNING id, idempotency_key, partner_id, transfer_id, recipient_ref, amount_minor_units, currency, status, simulated, failure_reason
	`, rec.ID, rec.IdempotencyKey, rec.PartnerID, rec.TransferID, rec.RecipientRef, rec.AmountMinorUnits, rec.Currency, rec.Status, rec.Simulated, rec.FailureReason,
	).Scan(&out.ID, &out.IdempotencyKey, &out.PartnerID, &out.TransferID, &out.RecipientRef, &out.AmountMinorUnits, &out.Currency, &out.Status, &out.Simulated, &out.FailureReason)
	if err != nil {
		return PayoutRecord{}, fmt.Errorf("postgres: insert payout: %w", err)
	}
	if out.TransferID != rec.TransferID || out.RecipientRef != rec.RecipientRef || out.AmountMinorUnits != rec.AmountMinorUnits || out.Currency != rec.Currency || out.Simulated != rec.Simulated {
		return PayoutRecord{}, ErrIdempotencyConflict
	}
	return out, nil
}

// GetPayout looks up a payout record by ID.
func (s *TransactionsStore) GetPayout(ctx context.Context, id string) (PayoutRecord, error) {
	var out PayoutRecord
	err := s.pool.QueryRow(ctx, `
		SELECT id, idempotency_key, partner_id, transfer_id, recipient_ref, amount_minor_units, currency, status, simulated, failure_reason
		FROM payout_transactions WHERE id = $1
	`, id).Scan(&out.ID, &out.IdempotencyKey, &out.PartnerID, &out.TransferID, &out.RecipientRef, &out.AmountMinorUnits, &out.Currency, &out.Status, &out.Simulated, &out.FailureReason)
	if errors.Is(err, pgx.ErrNoRows) {
		return PayoutRecord{}, ErrNotFound
	}
	if err != nil {
		return PayoutRecord{}, fmt.Errorf("postgres: get payout: %w", err)
	}
	return out, nil
}

// ListPayouts returns a partner's payout records created in [from, to),
// oldest first: our side of reconciliation.
func (s *TransactionsStore) ListPayouts(ctx context.Context, partnerID string, from, to time.Time) ([]PayoutRecord, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, idempotency_key, partner_id, transfer_id, recipient_ref, amount_minor_units, currency, status, simulated, failure_reason, created_at
		FROM payout_transactions
		WHERE partner_id = $1 AND created_at >= $2 AND created_at < $3
		ORDER BY created_at, id`, partnerID, from, to)
	if err != nil {
		return nil, fmt.Errorf("postgres: list payouts: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (PayoutRecord, error) {
		var r PayoutRecord
		return r, row.Scan(&r.ID, &r.IdempotencyKey, &r.PartnerID, &r.TransferID, &r.RecipientRef, &r.AmountMinorUnits, &r.Currency, &r.Status, &r.Simulated, &r.FailureReason, &r.CreatedAt)
	})
	if err != nil {
		return nil, fmt.Errorf("postgres: list payouts: %w", err)
	}
	return out, nil
}
