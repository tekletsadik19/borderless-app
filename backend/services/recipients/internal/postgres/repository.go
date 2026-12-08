package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/libs/piivault"
	"github.com/borderless/backend/services/recipients/internal/recipients"
)

// Repository is the Postgres recipients.Store. Every query is scoped to
// the user, so one sender can never read or change another's recipients.
type Repository struct {
	pool     *pgxpool.Pool
	now      func() time.Time
	vault    *piivault.Vault
	blindKey []byte
}

// NewRepository returns a Repository on pool.
func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool, now: time.Now}
}

// NewSecureRepository enables encrypted PII fields and keyed equality
// indexes. NewRepository remains available for legacy migration fixtures.
func NewSecureRepository(pool *pgxpool.Pool, vault *piivault.Vault, blindKey []byte) (*Repository, error) {
	if vault == nil || len(blindKey) < 32 {
		return nil, errors.New("postgres: pii vault and a 32-byte blind-index key are required")
	}
	return &Repository{pool: pool, now: time.Now, vault: vault, blindKey: append([]byte(nil), blindKey...)}, nil
}

// BackfillPII seals legacy plaintext recipient fields. It is explicit and
// idempotent so operators can run it with migration credentials, verify that
// no legacy rows remain, and only then remove compatibility columns.
func (r *Repository) BackfillPII(ctx context.Context) error {
	if r.vault == nil {
		return errors.New("postgres: PII backfill requires secure storage")
	}
	rows, err := r.pool.Query(ctx, `SELECT id::text, account_reference, bank_code, display_name, resolved_name FROM recipients WHERE account_reference IS NOT NULL`)
	if err != nil {
		return fmt.Errorf("postgres: list legacy recipients: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, account, bank, display, resolved string
		if err := rows.Scan(&id, &account, &bank, &display, &resolved); err != nil {
			return err
		}
		values := []struct{ name, value string }{{"account_reference", account}, {"bank_code", bank}, {"display_name", display}, {"resolved_name", resolved}}
		sealed := make([][]byte, len(values))
		for i, field := range values {
			sealed[i], err = r.vault.Seal(ctx, id, field.name, []byte(field.value))
			if err != nil {
				return fmt.Errorf("postgres: seal legacy recipient %s: %w", id, err)
			}
		}
		accountIndex := piivault.BlindIndex(r.blindKey, "recipients.account_reference", account)
		bankIndex := piivault.BlindIndex(r.blindKey, "recipients.bank_code", bank)
		if _, err := r.pool.Exec(ctx, `UPDATE recipients SET account_reference = NULL, bank_code = NULL, display_name = NULL, resolved_name = NULL, account_reference_ciphertext = $2, bank_code_ciphertext = $3, display_name_ciphertext = $4, resolved_name_ciphertext = $5, account_index = $6, bank_index = $7 WHERE id = $1 AND account_reference IS NOT NULL`, id, sealed[0], sealed[1], sealed[2], sealed[3], accountIndex, bankIndex); err != nil {
			return fmt.Errorf("postgres: backfill recipient %s: %w", id, err)
		}
	}
	return rows.Err()
}

// VerifyPII fails unless no legacy plaintext recipient fields remain.
func (r *Repository) VerifyPII(ctx context.Context) error {
	var count int
	if err := r.pool.QueryRow(ctx, `SELECT count(*) FROM recipients WHERE account_reference IS NOT NULL OR bank_code IS NOT NULL OR display_name IS NOT NULL OR resolved_name IS NOT NULL`).Scan(&count); err != nil {
		return fmt.Errorf("postgres: verify legacy recipient fields: %w", err)
	}
	if count != 0 {
		return fmt.Errorf("postgres: recipient legacy plaintext rows remain: %d", count)
	}
	return nil
}

// ShredPII destroys every saved-recipient key belonging to a user. Recipient
// rows remain so transfer and audit references stay intact; their personal
// fields become unreadable. It is idempotent for retention retries.
func (r *Repository) ShredPII(ctx context.Context, userID, reason string) error {
	if r.vault == nil {
		return errors.New("postgres: PII shredding requires secure storage")
	}
	if userID == "" || reason == "" {
		return errors.New("postgres: PII shredding requires a user and reason")
	}
	rows, err := r.pool.Query(ctx, `SELECT id::text FROM recipients WHERE user_id = $1`, userID)
	if err != nil {
		return fmt.Errorf("postgres: list recipient PII subjects: %w", err)
	}
	ids, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (string, error) {
		var id string
		return id, row.Scan(&id)
	})
	if err != nil {
		return fmt.Errorf("postgres: collect recipient PII subjects: %w", err)
	}
	for _, id := range ids {
		if err := r.vault.Shred(ctx, id, reason); err != nil {
			return fmt.Errorf("postgres: shred recipient %s: %w", id, err)
		}
	}
	return nil
}

var _ recipients.Store = (*Repository)(nil)

const columns = `id::text, user_id, rail, account_reference, bank_code, display_name, resolved_name, created_at,
 account_reference_ciphertext, bank_code_ciphertext, display_name_ciphertext, resolved_name_ciphertext`

func (r *Repository) scan(ctx context.Context, row pgx.Row) (recipients.Recipient, error) {
	var out recipients.Recipient
	var rail string
	var account, bank, display, resolved *string
	var accountCipher, bankCipher, displayCipher, resolvedCipher []byte
	err := row.Scan(&out.ID, &out.UserID, &rail, &account, &bank, &display, &resolved, &out.CreatedAt,
		&accountCipher, &bankCipher, &displayCipher, &resolvedCipher)
	out.Rail = recipients.Rail(rail)
	if err != nil {
		return out, err
	}
	if r.vault != nil {
		fields := []struct {
			name string
			out  *string
			data []byte
		}{
			{"account_reference", &out.AccountRef, accountCipher},
			{"bank_code", &out.BankCode, bankCipher},
			{"display_name", &out.DisplayName, displayCipher},
			{"resolved_name", &out.ResolvedName, resolvedCipher},
		}
		for _, field := range fields {
			if len(field.data) == 0 {
				switch field.name {
				case "account_reference":
					if account != nil {
						*field.out = *account
					}
				case "bank_code":
					if bank != nil {
						*field.out = *bank
					}
				case "display_name":
					if display != nil {
						*field.out = *display
					}
				case "resolved_name":
					if resolved != nil {
						*field.out = *resolved
					}
				}
				continue
			}
			plain, openErr := r.vault.Open(ctx, out.ID, field.name, field.data)
			if openErr != nil {
				return recipients.Recipient{}, fmt.Errorf("postgres: open recipient %s: %w", field.name, openErr)
			}
			*field.out = string(plain)
		}
	} else {
		if account != nil {
			out.AccountRef = *account
		}
		if bank != nil {
			out.BankCode = *bank
		}
		if display != nil {
			out.DisplayName = *display
		}
		if resolved != nil {
			out.ResolvedName = *resolved
		}
	}
	return out, err
}

// Insert implements recipients.Store.
func (r *Repository) Insert(ctx context.Context, rec recipients.Recipient) error {
	var err error
	if r.vault == nil {
		_, err = r.pool.Exec(ctx,
			`INSERT INTO recipients (id, user_id, rail, account_reference, bank_code, display_name, resolved_name, created_at)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			rec.ID, rec.UserID, string(rec.Rail), rec.AccountRef, rec.BankCode, rec.DisplayName, rec.ResolvedName, rec.CreatedAt)
	} else {
		sealed := make([][]byte, 4)
		for i, field := range []struct{ name, value string }{{"account_reference", rec.AccountRef}, {"bank_code", rec.BankCode}, {"display_name", rec.DisplayName}, {"resolved_name", rec.ResolvedName}} {
			sealed[i], err = r.vault.Seal(ctx, rec.ID, field.name, []byte(field.value))
			if err != nil {
				break
			}
		}
		if err == nil {
			accountIndex := piivault.BlindIndex(r.blindKey, "recipients.account_reference", rec.AccountRef)
			bankIndex := piivault.BlindIndex(r.blindKey, "recipients.bank_code", rec.BankCode)
			_, err = r.pool.Exec(ctx,
				`INSERT INTO recipients (id, user_id, rail, account_reference_ciphertext, bank_code_ciphertext, display_name_ciphertext, resolved_name_ciphertext, account_index, bank_index, created_at)
				 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, rec.ID, rec.UserID, string(rec.Rail), sealed[0], sealed[1], sealed[2], sealed[3], accountIndex, bankIndex, rec.CreatedAt)
		}
	}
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
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (recipients.Recipient, error) { return r.scan(ctx, row) })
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
	rec, err := r.scan(ctx, r.pool.QueryRow(ctx,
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
	if r.vault != nil {
		sealed, sealErr := r.vault.Seal(ctx, id, "display_name", []byte(displayName))
		if sealErr != nil {
			return recipients.Recipient{}, fmt.Errorf("postgres: seal display name: %w", sealErr)
		}
		rec, err := r.scan(ctx, r.pool.QueryRow(ctx,
			`UPDATE recipients SET display_name = NULL, display_name_ciphertext = $3 WHERE user_id = $1 AND id = $2 AND removed_at IS NULL RETURNING `+columns,
			userID, id, sealed))
		if errors.Is(err, pgx.ErrNoRows) {
			return recipients.Recipient{}, recipients.ErrNotFound
		}
		if err != nil {
			return recipients.Recipient{}, fmt.Errorf("postgres: rename recipient: %w", err)
		}
		return rec, nil
	}
	rec, err := r.scan(ctx, r.pool.QueryRow(ctx,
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
