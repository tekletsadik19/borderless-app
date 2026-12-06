package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/libs/adapters"
	"github.com/borderless/backend/services/compliance/internal/kyc"
)

// KycStore is the Postgres implementation of kyc.Store (migration 0004).
type KycStore struct {
	pool *pgxpool.Pool
}

// NewKycStore returns a KycStore backed by the given pool.
func NewKycStore(pool *pgxpool.Pool) *KycStore {
	return &KycStore{pool: pool}
}

var _ kyc.Store = (*KycStore)(nil)

// Applicant implements kyc.Store.
func (s *KycStore) Applicant(ctx context.Context, userID string) (kyc.Applicant, error) {
	var a kyc.Applicant
	err := s.pool.QueryRow(ctx, `
		SELECT user_id, applicant_id, partner_id, simulated, created_at FROM kyc_applicants WHERE user_id = $1
	`, userID).Scan(&a.UserID, &a.ApplicantID, &a.PartnerID, &a.Simulated, &a.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return kyc.Applicant{}, kyc.ErrNotFound
	}
	if err != nil {
		return kyc.Applicant{}, fmt.Errorf("postgres: kyc applicant: %w", err)
	}
	return a, nil
}

// CreateApplicant implements kyc.Store: the first applicant recorded for
// a user wins.
func (s *KycStore) CreateApplicant(ctx context.Context, a kyc.Applicant) (kyc.Applicant, error) {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO kyc_applicants (user_id, applicant_id, partner_id, simulated)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (user_id) DO NOTHING
	`, a.UserID, a.ApplicantID, a.PartnerID, a.Simulated)
	if err != nil {
		return kyc.Applicant{}, fmt.Errorf("postgres: create kyc applicant: %w", err)
	}
	return s.Applicant(ctx, a.UserID)
}

// CreateSession implements kyc.Store.
func (s *KycStore) CreateSession(ctx context.Context, sess kyc.Session) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO kyc_sessions (id, user_id, document_type, country_code) VALUES ($1, $2, $3, $4)
	`, sess.ID, sess.UserID, string(sess.DocumentType), sess.CountryCode)
	if err != nil {
		return fmt.Errorf("postgres: create kyc session: %w", err)
	}
	return nil
}

// Session implements kyc.Store. A malformed ID is simply not found.
func (s *KycStore) Session(ctx context.Context, id string) (kyc.Session, error) {
	var sess kyc.Session
	var docType string
	err := s.pool.QueryRow(ctx, `
		SELECT id::text, user_id, document_type, country_code, created_at FROM kyc_sessions
		WHERE id::text = $1
	`, strings.ToLower(id)).Scan(&sess.ID, &sess.UserID, &docType, &sess.CountryCode, &sess.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return kyc.Session{}, kyc.ErrNotFound
	}
	if err != nil {
		return kyc.Session{}, fmt.Errorf("postgres: kyc session: %w", err)
	}
	sess.DocumentType = adapters.DocumentType(docType)
	return sess, nil
}

// Latest implements kyc.Store.
func (s *KycStore) Latest(ctx context.Context, userID string) (kyc.Transition, error) {
	var t kyc.Transition
	var from, to, review string
	var eventKey *string
	err := s.pool.QueryRow(ctx, `
		SELECT user_id, seq, from_state, to_state, source, review_status, reject_labels, event_key, simulated, created_at
		FROM kyc_transitions WHERE user_id = $1 ORDER BY seq DESC LIMIT 1
	`, userID).Scan(&t.UserID, &t.Seq, &from, &to, &t.Source, &review, &t.RejectLabels, &eventKey, &t.Simulated, &t.At)
	if errors.Is(err, pgx.ErrNoRows) {
		return kyc.Transition{}, kyc.ErrNotFound
	}
	if err != nil {
		return kyc.Transition{}, fmt.Errorf("postgres: latest kyc transition: %w", err)
	}
	t.From, t.To, t.Review = kyc.State(from), kyc.State(to), adapters.ReviewStatus(review)
	if eventKey != nil {
		t.EventKey = *eventKey
	}
	return t, nil
}

// History returns a user's transitions, oldest first (operators, tests).
func (s *KycStore) History(ctx context.Context, userID string) ([]kyc.Transition, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT seq, from_state, to_state, source, review_status, event_key, simulated, created_at
		FROM kyc_transitions WHERE user_id = $1 ORDER BY seq
	`, userID)
	if err != nil {
		return nil, fmt.Errorf("postgres: kyc history: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (kyc.Transition, error) {
		t := kyc.Transition{UserID: userID}
		var from, to, review string
		var eventKey *string
		err := row.Scan(&t.Seq, &from, &to, &t.Source, &review, &eventKey, &t.Simulated, &t.At)
		t.From, t.To, t.Review = kyc.State(from), kyc.State(to), adapters.ReviewStatus(review)
		if eventKey != nil {
			t.EventKey = *eventKey
		}
		return t, err
	})
	if err != nil {
		return nil, fmt.Errorf("postgres: kyc history: %w", err)
	}
	return out, nil
}

// Append implements kyc.Store.
func (s *KycStore) Append(ctx context.Context, t kyc.Transition) error {
	var eventKey *string
	if t.EventKey != "" {
		eventKey = &t.EventKey
	}
	labels := t.RejectLabels
	if labels == nil {
		labels = []string{}
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO kyc_transitions (user_id, seq, from_state, to_state, source, review_status, reject_labels, event_key, simulated, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
	`, t.UserID, t.Seq, string(t.From), string(t.To), t.Source, string(t.Review), labels, eventKey, t.Simulated, t.At)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" { // unique_violation
		if pgErr.ConstraintName == "kyc_transitions_pkey" {
			return kyc.ErrConflict
		}
		return kyc.ErrDuplicateEvent
	}
	if err != nil {
		return fmt.Errorf("postgres: append kyc transition: %w", err)
	}
	return nil
}

// SaveIdentity implements kyc.Store.
func (s *KycStore) SaveIdentity(ctx context.Context, id kyc.SealedIdentity) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO kyc_identities (session_id, user_id, sealed) VALUES ($1, $2, $3)
	`, id.SessionID, id.UserID, id.Sealed)
	if err != nil {
		return fmt.Errorf("postgres: save kyc identity: %w", err)
	}
	return nil
}

// FirstIdentity implements kyc.Store: the oldest, declared when the applicant was created.
func (s *KycStore) FirstIdentity(ctx context.Context, userID string) (kyc.SealedIdentity, error) {
	var id kyc.SealedIdentity
	err := s.pool.QueryRow(ctx, `
		SELECT session_id::text, user_id, sealed, created_at FROM kyc_identities
		WHERE user_id = $1 ORDER BY created_at, session_id LIMIT 1
	`, userID).Scan(&id.SessionID, &id.UserID, &id.Sealed, &id.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return kyc.SealedIdentity{}, kyc.ErrNotFound
	}
	if err != nil {
		return kyc.SealedIdentity{}, fmt.Errorf("postgres: first kyc identity: %w", err)
	}
	return id, nil
}
