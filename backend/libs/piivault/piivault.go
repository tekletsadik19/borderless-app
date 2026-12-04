// Package piivault stores personal data so it can be erased without
// breaking append-only records (GDPR Art. 17 vs AML record keeping).
//
// Every data subject (a user, a saved recipient) gets its own random data
// key (DEK). Personal fields are encrypted with AES-256-GCM under that DEK,
// bound to the subject and field name, and stored in the owning service's
// tables as opaque ciphertext. The DEK itself is stored only wrapped by a
// key-encryption key (KEK) held in Cloud KMS (KMSWrapper), never in
// plaintext at rest.
//
// Erasure is crypto-shredding: Shred destroys the subject's wrapped DEK, so
// every ciphertext of that subject — in tables, exports and backups — is
// unreadable from then on, while ledger and audit rows that reference the
// subject stay intact. Backups still hold the wrapped DEK until they
// expire, so backup retention must stay within the erasure SLA (see the
// service README).
//
// Lookups and uniqueness checks on encrypted fields use a BlindIndex: a
// keyed HMAC of the normalized value, which reveals equality only.
package piivault

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Errors.
var (
	// ErrShredded means the subject was erased: its data can never be read
	// or written again.
	ErrShredded = errors.New("piivault: subject erased")
	// ErrCiphertext means the value is not a ciphertext of this subject and
	// field (tampered, truncated or moved from another row).
	ErrCiphertext = errors.New("piivault: ciphertext invalid for this subject and field")
)

// Schema is the subject-key table a service adds to its migrations (copy
// it into a new NNNN_pii_vault.up.sql). The trigger allows exactly one
// change to a row: shredding it (wrapped_dek to NULL, shredded_at set).
// List "pii_subject_keys" in the service's pgaccess MutableTables.
const Schema = `
CREATE TABLE pii_subject_keys (
    subject_id   text        PRIMARY KEY,
    wrapped_dek  bytea,
    kek_name     text        NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    shredded_at  timestamptz,
    shred_reason text,
    CHECK ((wrapped_dek IS NULL) = (shredded_at IS NOT NULL))
);

CREATE FUNCTION pii_subject_keys_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'pii_subject_keys rows are never deleted; shred instead';
    END IF;
    IF OLD.shredded_at IS NOT NULL
       OR NEW.wrapped_dek IS NOT NULL
       OR NEW.shredded_at IS NULL
       OR (NEW.subject_id, NEW.kek_name, NEW.created_at) IS DISTINCT FROM (OLD.subject_id, OLD.kek_name, OLD.created_at) THEN
        RAISE EXCEPTION 'pii_subject_keys: the only allowed change is shredding a live key, once';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER pii_subject_keys_guard BEFORE UPDATE OR DELETE ON pii_subject_keys
    FOR EACH ROW EXECUTE FUNCTION pii_subject_keys_guard();
`

// SchemaDown reverses Schema.
const SchemaDown = `
DROP TABLE IF EXISTS pii_subject_keys;
DROP FUNCTION IF EXISTS pii_subject_keys_guard();
`

// KeyWrapper wraps and unwraps data keys with a key-encryption key.
type KeyWrapper interface {
	Wrap(ctx context.Context, dek []byte) ([]byte, error)
	Unwrap(ctx context.Context, wrapped []byte) ([]byte, error)
	// Name identifies the KEK (stored with each wrapped DEK so a rotated or
	// replaced KEK can be told apart).
	Name() string
}

// Vault encrypts and decrypts personal fields per subject.
type Vault struct {
	pool    *pgxpool.Pool
	wrapper KeyWrapper
	ttl     time.Duration

	mu    sync.Mutex
	cache map[string]cachedKey
}

type cachedKey struct {
	dek     []byte
	expires time.Time
}

// New returns a Vault. Unwrapped DEKs are cached in memory for cacheTTL
// (0 disables caching) to avoid a KMS round trip per field; Shred evicts
// the subject from this process's cache at once, other replicas within
// the TTL.
func New(pool *pgxpool.Pool, wrapper KeyWrapper, cacheTTL time.Duration) *Vault {
	return &Vault{pool: pool, wrapper: wrapper, ttl: cacheTTL, cache: map[string]cachedKey{}}
}

const formatV1 byte = 1

var fieldName = regexp.MustCompile(`^[a-z][a-z0-9_.]{0,63}$`)

// Seal encrypts plaintext for subjectID's field, creating the subject's key
// on first use. The result is self-contained: version, nonce, ciphertext.
func (v *Vault) Seal(ctx context.Context, subjectID, field string, plaintext []byte) ([]byte, error) {
	if err := checkIDs(subjectID, field); err != nil {
		return nil, err
	}
	dek, err := v.key(ctx, subjectID, true)
	if err != nil {
		return nil, err
	}
	aead, err := gcm(dek)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	out := append([]byte{formatV1}, nonce...)
	return aead.Seal(out, nonce, plaintext, aad(subjectID, field)), nil
}

// Open decrypts a value produced by Seal for the same subject and field.
func (v *Vault) Open(ctx context.Context, subjectID, field string, sealed []byte) ([]byte, error) {
	if err := checkIDs(subjectID, field); err != nil {
		return nil, err
	}
	dek, err := v.key(ctx, subjectID, false)
	if err != nil {
		return nil, err
	}
	aead, err := gcm(dek)
	if err != nil {
		return nil, err
	}
	ns := aead.NonceSize()
	if len(sealed) < 1+ns+aead.Overhead() || sealed[0] != formatV1 {
		return nil, ErrCiphertext
	}
	pt, err := aead.Open(nil, sealed[1:1+ns], sealed[1+ns:], aad(subjectID, field))
	if err != nil {
		return nil, ErrCiphertext
	}
	return pt, nil
}

// Shred erases a subject: its data key is destroyed, so everything sealed
// for it becomes unreadable. Shredding an erased subject is a no-op;
// shredding a subject that never had a key records it as erased so it can
// never get one.
func (v *Vault) Shred(ctx context.Context, subjectID, reason string) error {
	if err := checkIDs(subjectID, "x"); err != nil {
		return err
	}
	if reason == "" {
		return errors.New("piivault: a reason is required to shred")
	}
	v.mu.Lock()
	delete(v.cache, subjectID)
	v.mu.Unlock()

	tx, err := v.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `
		INSERT INTO pii_subject_keys (subject_id, wrapped_dek, kek_name, shredded_at, shred_reason)
		VALUES ($1, NULL, $2, now(), $3) ON CONFLICT (subject_id) DO NOTHING`, subjectID, v.wrapper.Name(), reason); err != nil {
		return fmt.Errorf("piivault: shred: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE pii_subject_keys SET wrapped_dek = NULL, shredded_at = now(), shred_reason = $2
		WHERE subject_id = $1 AND shredded_at IS NULL`, subjectID, reason); err != nil {
		return fmt.Errorf("piivault: shred: %w", err)
	}
	return tx.Commit(ctx)
}

// key returns the subject's DEK, creating it when create is set.
func (v *Vault) key(ctx context.Context, subjectID string, create bool) ([]byte, error) {
	v.mu.Lock()
	if c, ok := v.cache[subjectID]; ok && time.Now().Before(c.expires) {
		v.mu.Unlock()
		return c.dek, nil
	}
	v.mu.Unlock()

	wrapped, shredded, found, err := v.load(ctx, subjectID)
	if err != nil {
		return nil, err
	}
	switch {
	case shredded:
		return nil, ErrShredded
	case !found && !create:
		return nil, ErrCiphertext
	case !found:
		dek := make([]byte, 32)
		if _, err := rand.Read(dek); err != nil {
			return nil, err
		}
		w, err := v.wrapper.Wrap(ctx, dek)
		if err != nil {
			return nil, fmt.Errorf("piivault: wrap key: %w", err)
		}
		if _, err := v.pool.Exec(ctx, `
			INSERT INTO pii_subject_keys (subject_id, wrapped_dek, kek_name) VALUES ($1, $2, $3)
			ON CONFLICT (subject_id) DO NOTHING`, subjectID, w, v.wrapper.Name()); err != nil {
			return nil, fmt.Errorf("piivault: store key: %w", err)
		}
		// Another writer may have won the race: always use what is stored.
		if wrapped, shredded, _, err = v.load(ctx, subjectID); err != nil {
			return nil, err
		}
		if shredded {
			return nil, ErrShredded
		}
	}
	dek, err := v.wrapper.Unwrap(ctx, wrapped)
	if err != nil {
		return nil, fmt.Errorf("piivault: unwrap key: %w", err)
	}
	if v.ttl > 0 {
		v.mu.Lock()
		v.cache[subjectID] = cachedKey{dek: dek, expires: time.Now().Add(v.ttl)}
		v.mu.Unlock()
	}
	return dek, nil
}

func (v *Vault) load(ctx context.Context, subjectID string) (wrapped []byte, shredded, found bool, err error) {
	var at *time.Time
	err = v.pool.QueryRow(ctx, `SELECT wrapped_dek, shredded_at FROM pii_subject_keys WHERE subject_id = $1`, subjectID).Scan(&wrapped, &at)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, false, nil
	}
	if err != nil {
		return nil, false, false, fmt.Errorf("piivault: load key: %w", err)
	}
	return wrapped, at != nil, true, nil
}

func gcm(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func aad(subjectID, field string) []byte {
	return []byte("piivault:v1:" + subjectID + "\x1f" + field)
}

func checkIDs(subjectID, field string) error {
	if subjectID == "" || len(subjectID) > 200 {
		return errors.New("piivault: subject id must be 1-200 characters")
	}
	if !fieldName.MatchString(field) {
		return fmt.Errorf("piivault: invalid field name %q", field)
	}
	return nil
}

// BlindIndex returns a keyed, deterministic digest of a normalized value
// for equality lookups and unique indexes on encrypted fields. Use a key
// from Secret Manager that is distinct from any KEK, and a different
// purpose string per field so indexes can't be joined across fields.
func BlindIndex(key []byte, purpose, normalized string) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(purpose))
	m.Write([]byte{0x1f})
	m.Write([]byte(normalized))
	return hex.EncodeToString(m.Sum(nil))
}
