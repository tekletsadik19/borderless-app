package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/services/compliance/internal/limits"
)

// LimitsStore is the Postgres side of the limits engine.
type LimitsStore struct{ pool *pgxpool.Pool }

// NewLimitsStore returns a LimitsStore.
func NewLimitsStore(pool *pgxpool.Pool) *LimitsStore { return &LimitsStore{pool: pool} }

var (
	_ limits.Spends = (*LimitsStore)(nil)
	_ limits.Tiers  = (*LimitsStore)(nil)
)

// SpentSince implements limits.Spends. Each transfer counts once however many
// times it was checked, and the transfer being checked counts not at all.
func (s *LimitsStore) SpentSince(ctx context.Context, userID, currency, exceptTransferID string, now time.Time) (limits.Spent, error) {
	var out limits.Spent
	err := s.pool.QueryRow(ctx, `
		WITH t AS (
			SELECT DISTINCT ON (transfer_id) transfer_id, amount_minor_units, created_at
			FROM transfer_checks
			WHERE user_id = $1 AND currency = $2 AND transfer_id <> $3 AND created_at >= $4
			ORDER BY transfer_id, created_at
		)
		SELECT COALESCE(sum(amount_minor_units) FILTER (WHERE created_at >= $5), 0),
		       COALESCE(sum(amount_minor_units), 0)
		FROM t
	`, userID, currency, exceptTransferID, now.Add(-limits.MonthWindow), now.Add(-limits.DayWindow)).Scan(&out.Day, &out.Month)
	if err != nil {
		return limits.Spent{}, fmt.Errorf("postgres: spent since: %w", err)
	}
	return out, nil
}

// TierOf implements limits.Tiers.
func (s *LimitsStore) TierOf(ctx context.Context, userID string) (limits.Tier, error) {
	var tier string
	err := s.pool.QueryRow(ctx, `
		SELECT tier FROM account_tier_changes WHERE user_id = $1 ORDER BY created_at DESC, id DESC LIMIT 1
	`, userID).Scan(&tier)
	if errors.Is(err, pgx.ErrNoRows) {
		return limits.TierStandard, nil
	}
	if err != nil {
		return "", fmt.Errorf("postgres: tier of: %w", err)
	}
	return limits.Tier(tier), nil
}

// SetTier records a tier change. The back office calls it after a
// maker-checker approval, with the approval's ID as requestID: the same
// request applied again changes nothing. An empty requestID is always a new change.
func (s *LimitsStore) SetTier(ctx context.Context, userID string, tier limits.Tier, setBy, reason, requestID string) error {
	var req *string
	if requestID != "" {
		req = &requestID
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO account_tier_changes (id, user_id, tier, set_by, reason, request_id) VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (request_id) WHERE request_id IS NOT NULL DO NOTHING
	`, uuid.NewString(), userID, string(tier), setBy, reason, req)
	if err != nil {
		return fmt.Errorf("postgres: set tier: %w", err)
	}
	return nil
}
