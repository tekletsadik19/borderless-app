package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/services/recipients/internal/recipients"
)

// Repository is the Postgres recipients.Store. Every query is scoped to
// the user, so one sender can never read or change another's recipients.
type Repository struct {
	pool *pgxpool.Pool
	now  func() time.Time
}

// NewRepository returns a Repository on pool.
func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool, now: time.Now}
}

var _ recipients.Store = (*Repository)(nil)

const columns = `id::text, user_id, rail, account_reference, bank_code, display_name, resolved_name, created_at`

func scan(row pgx.Row) (recipients.Recipient, error) {
	var r recipients.Recipient
	var rail string
	err := row.Scan(&r.ID, &r.UserID, &rail, &r.AccountRef, &r.BankCode, &r.DisplayName, &r.ResolvedName, &r.CreatedAt)
	r.Rail = recipients.Rail(rail)
	return r, err
}

// Insert implements recipients.Store.
func (r *Repository) Insert(ctx context.Context, rec recipients.Recipient) error {
	_, err := r.pool.Exec(ctx,
		`INSERT INTO recipients (id, user_id, rail, account_reference, bank_code, display_name, resolved_name, created_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		rec.ID, rec.UserID, string(rec.Rail), rec.AccountRef, rec.BankCode, rec.DisplayName, rec.ResolvedName, rec.CreatedAt)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return recipients.ErrDuplicate
	}
	if err != nil {
		return fmt.Errorf("postgres: insert recipient: %w", err)
	}
	return nil
}

// List implements recipients.Store.
func (r *Repository) List(ctx context.Context, userID string) ([]recipients.Recipient, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT `+columns+` FROM recipients WHERE user_id = $1 AND removed_at IS NULL ORDER BY created_at, id`, userID)
	if err != nil {
		return nil, fmt.Errorf("postgres: list recipients: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (recipients.Recipient, error) { return scan(row) })
	if err != nil {
		return nil, fmt.Errorf("postgres: list recipients: %w", err)
	}
	return out, nil
}

// Get implements recipients.Store.
func (r *Repository) Get(ctx context.Context, userID, id string) (recipients.Recipient, error) {
	if !validUUID(id) {
		return recipients.Recipient{}, recipients.ErrNotFound
	}
	rec, err := scan(r.pool.QueryRow(ctx,
		`SELECT `+columns+` FROM recipients WHERE user_id = $1 AND id = $2 AND removed_at IS NULL`, userID, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return recipients.Recipient{}, recipients.ErrNotFound
	}
	return rec, err
}

// Rename implements recipients.Store.
func (r *Repository) Rename(ctx context.Context, userID, id, displayName string) (recipients.Recipient, error) {
	if !validUUID(id) {
		return recipients.Recipient{}, recipients.ErrNotFound
	}
	rec, err := scan(r.pool.QueryRow(ctx,
		`UPDATE recipients SET display_name = $3 WHERE user_id = $1 AND id = $2 AND removed_at IS NULL RETURNING `+columns,
		userID, id, displayName))
	if errors.Is(err, pgx.ErrNoRows) {
		return recipients.Recipient{}, recipients.ErrNotFound
	}
	if err != nil {
		return recipients.Recipient{}, fmt.Errorf("postgres: rename recipient: %w", err)
	}
	return rec, nil
}

// Remove implements recipients.Store.
func (r *Repository) Remove(ctx context.Context, userID, id string) error {
	if !validUUID(id) {
		return recipients.ErrNotFound
	}
	tag, err := r.pool.Exec(ctx,
		`UPDATE recipients SET removed_at = $3 WHERE user_id = $1 AND id = $2 AND removed_at IS NULL`, userID, id, r.now().UTC())
	if err != nil {
		return fmt.Errorf("postgres: remove recipient: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return recipients.ErrNotFound
	}
	return nil
}

// CountActive implements recipients.Store.
func (r *Repository) CountActive(ctx context.Context, userID string) (int, error) {
	var n int
	err := r.pool.QueryRow(ctx, `SELECT count(*) FROM recipients WHERE user_id = $1 AND removed_at IS NULL`, userID).Scan(&n)
	return n, err
}

// validUUID avoids a Postgres cast error for a malformed client-supplied
// ID; a malformed ID simply matches nothing.
func validUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, c := range s {
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if (c < '0' || c > '9') && (c < 'a' || c > 'f') && (c < 'A' || c > 'F') {
				return false
			}
		}
	}
	return true
}
