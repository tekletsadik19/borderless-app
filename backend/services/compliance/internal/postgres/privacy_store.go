package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/libs/tfr"
	"github.com/borderless/backend/services/compliance/internal/kyc"
	"github.com/borderless/backend/services/compliance/internal/privacy"
	"github.com/borderless/backend/services/compliance/internal/travel"
)

// PrivacyStore is the Postgres implementation of privacy.Store.
type PrivacyStore struct {
	pool *pgxpool.Pool
	kyc  *KycStore
}

// NewPrivacyStore returns a PrivacyStore.
func NewPrivacyStore(pool *pgxpool.Pool) *PrivacyStore {
	return &PrivacyStore{pool: pool, kyc: NewKycStore(pool)}
}

var _ privacy.Store = (*PrivacyStore)(nil)

// LastActivity implements privacy.Store.
func (s *PrivacyStore) LastActivity(ctx context.Context, userID string) (time.Time, bool, error) {
	var last *time.Time
	err := s.pool.QueryRow(ctx, `
		SELECT max(t) FROM (
			SELECT max(created_at) AS t FROM transfer_checks WHERE user_id = $1
			UNION ALL SELECT max(created_at) FROM transfer_information WHERE user_id = $1
			UNION ALL SELECT max(created_at) FROM kyc_transitions WHERE user_id = $1
			UNION ALL SELECT max(created_at) FROM kyc_identities WHERE user_id = $1
		) x
	`, userID).Scan(&last)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("postgres: last activity: %w", err)
	}
	if last == nil {
		return time.Time{}, false, nil
	}
	return *last, true, nil
}

// PutRequest implements privacy.Store.
func (s *PrivacyStore) PutRequest(ctx context.Context, r privacy.Request) (privacy.Request, error) {
	if _, err := s.pool.Exec(ctx, `
		INSERT INTO erasure_requests (user_id, reason, requested_at, retain_until) VALUES ($1, $2, $3, $4)
		ON CONFLICT (user_id) DO NOTHING
	`, r.UserID, r.Reason, r.RequestedAt, r.RetainUntil); err != nil {
		return privacy.Request{}, fmt.Errorf("postgres: put erasure request: %w", err)
	}
	got, _, err := s.GetRequest(ctx, r.UserID)
	return got, err
}

// GetRequest implements privacy.Store.
func (s *PrivacyStore) GetRequest(ctx context.Context, userID string) (privacy.Request, bool, error) {
	var r privacy.Request
	var shredded *time.Time
	err := s.pool.QueryRow(ctx, `
		SELECT q.user_id, q.reason, q.requested_at, q.retain_until, c.shredded_at
		FROM erasure_requests q LEFT JOIN erasure_completions c USING (user_id) WHERE q.user_id = $1
	`, userID).Scan(&r.UserID, &r.Reason, &r.RequestedAt, &r.RetainUntil, &shredded)
	if errors.Is(err, pgx.ErrNoRows) {
		return privacy.Request{}, false, nil
	}
	if err != nil {
		return privacy.Request{}, false, fmt.Errorf("postgres: get erasure request: %w", err)
	}
	if shredded != nil {
		r.ShreddedAt = *shredded
	}
	return r, true, nil
}

// Due implements privacy.Store.
func (s *PrivacyStore) Due(ctx context.Context, now time.Time, limit int) ([]privacy.Request, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT q.user_id, q.reason, q.requested_at, q.retain_until
		FROM erasure_requests q LEFT JOIN erasure_completions c USING (user_id)
		WHERE c.user_id IS NULL AND q.retain_until <= $1 ORDER BY q.retain_until LIMIT $2
	`, now, limit)
	if err != nil {
		return nil, fmt.Errorf("postgres: due erasures: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (privacy.Request, error) {
		var r privacy.Request
		err := row.Scan(&r.UserID, &r.Reason, &r.RequestedAt, &r.RetainUntil)
		return r, err
	})
}

// MarkShredded implements privacy.Store.
func (s *PrivacyStore) MarkShredded(ctx context.Context, userID string, at time.Time) error {
	if _, err := s.pool.Exec(ctx, `
		INSERT INTO erasure_completions (user_id, shredded_at) VALUES ($1, $2) ON CONFLICT (user_id) DO NOTHING
	`, userID, at); err != nil {
		return fmt.Errorf("postgres: mark shredded: %w", err)
	}
	return nil
}

// TransferRows implements privacy.Store.
func (s *PrivacyStore) TransferRows(ctx context.Context, userID string) ([]travel.Row, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT transfer_id, user_id, band, amount_minor_units, currency, payer_customer_id, payer_account, payer_identity_verified, sealed, created_at
		FROM transfer_information WHERE user_id = $1 ORDER BY created_at
	`, userID)
	if err != nil {
		return nil, fmt.Errorf("postgres: transfer rows: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (travel.Row, error) {
		var r travel.Row
		var band string
		if err := row.Scan(&r.TransferID, &r.UserID, &band, &r.AmountMinor, &r.Currency, &r.PayerCustomerID, &r.PayerAccount, &r.PayerVerified, &r.Sealed, &r.CreatedAt); err != nil {
			return r, err
		}
		if band == tfr.BandAtOrAboveThreshold.String() {
			r.Band = tfr.BandAtOrAboveThreshold
		} else {
			r.Band = tfr.BandBelowThreshold
		}
		return r, nil
	})
}

// KycHistory implements privacy.Store.
func (s *PrivacyStore) KycHistory(ctx context.Context, userID string) ([]kyc.Transition, error) {
	return s.kyc.History(ctx, userID)
}
