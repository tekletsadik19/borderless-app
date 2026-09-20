// Package token issues and verifies short-lived access tokens: JWTs
// signed with Ed25519 (EdDSA). Asymmetric signing means any service can
// be given the public key to check signatures without ever holding the
// ability to mint tokens, which HMAC secrets can't offer.
package token

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// Issuer and Audience identify who minted a token and who it is for.
// Both are validated on verification, so a token minted for some other
// system with the same key can't be replayed here.
const (
	Issuer   = "borderless-identity"
	Audience = "borderless-api"
)

// AccessTokenTTL is short on purpose: revocation is enforced by a
// session lookup on every introspection, but a short TTL still bounds
// the damage window of a leaked token for any verifier that only
// checks signatures.
const AccessTokenTTL = 10 * time.Minute

// ErrInvalid is returned for every token that fails verification. The
// specific reason is deliberately not exposed.
var ErrInvalid = errors.New("token: invalid")

// Claims are the verified contents of an access token.
type Claims struct {
	UserID    string
	SessionID string
	DeviceID  string // empty for PIN-only sessions
	ExpiresAt time.Time
}

type wireClaims struct {
	SessionID string `json:"sid"`
	DeviceID  string `json:"did,omitempty"`
	jwt.RegisteredClaims
}

// Signer mints and verifies tokens with one Ed25519 key pair.
type Signer struct {
	priv ed25519.PrivateKey
	kid  string
	now  func() time.Time
}

// NewSigner returns a Signer for the given private key.
func NewSigner(priv ed25519.PrivateKey, now func() time.Time) *Signer {
	sum := sha256.Sum256(priv.Public().(ed25519.PublicKey))
	return &Signer{priv: priv, kid: base64.RawURLEncoding.EncodeToString(sum[:8]), now: now}
}

// GenerateKey returns a fresh Ed25519 key pair.
func GenerateKey() (ed25519.PrivateKey, error) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("token: generate key: %w", err)
	}
	return priv, nil
}

// ParsePrivateKeyPEM parses a PKCS#8 PEM-encoded Ed25519 private key.
func ParsePrivateKeyPEM(data []byte) (ed25519.PrivateKey, error) {
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, errors.New("token: no PEM block in signing key")
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("token: parse signing key: %w", err)
	}
	priv, ok := key.(ed25519.PrivateKey)
	if !ok {
		return nil, errors.New("token: signing key is not Ed25519")
	}
	return priv, nil
}

// Issue mints an access token.
func (s *Signer) Issue(userID, sessionID, deviceID string) (string, time.Time, error) {
	now := s.now()
	exp := now.Add(AccessTokenTTL)
	claims := wireClaims{
		SessionID: sessionID,
		DeviceID:  deviceID,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    Issuer,
			Audience:  jwt.ClaimStrings{Audience},
			Subject:   userID,
			ID:        uuid.NewString(),
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(exp),
		},
	}
	t := jwt.NewWithClaims(jwt.SigningMethodEdDSA, claims)
	t.Header["kid"] = s.kid
	signed, err := t.SignedString(s.priv)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("token: sign: %w", err)
	}
	return signed, exp, nil
}

// Verify checks signature, algorithm, issuer, audience and expiry.
func (s *Signer) Verify(raw string) (Claims, error) {
	parser := jwt.NewParser(
		// Pin the algorithm: never trust the token's own "alg" header,
		// which is how "alg: none" and RSA/HMAC confusion attacks work.
		jwt.WithValidMethods([]string{jwt.SigningMethodEdDSA.Alg()}),
		jwt.WithIssuer(Issuer),
		jwt.WithAudience(Audience),
		jwt.WithExpirationRequired(),
		jwt.WithTimeFunc(s.now),
		jwt.WithLeeway(5*time.Second),
	)
	var wc wireClaims
	tok, err := parser.ParseWithClaims(raw, &wc, func(t *jwt.Token) (any, error) {
		if kid, _ := t.Header["kid"].(string); kid != s.kid {
			return nil, errors.New("unknown key id")
		}
		return s.priv.Public(), nil
	})
	if err != nil || !tok.Valid || wc.Subject == "" || wc.SessionID == "" {
		return Claims{}, ErrInvalid
	}
	return Claims{UserID: wc.Subject, SessionID: wc.SessionID, DeviceID: wc.DeviceID, ExpiresAt: wc.ExpiresAt.Time}, nil
}
