package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/services/billpay/internal/billpay"
)

// Store implements billpay.Store.
type Store struct{ Pool *pgxpool.Pool }

var _ billpay.Store = (*Store)(nil)

const cols = `id, user_id, idempotency_key, biller_id, reference, confirmed_name, amount_etb, pay_eur, fee_eur, rate,
	stage, failure_reason, biller_txn, voucher_code, created_at`

func scan(row pgx.Row) (billpay.Payment, error) {
	var p billpay.Payment
	var st string
	err := row.Scan(&p.ID, &p.UserID, &p.Key, &p.BillerID, &p.Reference, &p.ConfirmedName, &p.AmountETB, &p.PayEUR, &p.FeeEUR, &p.Rate,
		&st, &p.FailureReason, &p.BillerTxn, &p.VoucherCode, &p.CreatedAt)
	p.Stage = billpay.Stage(st)
	return p, err
}

// Insert implements billpay.Store.
func (s *Store) Insert(ctx context.Context, p billpay.Payment) (billpay.Payment, bool, error) {
	tag, err := s.Pool.Exec(ctx, `
		INSERT INTO bill_payments (id, user_id, idempotency_key, biller_id, reference, confirmed_name, amount_etb, pay_eur, fee_eur, rate, stage)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,'PENDING') ON CONFLICT (user_id, idempotency_key) DO NOTHING`,
		p.ID, p.UserID, p.Key, p.BillerID, p.Reference, p.ConfirmedName, p.AmountETB, p.PayEUR, p.FeeEUR, p.Rate)
	if err != nil {
		return billpay.Payment{}, false, err
	}
	got, err := scan(s.Pool.QueryRow(ctx, `SELECT `+cols+` FROM bill_payments WHERE user_id=$1 AND idempotency_key=$2`, p.UserID, p.Key))
	return got, tag.RowsAffected() == 1, err
}

// Get implements billpay.Store.
func (s *Store) Get(ctx context.Context, user, id string) (billpay.Payment, error) {
	p, err := scan(s.Pool.QueryRow(ctx, `SELECT `+cols+` FROM bill_payments WHERE id=$1 AND user_id=$2`, id, user))
	if errors.Is(err, pgx.ErrNoRows) {
		return billpay.Payment{}, billpay.ErrNotFound
	}
	return p, err
}

// Reload implements billpay.Store.
func (s *Store) Reload(ctx context.Context, id string) (billpay.Payment, error) {
	return scan(s.Pool.QueryRow(ctx, `SELECT `+cols+` FROM bill_payments WHERE id=$1`, id))
}

// List implements billpay.Store.
func (s *Store) List(ctx context.Context, user string, limit int) ([]billpay.Payment, error) {
	rows, err := s.Pool.Query(ctx, `SELECT `+cols+` FROM bill_payments WHERE user_id=$1 ORDER BY created_at DESC LIMIT $2`, user, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []billpay.Payment
	for rows.Next() {
		p, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Advance implements billpay.Store.
func (s *Store) Advance(ctx context.Context, id string, from, to billpay.Stage, u billpay.Update) (bool, error) {
	tag, err := s.Pool.Exec(ctx, `
		UPDATE bill_payments SET stage=$3, updated_at=now(), claimed_until=NULL,
			failure_reason = CASE WHEN $4 <> '' THEN $4 ELSE failure_reason END,
			biller_txn     = CASE WHEN $5 <> '' THEN $5 ELSE biller_txn END,
			voucher_code   = CASE WHEN $6 <> '' THEN $6 ELSE voucher_code END
		WHERE id=$1 AND stage=$2`, id, string(from), string(to), u.FailureReason, u.BillerTxn, u.VoucherCode)
	return tag.RowsAffected() == 1, err
}

// ClaimOpen implements billpay.Store.
func (s *Store) ClaimOpen(ctx context.Context, age, lease time.Duration, limit int) ([]billpay.Payment, error) {
	rows, err := s.Pool.Query(ctx, `
		UPDATE bill_payments SET claimed_until = now() + make_interval(secs => $2)
		WHERE id IN (
			SELECT id FROM bill_payments
			WHERE stage IN ('PENDING','HELD','BILLED') AND created_at <= now() - make_interval(secs => $1)
			  AND (claimed_until IS NULL OR claimed_until <= now())
			ORDER BY created_at LIMIT $3 FOR UPDATE SKIP LOCKED)
		RETURNING `+cols, age.Seconds(), lease.Seconds(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []billpay.Payment
	for rows.Next() {
		p, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
