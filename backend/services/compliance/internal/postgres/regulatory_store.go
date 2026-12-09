package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/borderless/backend/services/compliance/internal/regulatory"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// RegulatoryStore persists the regulatory register in Postgres.
type RegulatoryStore struct{ pool *pgxpool.Pool }

// NewRegulatoryStore creates a Postgres-backed regulatory store.
func NewRegulatoryStore(pool *pgxpool.Pool) *RegulatoryStore { return &RegulatoryStore{pool: pool} }

var _ regulatory.Store = (*RegulatoryStore)(nil)

// Put inserts a new obligation version.
func (s *RegulatoryStore) Put(ctx context.Context, o regulatory.Obligation) error {
	if err := regulatory.Validate(o); err != nil {
		return err
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO regulatory_obligations
		(id, version, jurisdiction, authority, title, summary, source_url, effective_at, review_due_at, owner, status, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`, o.ID, o.Version, o.Jurisdiction, o.Authority, o.Title, o.Summary, o.SourceURL, o.EffectiveAt, o.ReviewDueAt, o.Owner, string(o.Status), o.CreatedAt)
	if err != nil {
		return fmt.Errorf("postgres: put regulatory obligation: %w", err)
	}
	return nil
}

// AddEvent appends a review event for an existing obligation version.
func (s *RegulatoryStore) AddEvent(ctx context.Context, e regulatory.Event) error {
	if err := regulatory.ValidateEvent(e); err != nil {
		return err
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO regulatory_obligation_events
		(obligation_id, version, status, note, actor, created_at) VALUES ($1,$2,$3,$4,$5,$6)`, e.ObligationID, e.Version, string(e.Status), e.Note, e.Actor, e.At)
	if err != nil {
		return fmt.Errorf("postgres: add regulatory event: %w", err)
	}
	return nil
}

// Get returns one obligation version when it exists.
func (s *RegulatoryStore) Get(ctx context.Context, id string, version int) (regulatory.Obligation, bool, error) {
	var o regulatory.Obligation
	var status string
	err := s.pool.QueryRow(ctx, `SELECT id, version, jurisdiction, authority, title, summary, source_url, effective_at, review_due_at, owner, status, created_at
		FROM regulatory_obligations WHERE id=$1 AND version=$2`, id, version).Scan(&o.ID, &o.Version, &o.Jurisdiction, &o.Authority, &o.Title, &o.Summary, &o.SourceURL, &o.EffectiveAt, &o.ReviewDueAt, &o.Owner, &status, &o.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return regulatory.Obligation{}, false, nil
	}
	if err != nil {
		return regulatory.Obligation{}, false, fmt.Errorf("postgres: get regulatory obligation: %w", err)
	}
	o.Status = regulatory.Status(status)
	return o, true, nil
}

// Due returns active obligations whose review date has arrived.
func (s *RegulatoryStore) Due(ctx context.Context, now time.Time, limit int) ([]regulatory.Obligation, error) {
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	rows, err := s.pool.Query(ctx, `SELECT id, version, jurisdiction, authority, title, summary, source_url, effective_at, review_due_at, owner, status, created_at
		FROM regulatory_obligations WHERE status <> 'RETIRED' AND review_due_at <= $1 ORDER BY review_due_at, id LIMIT $2`, now, limit)
	if err != nil {
		return nil, fmt.Errorf("postgres: due regulatory obligations: %w", err)
	}
	defer rows.Close()
	var out []regulatory.Obligation
	for rows.Next() {
		var o regulatory.Obligation
		var status string
		if err := rows.Scan(&o.ID, &o.Version, &o.Jurisdiction, &o.Authority, &o.Title, &o.Summary, &o.SourceURL, &o.EffectiveAt, &o.ReviewDueAt, &o.Owner, &status, &o.CreatedAt); err != nil {
			return nil, err
		}
		o.Status = regulatory.Status(status)
		out = append(out, o)
	}
	return out, rows.Err()
}
