// Package otp generates, hashes and delivers one-time codes.
package otp

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"log/slog"
	"math/big"
)

// CodeLength is the number of digits in a one-time code.
const CodeLength = 6

// GenerateCode returns a uniformly random numeric code. crypto/rand and
// rand.Int (not a modulo of random bytes) so no digit is more likely
// than another.
func GenerateCode() (string, error) {
	max := new(big.Int).Exp(big.NewInt(10), big.NewInt(CodeLength), nil)
	n, err := rand.Int(rand.Reader, max)
	if err != nil {
		return "", fmt.Errorf("otp: generate code: %w", err)
	}
	return fmt.Sprintf("%0*d", CodeLength, n), nil
}

// Hasher hashes codes with HMAC-SHA256 keyed by a server-side secret.
// A six-digit code has only a million possibilities, so a plain hash
// stored in the database could be brute-forced instantly by anyone who
// read the table; keying it with a secret that lives outside the
// database means a database leak alone reveals nothing usable.
type Hasher struct{ key []byte }

// NewHasher returns a Hasher using the given secret key.
func NewHasher(key []byte) Hasher { return Hasher{key: key} }

// Hash returns the keyed hash of code, bound to the request it was
// issued for so a hash from one request can't be replayed against another.
func (h Hasher) Hash(requestID, code string) []byte {
	m := hmac.New(sha256.New, h.key)
	m.Write([]byte(requestID))
	m.Write([]byte{0})
	m.Write([]byte(code))
	return m.Sum(nil)
}

// Equal reports whether code hashes to want, in constant time.
func (h Hasher) Equal(requestID, code string, want []byte) bool {
	return subtle.ConstantTimeCompare(h.Hash(requestID, code), want) == 1
}

// Sender delivers a one-time code to an identifier (phone or email).
type Sender interface {
	Send(ctx context.Context, identifier, code string) error
}

// LogSender "delivers" codes by writing them to the service log. It
// exists so the whole onboarding flow can be exercised end to end with
// no SMS/email vendor, and is only ever wired in when the service runs
// in development mode — see main.go, which refuses to start without a
// real Sender otherwise.
type LogSender struct{ Logger *slog.Logger }

// Send implements Sender.
func (s LogSender) Send(_ context.Context, identifier, code string) error {
	s.Logger.Warn("DEV ONLY: simulated OTP delivery", "identifier", identifier, "code", code)
	return nil
}
