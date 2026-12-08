package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/libs/piivault"
	"github.com/borderless/backend/services/notifications/internal/notify"
)

// Store is the Postgres implementation of notify.Store.
type Store struct {
	Pool     *pgxpool.Pool
	vault    *piivault.Vault
	blindKey []byte
}

var _ notify.Store = (*Store)(nil)

// NewSecureStore enables encrypted device-token storage and keyed equality
// lookups. A nil/legacy store is intentionally not usable for serving.
func NewSecureStore(pool *pgxpool.Pool, vault *piivault.Vault, blindKey []byte) (*Store, error) {
	if vault == nil || len(blindKey) < 32 {
		return nil, errors.New("postgres: pii vault and a 32-byte blind-index key are required")
	}
	return &Store{Pool: pool, vault: vault, blindKey: append([]byte(nil), blindKey...)}, nil
}

func (s *Store) secure() error {
	if s.vault == nil || len(s.blindKey) < 32 {
		return errors.New("postgres: secure device-token storage is not configured")
	}
	return nil
}

func deliverySubject(userID string) string { return "delivery_params:" + userID }

// staleClaim is how long a delivery may stay claimed before a repeat of the
// event is allowed to take it over (the process that claimed it died).
const staleClaim = "5 minutes"

// Preferences implements notify.Store.
func (s *Store) Preferences(ctx context.Context, userID string) (notify.Preferences, error) {
	var p notify.Preferences
	var locale string
	err := s.Pool.QueryRow(ctx, `
		SELECT locale, push_enabled, quiet_start_minutes, quiet_end_minutes, utc_offset_minutes FROM preferences WHERE user_id = $1
	`, userID).Scan(&locale, &p.PushEnabled, &p.QuietStart, &p.QuietEnd, &p.UTCOffset)
	if errors.Is(err, pgx.ErrNoRows) {
		return notify.DefaultPreferences(), nil
	}
	if err != nil {
		return notify.Preferences{}, fmt.Errorf("postgres: preferences: %w", err)
	}
	p.Locale = notify.Locale(locale)
	return p, nil
}

// SetPreferences implements notify.Store.
func (s *Store) SetPreferences(ctx context.Context, userID string, p notify.Preferences) error {
	_, err := s.Pool.Exec(ctx, `
		INSERT INTO preferences (user_id, locale, push_enabled, quiet_start_minutes, quiet_end_minutes, utc_offset_minutes)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (user_id) DO UPDATE SET locale = $2, push_enabled = $3, quiet_start_minutes = $4,
			quiet_end_minutes = $5, utc_offset_minutes = $6, updated_at = now()
	`, userID, string(p.Locale), p.PushEnabled, p.QuietStart, p.QuietEnd, p.UTCOffset)
	if err != nil {
		return fmt.Errorf("postgres: set preferences: %w", err)
	}
	return nil
}

// Devices implements notify.Store.
func (s *Store) Devices(ctx context.Context, userID string) ([]notify.Device, error) {
	if err := s.secure(); err != nil {
		return nil, err
	}
	rows, err := s.Pool.Query(ctx, `
		SELECT id, user_id, platform, token, token_ciphertext FROM devices WHERE user_id = $1 AND removed_at IS NULL ORDER BY created_at
	`, userID)
	if err != nil {
		return nil, fmt.Errorf("postgres: devices: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (notify.Device, error) {
		var d notify.Device
		var platform string
		var legacy *string
		var ciphertext []byte
		err := row.Scan(&d.ID, &d.UserID, &platform, &legacy, &ciphertext)
		d.Platform = notify.Platform(platform)
		if err == nil && len(ciphertext) > 0 {
			plain, openErr := s.vault.Open(ctx, d.ID, "device_token", ciphertext)
			if openErr != nil {
				return d, fmt.Errorf("postgres: open device token %s: %w", d.ID, openErr)
			}
			d.Token = string(plain)
		} else if err == nil && legacy != nil {
			return d, errors.New("postgres: legacy plaintext device token remains")
		}
		return d, err
	})
}

// AddDevice implements notify.Store: the token moves to this person.
func (s *Store) AddDevice(ctx context.Context, d notify.Device) error {
	if err := s.secure(); err != nil {
		return err
	}
	id := uuid.NewString()
	sealed, err := s.vault.Seal(ctx, id, "device_token", []byte(d.Token))
	if err != nil {
		return fmt.Errorf("postgres: seal device token: %w", err)
	}
	index := piivault.BlindIndex(s.blindKey, "notifications.device_token", d.Token)
	inserted := false
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
			UPDATE devices SET removed_at = now()
			WHERE token_index = $1 AND user_id <> $2 AND removed_at IS NULL
		`, index, d.UserID); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `
			INSERT INTO devices (id, user_id, platform, token, token_ciphertext, token_index)
			VALUES ($1, $2, $3, NULL, $4, $5)
			ON CONFLICT (token_index) WHERE removed_at IS NULL AND token_index IS NOT NULL DO NOTHING
		`, id, d.UserID, string(d.Platform), sealed, index)
		inserted = tag.RowsAffected() == 1
		return err
	})
	if err != nil {
		// Seal created a subject key before the row transaction. Preserve the
		// one-way vault invariant while preventing an orphaned live key.
		_ = s.vault.Shred(ctx, id, "device registration transaction failed")
		return fmt.Errorf("postgres: add device: %w", err)
	}
	if !inserted {
		if err := s.vault.Shred(ctx, id, "duplicate device registration"); err != nil {
			return fmt.Errorf("postgres: discard duplicate device key: %w", err)
		}
	}
	return nil
}

// RemoveDevice implements notify.Store.
func (s *Store) RemoveDevice(ctx context.Context, userID, token string) error {
	if err := s.secure(); err != nil {
		return err
	}
	index := piivault.BlindIndex(s.blindKey, "notifications.device_token", token)
	if _, err := s.Pool.Exec(ctx, `UPDATE devices SET removed_at = now() WHERE user_id = $1 AND token_index = $2 AND removed_at IS NULL`, userID, index); err != nil {
		return fmt.Errorf("postgres: remove device: %w", err)
	}
	return nil
}

// RemoveToken implements notify.Store.
func (s *Store) RemoveToken(ctx context.Context, token string) error {
	if err := s.secure(); err != nil {
		return err
	}
	index := piivault.BlindIndex(s.blindKey, "notifications.device_token", token)
	if _, err := s.Pool.Exec(ctx, `UPDATE devices SET removed_at = now() WHERE token_index = $1 AND removed_at IS NULL`, index); err != nil {
		return fmt.Errorf("postgres: remove token: %w", err)
	}
	return nil
}

// BackfillPII seals legacy plaintext device tokens. It is explicit and
// idempotent; normal startup refuses to serve until VerifyPII passes.
func (s *Store) BackfillPII(ctx context.Context) error {
	if err := s.secure(); err != nil {
		return err
	}
	rows, err := s.Pool.Query(ctx, `SELECT id::text, token FROM devices WHERE token IS NOT NULL`)
	if err != nil {
		return fmt.Errorf("postgres: list legacy device tokens: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, token string
		if err := rows.Scan(&id, &token); err != nil {
			return err
		}
		sealed, err := s.vault.Seal(ctx, id, "device_token", []byte(token))
		if err != nil {
			return fmt.Errorf("postgres: seal legacy device %s: %w", id, err)
		}
		index := piivault.BlindIndex(s.blindKey, "notifications.device_token", token)
		if _, err := s.Pool.Exec(ctx, `
			UPDATE devices SET token = NULL, token_ciphertext = $2, token_index = $3
			WHERE id = $1 AND token IS NOT NULL`, id, sealed, index); err != nil {
			return fmt.Errorf("postgres: backfill device %s: %w", id, err)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	deliveryRows, err := s.Pool.Query(ctx, `SELECT event_id, user_id, params FROM deliveries WHERE params IS NOT NULL`)
	if err != nil {
		return fmt.Errorf("postgres: list legacy delivery params: %w", err)
	}
	defer deliveryRows.Close()
	for deliveryRows.Next() {
		var eventID, userID string
		var params []byte
		if err := deliveryRows.Scan(&eventID, &userID, &params); err != nil {
			return err
		}
		sealed, err := s.vault.Seal(ctx, deliverySubject(userID), "delivery_params", params)
		if err != nil {
			return fmt.Errorf("postgres: seal legacy delivery %s: %w", eventID, err)
		}
		if _, err := s.Pool.Exec(ctx, `
			UPDATE deliveries SET params = NULL, params_ciphertext = $3
			WHERE event_id = $1 AND user_id = $2 AND params IS NOT NULL`, eventID, userID, sealed); err != nil {
			return fmt.Errorf("postgres: backfill delivery %s: %w", eventID, err)
		}
	}
	return deliveryRows.Err()
}

// VerifyPII fails while any plaintext token remains.
func (s *Store) VerifyPII(ctx context.Context) error {
	var count int
	if err := s.Pool.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM devices WHERE token IS NOT NULL) +
		       (SELECT count(*) FROM deliveries WHERE params IS NOT NULL)`).Scan(&count); err != nil {
		return fmt.Errorf("postgres: verify legacy device tokens: %w", err)
	}
	if count != 0 {
		return fmt.Errorf("postgres: legacy plaintext notification data remain: %d", count)
	}
	return nil
}

// ShredPII destroys every device-token key belonging to a user. Device rows
// remain for delivery history and are permanently unreadable after shredding.
func (s *Store) ShredPII(ctx context.Context, userID, reason string) error {
	if err := s.secure(); err != nil {
		return err
	}
	if userID == "" || reason == "" {
		return errors.New("postgres: PII shredding requires a user and reason")
	}
	rows, err := s.Pool.Query(ctx, `SELECT id::text FROM devices WHERE user_id = $1`, userID)
	if err != nil {
		return fmt.Errorf("postgres: list device PII subjects: %w", err)
	}
	ids, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (string, error) {
		var id string
		return id, row.Scan(&id)
	})
	if err != nil {
		return fmt.Errorf("postgres: collect device PII subjects: %w", err)
	}
	for _, id := range ids {
		if err := s.vault.Shred(ctx, id, reason); err != nil {
			return fmt.Errorf("postgres: shred device %s: %w", id, err)
		}
	}
	if err := s.vault.Shred(ctx, deliverySubject(userID), reason); err != nil {
		return fmt.Errorf("postgres: shred delivery params: %w", err)
	}
	return nil
}

// Begin implements notify.Store.
func (s *Store) Begin(ctx context.Context, d notify.Delivery) (notify.Delivery, bool, error) {
	if err := s.secure(); err != nil {
		return notify.Delivery{}, false, err
	}
	params, err := json.Marshal(d.Params)
	if err != nil {
		return notify.Delivery{}, false, err
	}
	sealed, err := s.vault.Seal(ctx, deliverySubject(d.UserID), "delivery_params", params)
	if err != nil {
		return notify.Delivery{}, false, fmt.Errorf("postgres: seal delivery params: %w", err)
	}
	tag, err := s.Pool.Exec(ctx, `
		INSERT INTO deliveries (event_id, user_id, kind, params, params_ciphertext, status) VALUES ($1, $2, $3, NULL, $4, 'CLAIMED')
		ON CONFLICT (event_id, user_id) DO NOTHING
	`, d.EventID, d.UserID, string(d.Kind), sealed)
	if err != nil {
		return notify.Delivery{}, false, fmt.Errorf("postgres: begin delivery: %w", err)
	}
	if tag.RowsAffected() == 1 {
		return d, false, nil
	}
	// It exists. A failed one, or one whose claimer died, is taken over.
	tag, err = s.Pool.Exec(ctx, `
		UPDATE deliveries SET status = 'CLAIMED', updated_at = now()
		WHERE event_id = $1 AND user_id = $2
		  AND (status = 'FAILED' OR (status = 'CLAIMED' AND updated_at < now() - interval '`+staleClaim+`'))
	`, d.EventID, d.UserID)
	if err != nil {
		return notify.Delivery{}, false, fmt.Errorf("postgres: retake delivery: %w", err)
	}
	if tag.RowsAffected() == 1 {
		return d, false, nil
	}
	var status string
	if err := s.Pool.QueryRow(ctx, `SELECT status FROM deliveries WHERE event_id = $1 AND user_id = $2`, d.EventID, d.UserID).Scan(&status); err != nil {
		return notify.Delivery{}, false, fmt.Errorf("postgres: read delivery: %w", err)
	}
	d.Status = notify.Status(status)
	return d, true, nil
}

// Finish implements notify.Store.
func (s *Store) Finish(ctx context.Context, eventID, userID string, st notify.Status, provider, detail string) error {
	if _, err := s.Pool.Exec(ctx, `
		UPDATE deliveries SET status = $3, provider = $4, detail = $5, updated_at = now() WHERE event_id = $1 AND user_id = $2
	`, eventID, userID, string(st), provider, detail); err != nil {
		return fmt.Errorf("postgres: finish delivery: %w", err)
	}
	return nil
}

// Defer implements notify.Store.
func (s *Store) Defer(ctx context.Context, eventID, userID string, at time.Time) error {
	if _, err := s.Pool.Exec(ctx, `
		UPDATE deliveries SET status = 'DEFERRED', deliver_at = $3, updated_at = now() WHERE event_id = $1 AND user_id = $2
	`, eventID, userID, at); err != nil {
		return fmt.Errorf("postgres: defer delivery: %w", err)
	}
	return nil
}

// ClaimDue implements notify.Store: each due delivery goes to one replica.
func (s *Store) ClaimDue(ctx context.Context, now time.Time, limit int) ([]notify.Delivery, error) {
	rows, err := s.Pool.Query(ctx, `
		UPDATE deliveries d SET status = 'CLAIMED', updated_at = now()
		WHERE (d.event_id, d.user_id) IN (
			SELECT event_id, user_id FROM deliveries WHERE status = 'DEFERRED' AND deliver_at <= $1
			ORDER BY deliver_at LIMIT $2 FOR UPDATE SKIP LOCKED)
		RETURNING d.event_id, d.user_id, d.kind, d.params, d.params_ciphertext
	`, now, limit)
	if err != nil {
		return nil, fmt.Errorf("postgres: claim due: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (notify.Delivery, error) {
		var d notify.Delivery
		var kind string
		var legacy []byte
		var ciphertext []byte
		if err := row.Scan(&d.EventID, &d.UserID, &kind, &legacy, &ciphertext); err != nil {
			return d, err
		}
		d.Kind = notify.Kind(kind)
		if len(ciphertext) == 0 {
			return d, errors.New("postgres: legacy plaintext delivery params remain")
		}
		params, err := s.vault.Open(ctx, deliverySubject(d.UserID), "delivery_params", ciphertext)
		if err != nil {
			return d, fmt.Errorf("postgres: open delivery params: %w", err)
		}
		return d, json.Unmarshal(params, &d.Params)
	})
}
