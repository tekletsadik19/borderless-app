// Package pin hashes and verifies account PINs and enforces the PIN
// policy. PINs are hashed with argon2id (the current OWASP
// recommendation for password storage) and stored in the standard PHC
// string format, so parameters can be raised later without a schema
// change: Verify reads them back out of each stored hash.
package pin

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

// OWASP's minimum argon2id configuration (m=19 MiB, t=2, p=1).
const (
	memoryKiB   = 19 * 1024
	iterations  = 2
	parallelism = 1
	saltLen     = 16
	keyLen      = 32
	// Length is the required PIN length. Digits only: the PIN is typed
	// on a phone keypad and is a convenience factor bound to a device
	// and an OTP-verified identity, not a standalone secret — which is
	// also why repeated failures lock it (see auth.MaxPinAttempts).
	Length = 6
)

// ErrWeak is returned by Validate for PINs that are trivially guessable.
var ErrWeak = errors.New("pin: too easy to guess")

// ErrFormat is returned by Validate for PINs that are not Length digits.
var ErrFormat = fmt.Errorf("pin: must be exactly %d digits", Length)

// Validate enforces the PIN policy: exactly Length digits, not all the
// same digit, and not an ascending or descending run.
func Validate(pin string) error {
	if len(pin) != Length {
		return ErrFormat
	}
	for _, r := range pin {
		if r < '0' || r > '9' {
			return ErrFormat
		}
	}
	same, asc, desc := true, true, true
	for i := 1; i < len(pin); i++ {
		if pin[i] != pin[0] {
			same = false
		}
		if pin[i] != pin[i-1]+1 {
			asc = false
		}
		if pin[i] != pin[i-1]-1 {
			desc = false
		}
	}
	if same || asc || desc {
		return ErrWeak
	}
	return nil
}

// Hash returns a PHC-format argon2id hash of pin with a fresh random salt.
func Hash(pin string) (string, error) {
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("pin: generate salt: %w", err)
	}
	key := argon2.IDKey([]byte(pin), salt, iterations, memoryKiB, parallelism, keyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, memoryKiB, iterations, parallelism,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key)), nil
}

// Verify reports whether pin matches the stored PHC hash, in constant
// time. A malformed stored hash is an error, never a silent mismatch.
func Verify(pin, encoded string) (bool, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false, errors.New("pin: unsupported hash format")
	}
	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false, errors.New("pin: unsupported argon2 version")
	}
	var m, t uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil {
		return false, errors.New("pin: malformed argon2 parameters")
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false, fmt.Errorf("pin: decode salt: %w", err)
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return false, fmt.Errorf("pin: decode hash: %w", err)
	}
	got := argon2.IDKey([]byte(pin), salt, t, m, p, uint32(len(want))) // #nosec G115 -- len(want) is a 32-byte key length we wrote ourselves
	return subtle.ConstantTimeCompare(got, want) == 1, nil
}
