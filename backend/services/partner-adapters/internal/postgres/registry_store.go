package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/libs/adapters"
	"github.com/borderless/backend/services/partner-adapters/internal/registry"
)

// RegistryStore is the Postgres-backed implementation of
// registry.Store.
type RegistryStore struct {
	pool *pgxpool.Pool
}

// NewRegistryStore returns a RegistryStore backed by the given pool.
func NewRegistryStore(pool *pgxpool.Pool) *RegistryStore {
	return &RegistryStore{pool: pool}
}

var _ registry.Store = (*RegistryStore)(nil)

// GetMode implements registry.Store.
func (s *RegistryStore) GetMode(ctx context.Context, capability, partnerID string) (adapters.Mode, bool, error) {
	var mode string
	err := s.pool.QueryRow(ctx,
		`SELECT mode FROM adapter_registry WHERE capability = $1 AND partner_id = $2`,
		capability, partnerID,
	).Scan(&mode)

	switch {
	case err == nil:
		return adapters.Mode(mode), true, nil
	case errors.Is(err, pgx.ErrNoRows):
		return "", false, nil
	default:
		return "", false, fmt.Errorf("postgres: get mode: %w", err)
	}
}

// ActiveScenario implements registry.Store. Prefers an exact
// target_ref match over a '*' wildcard, and ignores expired rows.
func (s *RegistryStore) ActiveScenario(ctx context.Context, capability, partnerID, targetRef string) (string, bool, error) {
	var scenario string
	err := s.pool.QueryRow(ctx, `
		SELECT scenario FROM scenario_overrides
		WHERE capability = $1 AND partner_id = $2 AND target_ref IN ($3, '*') AND expires_at > now()
		ORDER BY (target_ref = $3) DESC, created_at DESC
		LIMIT 1
	`, capability, partnerID, targetRef).Scan(&scenario)

	switch {
	case err == nil:
		return scenario, true, nil
	case errors.Is(err, pgx.ErrNoRows):
		return "", false, nil
	default:
		return "", false, fmt.Errorf("postgres: get active scenario: %w", err)
	}
}

// SetMode upserts the mode for (capability, partnerID). Used by
// operator tooling (see GitHub issue #10), not by request-serving
// code paths.
func (s *RegistryStore) SetMode(ctx context.Context, capability, partnerID string, mode adapters.Mode) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO adapter_registry (capability, partner_id, mode, updated_at)
		VALUES ($1, $2, $3, now())
		ON CONFLICT (capability, partner_id) DO UPDATE SET mode = EXCLUDED.mode, updated_at = now()
	`, capability, partnerID, string(mode))
	if err != nil {
		return fmt.Errorf("postgres: set mode: %w", err)
	}
	return nil
}

// SetScenario inserts a scenario override, active until expiresAt.
// Used by operator tooling (see GitHub issue #10).
func (s *RegistryStore) SetScenario(ctx context.Context, id, capability, partnerID, targetRef, scenario string, expiresAt time.Time) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO scenario_overrides (id, capability, partner_id, target_ref, scenario, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, id, capability, partnerID, targetRef, scenario, expiresAt)
	if err != nil {
		return fmt.Errorf("postgres: set scenario: %w", err)
	}
	return nil
}
