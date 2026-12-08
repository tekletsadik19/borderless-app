package postgres

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/libs/piivault"
	"github.com/borderless/backend/services/identity-auth/internal/auth"
)

// Store implements auth.Store. Every security-relevant transition
// (spend, rotate, lock, freeze) is one conditional statement or one
// transaction, never a read followed by a write.
type Store struct {
	pool     *pgxpool.Pool
	vault    *piivault.Vault
	blindKey []byte
}

var _ auth.Store = (*Store)(nil)

// NewStore wraps a pool.
func NewStore(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

// NewSecureStore enables encrypted identity identifiers and keyed lookups.
func NewSecureStore(pool *pgxpool.Pool, vault *piivault.Vault, blindKey []byte) (*Store, error) {
	if vault == nil || len(blindKey) < 32 {
		return nil, errors.New("postgres: pii vault and a 32-byte blind-index key are required")
	}
	return &Store{pool: pool, vault: vault, blindKey: append([]byte(nil), blindKey...)}, nil
}

// BackfillPII seals legacy identifier columns in place. It is intentionally
// explicit: operators run the service once with PII_BACKFILL=true using the
// migration/owner credentials, then verify zero legacy rows before removing
// the compatibility columns in a later migration. It is idempotent.
func (s *Store) BackfillPII(ctx context.Context) error {
	if s.vault == nil {
		return errors.New("postgres: PII backfill requires secure storage")
	}
	if err := s.backfillUsers(ctx); err != nil {
		return err
	}
	if err := s.backfillOTPs(ctx); err != nil {
		return err
	}
	return s.backfillPreAuth(ctx)
}

// ShredPII destroys every identity-auth key associated with a user. The
// append-only authentication rows remain for security and audit purposes, but
// their identifiers become unreadable. It is idempotent for retention retries.
func (s *Store) ShredPII(ctx context.Context, userID, reason string) error {
	if s.vault == nil {
		return errors.New("postgres: PII shredding requires secure storage")
	}
	if userID == "" || reason == "" {
		return errors.New("postgres: PII shredding requires a user and reason")
	}
	var index *string
	if err := s.pool.QueryRow(ctx, `SELECT identifier_index FROM users WHERE id = $1`, userID).Scan(&index); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return auth.ErrNotFound
		}
		return fmt.Errorf("postgres: read user PII index: %w", err)
	}
	if index != nil {
		rows, err := s.pool.Query(ctx, `
			SELECT id::text FROM otp_requests WHERE identifier_index = $1
			UNION ALL
			SELECT encode(token_hash, 'hex') FROM pre_auth_tokens WHERE identifier_index = $1`, *index)
		if err != nil {
			return fmt.Errorf("postgres: list identity PII subjects: %w", err)
		}
		ids, collectErr := pgx.CollectRows(rows, func(row pgx.CollectableRow) (string, error) {
			var id string
			return id, row.Scan(&id)
		})
		if collectErr != nil {
			return fmt.Errorf("postgres: collect identity PII subjects: %w", collectErr)
		}
		for _, id := range ids {
			if err := s.vault.Shred(ctx, id, reason); err != nil {
				return fmt.Errorf("postgres: shred identity subject %s: %w", id, err)
			}
		}
	}
	if err := s.vault.Shred(ctx, userID, reason); err != nil {
		return fmt.Errorf("postgres: shred user %s: %w", userID, err)
	}
	return nil
}

// VerifyPII fails unless every legacy identifier column is empty. It is the
// required gate before a future migration removes compatibility columns.
func (s *Store) VerifyPII(ctx context.Context) error {
	checks := []struct{ table, column string }{
		{"users", "identifier"}, {"otp_requests", "identifier"}, {"pre_auth_tokens", "identifier"},
	}
	for _, check := range checks {
		var count int
		if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM `+check.table+` WHERE `+check.column+` IS NOT NULL`).Scan(&count); err != nil {
			return fmt.Errorf("postgres: verify legacy %s.%s: %w", check.table, check.column, err)
		}
		if count != 0 {
			return fmt.Errorf("postgres: %s legacy plaintext rows remain: %d", check.table, count)
		}
	}
	return nil
}

func (s *Store) backfillUsers(ctx context.Context) error {
	rows, err := s.pool.Query(ctx, `SELECT id::text, identifier FROM users WHERE identifier IS NOT NULL`)
	if err != nil {
		return fmt.Errorf("postgres: list legacy users: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, identifier string
		if err := rows.Scan(&id, &identifier); err != nil {
			return err
		}
		sealed, err := s.vault.Seal(ctx, id, "identifier", []byte(identifier))
		if err != nil {
			return fmt.Errorf("postgres: seal legacy user %s: %w", id, err)
		}
		index := piivault.BlindIndex(s.blindKey, "identity-auth.user.identifier", identifier)
		if _, err := s.pool.Exec(ctx, `UPDATE users SET identifier = NULL, identifier_ciphertext = $2, identifier_index = $3 WHERE id = $1 AND identifier IS NOT NULL`, id, sealed, index); err != nil {
			return fmt.Errorf("postgres: backfill user %s: %w", id, err)
		}
	}
	return rows.Err()
}

func (s *Store) backfillOTPs(ctx context.Context) error {
	rows, err := s.pool.Query(ctx, `SELECT id::text, identifier FROM otp_requests WHERE identifier IS NOT NULL`)
	if err != nil {
		return fmt.Errorf("postgres: list legacy OTPs: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, identifier string
		if err := rows.Scan(&id, &identifier); err != nil {
			return err
		}
		sealed, err := s.vault.Seal(ctx, id, "identifier", []byte(identifier))
		if err != nil {
			return fmt.Errorf("postgres: seal legacy OTP %s: %w", id, err)
		}
		index := piivault.BlindIndex(s.blindKey, "identity-auth.user.identifier", identifier)
		if _, err := s.pool.Exec(ctx, `UPDATE otp_requests SET identifier = NULL, identifier_ciphertext = $2, identifier_index = $3 WHERE id = $1 AND identifier IS NOT NULL`, id, sealed, index); err != nil {
			return fmt.Errorf("postgres: backfill OTP %s: %w", id, err)
		}
	}
	return rows.Err()
}

func (s *Store) backfillPreAuth(ctx context.Context) error {
	rows, err := s.pool.Query(ctx, `SELECT encode(token_hash, 'hex'), token_hash, identifier FROM pre_auth_tokens WHERE identifier IS NOT NULL`)
	if err != nil {
		return fmt.Errorf("postgres: list legacy pre-auth tokens: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var subject string
		var tokenHash []byte
		var identifier string
		if err := rows.Scan(&subject, &tokenHash, &identifier); err != nil {
			return err
		}
		sealed, err := s.vault.Seal(ctx, subject, "identifier", []byte(identifier))
		if err != nil {
			return fmt.Errorf("postgres: seal legacy pre-auth %s: %w", subject, err)
		}
		index := piivault.BlindIndex(s.blindKey, "identity-auth.user.identifier", identifier)
		if _, err := s.pool.Exec(ctx, `UPDATE pre_auth_tokens SET identifier = NULL, identifier_ciphertext = $2, identifier_index = $3 WHERE token_hash = $1 AND identifier IS NOT NULL`, tokenHash, sealed, index); err != nil {
			return fmt.Errorf("postgres: backfill pre-auth %s: %w", subject, err)
		}
	}
	return rows.Err()
}

func (s *Store) withTx(ctx context.Context, fn func(pgx.Tx) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("postgres: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("postgres: commit: %w", err)
	}
	return nil
}

const otpCols = `id, identifier, identifier_ciphertext, identifier_index, code_hash, expires_at, attempts, consumed, created_at`

func (s *Store) scanOTP(ctx context.Context, row pgx.Row) (auth.OTPRequest, bool, error) {
	var r auth.OTPRequest
	var legacy *string
	var sealed []byte
	var index *string
	err := row.Scan(&r.ID, &legacy, &sealed, &index, &r.CodeHash, &r.ExpiresAt, &r.Attempts, &r.Consumed, &r.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.OTPRequest{}, false, nil
	}
	if err == nil && len(sealed) > 0 && s.vault != nil {
		plain, openErr := s.vault.Open(ctx, r.ID, "identifier", sealed)
		if openErr != nil {
			return auth.OTPRequest{}, false, fmt.Errorf("postgres: open OTP identifier: %w", openErr)
		}
		r.Identifier = string(plain)
	} else if err == nil && legacy != nil {
		r.Identifier = *legacy
	}
	return r, err == nil, err
}

// LatestOTPRequest returns the newest OTP request for an identifier.
func (s *Store) LatestOTPRequest(ctx context.Context, identifier string) (auth.OTPRequest, bool, error) {
	if s.vault == nil {
		return s.scanOTP(ctx, s.pool.QueryRow(ctx,
			`SELECT `+otpCols+` FROM otp_requests WHERE identifier = $1 ORDER BY created_at DESC LIMIT 1`, identifier))
	}
	index := piivault.BlindIndex(s.blindKey, "identity-auth.user.identifier", identifier)
	return s.scanOTP(ctx, s.pool.QueryRow(ctx,
		`SELECT `+otpCols+` FROM otp_requests WHERE (identifier_index = $1 OR identifier = $2) ORDER BY created_at DESC LIMIT 1`, index, identifier))
}

// CreateOTPRequest inserts an OTP request.
func (s *Store) CreateOTPRequest(ctx context.Context, r auth.OTPRequest) error {
	var err error
	if s.vault == nil {
		_, err = s.pool.Exec(ctx,
			`INSERT INTO otp_requests (id, identifier, code_hash, expires_at, attempts, consumed, created_at) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
			r.ID, r.Identifier, r.CodeHash, r.ExpiresAt, r.Attempts, r.Consumed, r.CreatedAt)
	} else {
		sealed, sealErr := s.vault.Seal(ctx, r.ID, "identifier", []byte(r.Identifier))
		if sealErr != nil {
			return fmt.Errorf("postgres: seal OTP identifier: %w", sealErr)
		}
		index := piivault.BlindIndex(s.blindKey, "identity-auth.user.identifier", r.Identifier)
		_, err = s.pool.Exec(ctx,
			`INSERT INTO otp_requests (id, identifier_ciphertext, identifier_index, code_hash, expires_at, attempts, consumed, created_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
			r.ID, sealed, index, r.CodeHash, r.ExpiresAt, r.Attempts, r.Consumed, r.CreatedAt)
	}
	return err
}

// GetOTPRequest fetches an OTP request by ID.
func (s *Store) GetOTPRequest(ctx context.Context, id string) (auth.OTPRequest, bool, error) {
	return s.scanOTP(ctx, s.pool.QueryRow(ctx, `SELECT `+otpCols+` FROM otp_requests WHERE id = $1`, id))
}

// RecordOTPFailure atomically increments and returns the attempt count.
func (s *Store) RecordOTPFailure(ctx context.Context, id string) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx,
		`UPDATE otp_requests SET attempts = attempts + 1 WHERE id = $1 RETURNING attempts`, id).Scan(&n)
	return n, err
}

// ConsumeOTPRequest marks an unexpired, unused request as used.
func (s *Store) ConsumeOTPRequest(ctx context.Context, id string, now time.Time) (bool, error) {
	tag, err := s.pool.Exec(ctx,
		`UPDATE otp_requests SET consumed = true WHERE id = $1 AND NOT consumed AND expires_at >= $2`, id, now)
	return tag.RowsAffected() == 1, err
}

// CreatePreAuth stores a pre-auth token hash.
func (s *Store) CreatePreAuth(ctx context.Context, p auth.PreAuth) error {
	if s.vault == nil {
		_, err := s.pool.Exec(ctx,
			`INSERT INTO pre_auth_tokens (token_hash, identifier, is_new_user, expires_at) VALUES ($1,$2,$3,$4)`,
			p.TokenHash, p.Identifier, p.IsNewUser, p.ExpiresAt)
		return err
	}
	sealed, err := s.vault.Seal(ctx, hex.EncodeToString(p.TokenHash), "identifier", []byte(p.Identifier))
	if err != nil {
		return fmt.Errorf("postgres: seal pre-auth identifier: %w", err)
	}
	index := piivault.BlindIndex(s.blindKey, "identity-auth.user.identifier", p.Identifier)
	_, err = s.pool.Exec(ctx,
		`INSERT INTO pre_auth_tokens (token_hash, identifier_ciphertext, identifier_index, is_new_user, expires_at) VALUES ($1,$2,$3,$4,$5)`,
		p.TokenHash, sealed, index, p.IsNewUser, p.ExpiresAt)
	return err
}

// GetPreAuth returns an unexpired, unspent pre-auth token.
func (s *Store) GetPreAuth(ctx context.Context, h []byte, now time.Time) (auth.PreAuth, bool, error) {
	p := auth.PreAuth{TokenHash: h}
	var legacy *string
	var sealed []byte
	err := s.pool.QueryRow(ctx,
		`SELECT identifier, identifier_ciphertext, is_new_user, expires_at FROM pre_auth_tokens
		 WHERE token_hash = $1 AND spent_at IS NULL AND expires_at >= $2`, h, now).
		Scan(&legacy, &sealed, &p.IsNewUser, &p.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.PreAuth{}, false, nil
	}
	if err == nil && len(sealed) > 0 && s.vault != nil {
		plain, openErr := s.vault.Open(ctx, hex.EncodeToString(h), "identifier", sealed)
		if openErr != nil {
			return auth.PreAuth{}, false, fmt.Errorf("postgres: open pre-auth identifier: %w", openErr)
		}
		p.Identifier = string(plain)
	} else if err == nil && legacy != nil {
		p.Identifier = *legacy
	}
	return p, err == nil, err
}

// SpendPreAuth atomically spends a pre-auth token exactly once.
func (s *Store) SpendPreAuth(ctx context.Context, h []byte, now time.Time) (bool, error) {
	tag, err := s.pool.Exec(ctx,
		`UPDATE pre_auth_tokens SET spent_at = $2 WHERE token_hash = $1 AND spent_at IS NULL AND expires_at >= $2`, h, now)
	return tag.RowsAffected() == 1, err
}

const userCols = `id, identifier, identifier_ciphertext, identifier_index, pin_hash, language, status, locked_until, pin_failures`

func (s *Store) scanUser(ctx context.Context, row pgx.Row) (auth.User, bool, error) {
	var u auth.User
	var legacy *string
	var sealed []byte
	var index *string
	err := row.Scan(&u.ID, &legacy, &sealed, &index, &u.PinHash, &u.Language, &u.Status, &u.LockedUntil, &u.PinFailures)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.User{}, false, nil
	}
	if err == nil && len(sealed) > 0 && s.vault != nil {
		plain, openErr := s.vault.Open(ctx, u.ID, "identifier", sealed)
		if openErr != nil {
			return auth.User{}, false, fmt.Errorf("postgres: open user identifier: %w", openErr)
		}
		u.Identifier = string(plain)
	} else if err == nil && legacy != nil {
		u.Identifier = *legacy
	}
	return u, err == nil, err
}

// UserByIdentifier looks a user up by phone/email.
func (s *Store) UserByIdentifier(ctx context.Context, identifier string) (auth.User, bool, error) {
	if s.vault == nil {
		return s.scanUser(ctx, s.pool.QueryRow(ctx, `SELECT `+userCols+` FROM users WHERE identifier = $1`, identifier))
	}
	index := piivault.BlindIndex(s.blindKey, "identity-auth.user.identifier", identifier)
	return s.scanUser(ctx, s.pool.QueryRow(ctx, `SELECT `+userCols+` FROM users WHERE identifier_index = $1 OR identifier = $2`, index, identifier))
}

// UserByID looks a user up by ID.
func (s *Store) UserByID(ctx context.Context, id string) (auth.User, bool, error) {
	return s.scanUser(ctx, s.pool.QueryRow(ctx, `SELECT `+userCols+` FROM users WHERE id = $1`, id))
}

// DeviceKeyInUse reports whether a device with this public key exists.
func (s *Store) DeviceKeyInUse(ctx context.Context, publicKey []byte) (bool, error) {
	var used bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM devices WHERE public_key = $1)`, publicKey).Scan(&used)
	return used, err
}

// CreateAccount persists user, device, session and refresh token atomically.
func (s *Store) CreateAccount(ctx context.Context, a auth.NewAccount) error {
	return s.withTx(ctx, func(tx pgx.Tx) error {
		var err error
		if s.vault == nil {
			_, err = tx.Exec(ctx,
				`INSERT INTO users (id, identifier, pin_hash, language, status) VALUES ($1,$2,$3,$4,$5)`,
				a.User.ID, a.User.Identifier, a.User.PinHash, a.User.Language, a.User.Status)
		} else {
			var sealed []byte
			sealed, err = s.vault.Seal(ctx, a.User.ID, "identifier", []byte(a.User.Identifier))
			if err == nil {
				index := piivault.BlindIndex(s.blindKey, "identity-auth.user.identifier", a.User.Identifier)
				_, err = tx.Exec(ctx,
					`INSERT INTO users (id, identifier_ciphertext, identifier_index, pin_hash, language, status) VALUES ($1,$2,$3,$4,$5,$6)`,
					a.User.ID, sealed, index, a.User.PinHash, a.User.Language, a.User.Status)
			}
		}
		if err != nil {
			return fmt.Errorf("postgres: insert user: %w", err)
		}
		d := a.Device
		if _, err := tx.Exec(ctx,
			`INSERT INTO devices (id, user_id, platform, display_name, public_key, last_seen_at) VALUES ($1,$2,$3,$4,$5,$6)`,
			d.ID, a.User.ID, d.Platform, d.DisplayName, []byte(d.PublicKey), d.LastSeenAt); err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "devices_public_key_key" {
				return auth.ErrDeviceAlreadyRegistered // lost a race with the pre-check
			}
			return fmt.Errorf("postgres: insert device: %w", err)
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO sessions (id, user_id, device_id) VALUES ($1,$2,$3)`,
			a.Session.ID, a.User.ID, d.ID); err != nil {
			return fmt.Errorf("postgres: insert session: %w", err)
		}
		return insertRefresh(ctx, tx, a.Refresh)
	})
}

// RecordPinFailure atomically counts a failure and locks on reaching max.
func (s *Store) RecordPinFailure(ctx context.Context, userID string, max int, lockFor time.Duration, now time.Time) (*time.Time, error) {
	var until *time.Time
	err := s.pool.QueryRow(ctx,
		`UPDATE users SET
		   pin_failures = CASE WHEN pin_failures + 1 >= $2 THEN 0 ELSE pin_failures + 1 END,
		   locked_until = CASE WHEN pin_failures + 1 >= $2 THEN $3::timestamptz ELSE locked_until END
		 WHERE id = $1 RETURNING CASE WHEN pin_failures = 0 THEN locked_until END`,
		userID, max, now.Add(lockFor)).Scan(&until)
	return until, err
}

// ResetPinFailures clears the failure counter and any lock.
func (s *Store) ResetPinFailures(ctx context.Context, userID string) error {
	_, err := s.pool.Exec(ctx, `UPDATE users SET pin_failures = 0, locked_until = NULL WHERE id = $1`, userID)
	return err
}

// ResetPin replaces the PIN hash and revokes every session, atomically.
func (s *Store) ResetPin(ctx context.Context, userID, pinHash string, now time.Time) error {
	return s.withTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx,
			`UPDATE users SET pin_hash = $2, pin_failures = 0, locked_until = NULL WHERE id = $1`, userID, pinHash); err != nil {
			return err
		}
		_, err := tx.Exec(ctx,
			`UPDATE sessions SET revoked_at = COALESCE(revoked_at, $2) WHERE user_id = $1`, userID, now)
		return err
	})
}

// UpdatePinHash replaces the PIN hash and revokes every session but one, atomically.
func (s *Store) UpdatePinHash(ctx context.Context, userID, pinHash, keepSessionID string, now time.Time) error {
	return s.withTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx,
			`UPDATE users SET pin_hash = $2, pin_failures = 0, locked_until = NULL WHERE id = $1`, userID, pinHash); err != nil {
			return err
		}
		_, err := tx.Exec(ctx,
			`UPDATE sessions SET revoked_at = COALESCE(revoked_at, $3) WHERE user_id = $1 AND id <> $2`, userID, keepSessionID, now)
		return err
	})
}

func insertRefresh(ctx context.Context, tx pgx.Tx, t auth.RefreshToken) error {
	_, err := tx.Exec(ctx,
		`INSERT INTO refresh_tokens (id, session_id, token_hash, expires_at) VALUES ($1,$2,$3,$4)`,
		t.ID, t.SessionID, t.TokenHash, t.ExpiresAt)
	if err != nil {
		return fmt.Errorf("postgres: insert refresh token: %w", err)
	}
	return nil
}

// CreateSession inserts a session and its first refresh token.
func (s *Store) CreateSession(ctx context.Context, sess auth.Session, first auth.RefreshToken) error {
	return s.withTx(ctx, func(tx pgx.Tx) error {
		var dev *string
		if sess.DeviceID != "" {
			dev = &sess.DeviceID
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO sessions (id, user_id, device_id) VALUES ($1,$2,$3)`, sess.ID, sess.UserID, dev); err != nil {
			return fmt.Errorf("postgres: insert session: %w", err)
		}
		return insertRefresh(ctx, tx, first)
	})
}

// GetSession fetches a session.
func (s *Store) GetSession(ctx context.Context, id string) (auth.Session, bool, error) {
	var sess auth.Session
	var dev *string
	err := s.pool.QueryRow(ctx, `SELECT id, user_id, device_id, revoked_at FROM sessions WHERE id = $1`, id).
		Scan(&sess.ID, &sess.UserID, &dev, &sess.RevokedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.Session{}, false, nil
	}
	if dev != nil {
		sess.DeviceID = *dev
	}
	return sess, err == nil, err
}

// RevokeSession revokes a session (idempotent).
func (s *Store) RevokeSession(ctx context.Context, id string, now time.Time) error {
	_, err := s.pool.Exec(ctx, `UPDATE sessions SET revoked_at = COALESCE(revoked_at, $2) WHERE id = $1`, id, now)
	return err
}

// GetRefreshToken fetches a refresh token by hash.
func (s *Store) GetRefreshToken(ctx context.Context, h []byte) (auth.RefreshToken, bool, error) {
	t := auth.RefreshToken{TokenHash: h}
	err := s.pool.QueryRow(ctx,
		`SELECT id, session_id, expires_at, rotated_at FROM refresh_tokens WHERE token_hash = $1`, h).
		Scan(&t.ID, &t.SessionID, &t.ExpiresAt, &t.RotatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.RefreshToken{}, false, nil
	}
	return t, err == nil, err
}

// RotateRefreshToken marks old rotated and inserts next; false on reuse.
func (s *Store) RotateRefreshToken(ctx context.Context, oldID string, next auth.RefreshToken, now time.Time) (bool, error) {
	ok := false
	err := s.withTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx,
			`UPDATE refresh_tokens SET rotated_at = $2 WHERE id = $1 AND rotated_at IS NULL`, oldID, now)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return nil
		}
		ok = true
		return insertRefresh(ctx, tx, next)
	})
	return ok && err == nil, err
}

const deviceCols = `id, user_id, platform, display_name, public_key, last_seen_at, revoked_at`

func scanDevice(row pgx.Row) (auth.Device, error) {
	var d auth.Device
	var pk []byte
	err := row.Scan(&d.ID, &d.UserID, &d.Platform, &d.DisplayName, &pk, &d.LastSeenAt, &d.RevokedAt)
	d.PublicKey = ed25519.PublicKey(pk)
	return d, err
}

// CreateDevice binds a device. A public key already bound (to anyone)
// is rejected by the unique index.
func (s *Store) CreateDevice(ctx context.Context, d auth.Device) (auth.Device, error) {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO devices (`+deviceCols+`) VALUES ($1,$2,$3,$4,$5,$6,NULL)`,
		d.ID, d.UserID, d.Platform, d.DisplayName, []byte(d.PublicKey), d.LastSeenAt)
	if err != nil {
		return auth.Device{}, fmt.Errorf("postgres: insert device: %w", err)
	}
	return d, nil
}

// GetDevice fetches a device.
func (s *Store) GetDevice(ctx context.Context, id string) (auth.Device, bool, error) {
	d, err := scanDevice(s.pool.QueryRow(ctx, `SELECT `+deviceCols+` FROM devices WHERE id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.Device{}, false, nil
	}
	return d, err == nil, err
}

// ListDevices returns a user's non-revoked devices.
func (s *Store) ListDevices(ctx context.Context, userID string) ([]auth.Device, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT `+deviceCols+` FROM devices WHERE user_id = $1 AND revoked_at IS NULL ORDER BY last_seen_at DESC, id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []auth.Device
	for rows.Next() {
		d, err := scanDevice(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// RevokeDevice revokes a device and every session bound to it.
func (s *Store) RevokeDevice(ctx context.Context, userID, deviceID string, now time.Time) (bool, error) {
	ok := false
	err := s.withTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx,
			`UPDATE devices SET revoked_at = $3 WHERE id = $1 AND user_id = $2 AND revoked_at IS NULL`, deviceID, userID, now)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return nil
		}
		ok = true
		_, err = tx.Exec(ctx,
			`UPDATE sessions SET revoked_at = COALESCE(revoked_at, $2) WHERE device_id = $1`, deviceID, now)
		return err
	})
	return ok && err == nil, err
}

// TouchDevice updates last-seen.
func (s *Store) TouchDevice(ctx context.Context, id string, now time.Time) error {
	_, err := s.pool.Exec(ctx, `UPDATE devices SET last_seen_at = $2 WHERE id = $1`, id, now)
	return err
}

// CreateChallenge stores a login challenge.
func (s *Store) CreateChallenge(ctx context.Context, c auth.Challenge) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO login_challenges (id, device_id, bytes, expires_at) VALUES ($1,$2,$3,$4)`,
		c.ID, c.DeviceID, c.Bytes, c.ExpiresAt)
	return err
}

// ConsumeChallenge atomically spends an unexpired challenge for the device.
func (s *Store) ConsumeChallenge(ctx context.Context, id, deviceID string, now time.Time) (auth.Challenge, bool, error) {
	c := auth.Challenge{ID: id, DeviceID: deviceID}
	err := s.pool.QueryRow(ctx,
		`UPDATE login_challenges SET used_at = $3
		 WHERE id = $1 AND device_id = $2 AND used_at IS NULL AND expires_at >= $3
		 RETURNING bytes, expires_at`, id, deviceID, now).Scan(&c.Bytes, &c.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.Challenge{}, false, nil
	}
	return c, err == nil, err
}

// FreezeUser freezes the account and revokes all sessions and devices.
func (s *Store) FreezeUser(ctx context.Context, userID string, now time.Time) error {
	return s.withTx(ctx, func(tx pgx.Tx) error {
		for _, q := range []string{
			`UPDATE users SET status = 'FROZEN' WHERE id = $1`,
			`UPDATE sessions SET revoked_at = COALESCE(revoked_at, $2) WHERE user_id = $1`,
			`UPDATE devices SET revoked_at = COALESCE(revoked_at, $2) WHERE user_id = $1`,
		} {
			args := []any{userID}
			if q != `UPDATE users SET status = 'FROZEN' WHERE id = $1` {
				args = append(args, now)
			}
			if _, err := tx.Exec(ctx, q, args...); err != nil {
				return err
			}
		}
		return nil
	})
}

// UnfreezeUser sets a user ACTIVE again; sessions and devices stay revoked.
func (s *Store) UnfreezeUser(ctx context.Context, userID string) (bool, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE users SET status = 'ACTIVE' WHERE id = $1`, userID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}
