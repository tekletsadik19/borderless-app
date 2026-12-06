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

// HasLiveModes reports whether any (capability, partner) is configured
// LIVE_SANDBOX or LIVE_PROD; logged at startup when simulation is disabled.
func (s *RegistryStore) HasLiveModes(ctx context.Context) (bool, error) {
	var ok bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM adapter_registry WHERE mode <> 'SIMULATED')`).Scan(&ok); err != nil {
		return false, fmt.Errorf("postgres: live modes: %w", err)
	}
	return ok, nil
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

// ScenarioOverride is one active row of scenario_overrides.
type ScenarioOverride struct {
	ID         string    `json:"id"`
	Capability string    `json:"capability"`
	PartnerID  string    `json:"partner_id"`
	TargetRef  string    `json:"target_ref"`
	Scenario   string    `json:"scenario"`
	ExpiresAt  time.Time `json:"expires_at"`
	CreatedAt  time.Time `json:"created_at"`
}

// ListActiveScenarios returns unexpired overrides, newest first.
func (s *RegistryStore) ListActiveScenarios(ctx context.Context) ([]ScenarioOverride, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, capability, partner_id, target_ref, scenario, expires_at, created_at
		FROM scenario_overrides WHERE expires_at > now() ORDER BY created_at DESC
	`)
	if err != nil {
		return nil, fmt.Errorf("postgres: list scenarios: %w", err)
	}
	defer rows.Close()
	out := []ScenarioOverride{}
	for rows.Next() {
		var o ScenarioOverride
		if err := rows.Scan(&o.ID, &o.Capability, &o.PartnerID, &o.TargetRef, &o.Scenario, &o.ExpiresAt, &o.CreatedAt); err != nil {
			return nil, fmt.Errorf("postgres: scan scenario: %w", err)
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// ClearScenario expires an override immediately, reporting whether an
// active one existed. Rows are kept (expired) as an audit trail.
func (s *RegistryStore) ClearScenario(ctx context.Context, id string) (bool, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE scenario_overrides SET expires_at = now() WHERE id = $1 AND expires_at > now()`, id)
	if err != nil {
		return false, fmt.Errorf("postgres: clear scenario: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}
