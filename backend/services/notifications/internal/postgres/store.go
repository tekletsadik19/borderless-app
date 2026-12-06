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

	"github.com/borderless/backend/services/notifications/internal/notify"
)

// Store is the Postgres implementation of notify.Store.
type Store struct{ Pool *pgxpool.Pool }

var _ notify.Store = (*Store)(nil)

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
	rows, err := s.Pool.Query(ctx, `
		SELECT id, user_id, platform, token FROM devices WHERE user_id = $1 AND removed_at IS NULL ORDER BY created_at
	`, userID)
	if err != nil {
		return nil, fmt.Errorf("postgres: devices: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (notify.Device, error) {
		var d notify.Device
		var platform string
		err := row.Scan(&d.ID, &d.UserID, &platform, &d.Token)
		d.Platform = notify.Platform(platform)
		return d, err
	})
}

// AddDevice implements notify.Store: the token moves to this person.
func (s *Store) AddDevice(ctx context.Context, d notify.Device) error {
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
			UPDATE devices SET removed_at = now() WHERE token = $1 AND user_id <> $2 AND removed_at IS NULL
		`, d.Token, d.UserID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO devices (id, user_id, platform, token) VALUES ($1, $2, $3, $4)
			ON CONFLICT (token) WHERE removed_at IS NULL DO NOTHING
		`, uuid.NewString(), d.UserID, string(d.Platform), d.Token)
		return err
	})
	if err != nil {
		return fmt.Errorf("postgres: add device: %w", err)
	}
	return nil
}

// RemoveDevice implements notify.Store.
func (s *Store) RemoveDevice(ctx context.Context, userID, token string) error {
	if _, err := s.Pool.Exec(ctx, `UPDATE devices SET removed_at = now() WHERE user_id = $1 AND token = $2 AND removed_at IS NULL`, userID, token); err != nil {
		return fmt.Errorf("postgres: remove device: %w", err)
	}
	return nil
}

// RemoveToken implements notify.Store.
func (s *Store) RemoveToken(ctx context.Context, token string) error {
	if _, err := s.Pool.Exec(ctx, `UPDATE devices SET removed_at = now() WHERE token = $1 AND removed_at IS NULL`, token); err != nil {
		return fmt.Errorf("postgres: remove token: %w", err)
	}
	return nil
}

// Begin implements notify.Store.
func (s *Store) Begin(ctx context.Context, d notify.Delivery) (notify.Delivery, bool, error) {
	params, err := json.Marshal(d.Params)
	if err != nil {
		return notify.Delivery{}, false, err
	}
	tag, err := s.Pool.Exec(ctx, `
		INSERT INTO deliveries (event_id, user_id, kind, params, status) VALUES ($1, $2, $3, $4, 'CLAIMED')
		ON CONFLICT (event_id, user_id) DO NOTHING
	`, d.EventID, d.UserID, string(d.Kind), params)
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
		RETURNING d.event_id, d.user_id, d.kind, d.params
	`, now, limit)
	if err != nil {
		return nil, fmt.Errorf("postgres: claim due: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (notify.Delivery, error) {
		var d notify.Delivery
		var kind string
		var params []byte
		if err := row.Scan(&d.EventID, &d.UserID, &kind, &params); err != nil {
			return d, err
		}
		d.Kind = notify.Kind(kind)
		return d, json.Unmarshal(params, &d.Params)
	})
}
