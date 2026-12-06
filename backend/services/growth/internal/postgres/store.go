package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/services/growth/internal/referral"
)

// Store implements referral.Store.
type Store struct{ Pool *pgxpool.Pool }

var _ referral.Store = (*Store)(nil)

const refCols = `id, referrer_id, referee_id, code, status, reason, created_at`

func scanRef(row pgx.Row) (referral.Referral, error) {
	var r referral.Referral
	var st string
	err := row.Scan(&r.ID, &r.ReferrerID, &r.RefereeID, &r.Code, &st, &r.Reason, &r.CreatedAt)
	r.Status = referral.Status(st)
	return r, err
}

// CodeOf implements referral.Store.
func (s *Store) CodeOf(ctx context.Context, user string) (string, bool, error) {
	var c string
	err := s.Pool.QueryRow(ctx, `SELECT code FROM referral_codes WHERE user_id=$1`, user).Scan(&c)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	return c, err == nil, err
}

// CreateCode implements referral.Store.
func (s *Store) CreateCode(ctx context.Context, user, code string) error {
	_, err := s.Pool.Exec(ctx, `INSERT INTO referral_codes (user_id, code) VALUES ($1,$2)`, user, code)
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" {
		return referral.ErrCodeTaken
	}
	return err
}

// OwnerOf implements referral.Store.
func (s *Store) OwnerOf(ctx context.Context, code string) (string, bool, error) {
	var u string
	err := s.Pool.QueryRow(ctx, `SELECT user_id FROM referral_codes WHERE code=$1`, code).Scan(&u)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	return u, err == nil, err
}

// CreateReferral implements referral.Store.
func (s *Store) CreateReferral(ctx context.Context, r referral.Referral) (referral.Referral, bool, error) {
	tag, err := s.Pool.Exec(ctx, `INSERT INTO referrals (id, referrer_id, referee_id, code, status) VALUES ($1,$2,$3,$4,'PENDING')
		ON CONFLICT (referee_id) DO NOTHING`, r.ID, r.ReferrerID, r.RefereeID, r.Code)
	if err != nil {
		return referral.Referral{}, false, err
	}
	got, err := scanRef(s.Pool.QueryRow(ctx, `SELECT `+refCols+` FROM referrals WHERE referee_id=$1`, r.RefereeID))
	return got, tag.RowsAffected() == 1, err
}

// ReferralOf implements referral.Store.
func (s *Store) ReferralOf(ctx context.Context, referee string) (referral.Referral, bool, error) {
	r, err := scanRef(s.Pool.QueryRow(ctx, `SELECT `+refCols+` FROM referrals WHERE referee_id=$1`, referee))
	if errors.Is(err, pgx.ErrNoRows) {
		return referral.Referral{}, false, nil
	}
	return r, err == nil, err
}

func (s *Store) list(ctx context.Context, q string, args ...any) ([]referral.Referral, error) {
	rows, err := s.Pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []referral.Referral
	for rows.Next() {
		r, err := scanRef(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ListByReferrer implements referral.Store.
func (s *Store) ListByReferrer(ctx context.Context, referrer string) ([]referral.Referral, error) {
	return s.list(ctx, `SELECT `+refCols+` FROM referrals WHERE referrer_id=$1 ORDER BY created_at DESC LIMIT 200`, referrer)
}

// Pending implements referral.Store.
func (s *Store) Pending(ctx context.Context, limit int) ([]referral.Referral, error) {
	return s.list(ctx, `SELECT `+refCols+` FROM referrals WHERE status='PENDING' ORDER BY created_at LIMIT $1`, limit)
}

// Settle implements referral.Store.
func (s *Store) Settle(ctx context.Context, id string, to referral.Status, reason string) (bool, error) {
	tag, err := s.Pool.Exec(ctx, `UPDATE referrals SET status=$2, reason=$3, settled_at=now() WHERE id=$1 AND status='PENDING'`, id, string(to), reason)
	return tag.RowsAffected() == 1, err
}

// CountRewarded implements referral.Store.
func (s *Store) CountRewarded(ctx context.Context, referrer string) (int, error) {
	var n int
	err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM referrals WHERE referrer_id=$1 AND status='REWARDED'`, referrer).Scan(&n)
	return n, err
}

// RecordRewards implements referral.Store; a repeat does nothing.
func (s *Store) RecordRewards(ctx context.Context, r referral.Referral, amount int64) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for _, p := range []struct{ party, user string }{{"REFERRER", r.ReferrerID}, {"REFEREE", r.RefereeID}} {
		if _, err := tx.Exec(ctx, `INSERT INTO rewards (referral_id, party, user_id, amount_minor, currency) VALUES ($1,$2,$3,$4,$5)
			ON CONFLICT DO NOTHING`, r.ID, p.party, p.user, amount, referral.Currency); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// Earned implements referral.Store.
func (s *Store) Earned(ctx context.Context, user string) (int64, error) {
	var n int64
	err := s.Pool.QueryRow(ctx, `SELECT COALESCE(sum(amount_minor),0) FROM rewards WHERE user_id=$1`, user).Scan(&n)
	return n, err
}
