// Package apple verifies Sign in with Apple identity tokens.
//
// Apple signs the token (RS256) with a key published as a JWKS. We check
// the signature, issuer, audience (our app's bundle ID), expiry and a
// nonce binding, and return only the stable per-app subject. Nothing else
// in the token is trusted or stored.
package apple

import (
	"context"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	// Issuer is the fixed `iss` claim on every Apple identity token.
	Issuer = "https://appleid.apple.com"
	// KeysURL is where Apple publishes its signing keys.
	KeysURL = "https://appleid.apple.com/auth/keys"
)

// ErrInvalid covers every verification failure; callers must not tell
// the client which check failed.
var ErrInvalid = errors.New("apple: invalid identity token")

// Identity is the verified result: Apple's stable, app-scoped user ID.
type Identity struct {
	Subject string
}

// KeySource returns Apple's signing key for a key ID.
type KeySource interface {
	Key(ctx context.Context, kid string) (*rsa.PublicKey, error)
}

// Verifier validates identity tokens for one app.
type Verifier struct {
	Keys     KeySource
	ClientID string // the app's bundle ID; must equal the token's audience
	Now      func() time.Time
}

// Verify checks the token and that its nonce claim is the hex SHA-256 of
// rawNonce.
func (v *Verifier) Verify(ctx context.Context, idToken, rawNonce string) (Identity, error) {
	if idToken == "" || rawNonce == "" {
		return Identity{}, ErrInvalid
	}
	now := time.Now
	if v.Now != nil {
		now = v.Now
	}
	var claims struct {
		Nonce string `json:"nonce"`
		jwt.RegisteredClaims
	}
	_, err := jwt.ParseWithClaims(idToken, &claims, func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		if kid == "" {
			return nil, ErrInvalid
		}
		return v.Keys.Key(ctx, kid)
	},
		jwt.WithValidMethods([]string{"RS256"}), // pin the algorithm: never trust the header's choice
		jwt.WithIssuer(Issuer),
		jwt.WithAudience(v.ClientID),
		jwt.WithExpirationRequired(),
		jwt.WithTimeFunc(now),
	)
	if err != nil {
		return Identity{}, ErrInvalid
	}
	sum := sha256.Sum256([]byte(rawNonce))
	if subtle.ConstantTimeCompare([]byte(claims.Nonce), []byte(hex.EncodeToString(sum[:]))) != 1 {
		return Identity{}, ErrInvalid
	}
	if claims.Subject == "" {
		return Identity{}, ErrInvalid
	}
	return Identity{Subject: claims.Subject}, nil
}

// JWKSKeys fetches and caches Apple's JWKS. A key ID we have not seen
// triggers one refresh (Apple rotates keys), rate-limited so a stream of
// forged kids cannot turn us into a request amplifier.
type JWKSKeys struct {
	URL    string
	Client *http.Client
	TTL    time.Duration

	mu        sync.Mutex
	keys      map[string]*rsa.PublicKey
	fetchedAt time.Time
}

// NewJWKSKeys returns a key source for Apple's production endpoint.
func NewJWKSKeys() *JWKSKeys {
	return &JWKSKeys{URL: KeysURL, Client: &http.Client{Timeout: 5 * time.Second}, TTL: time.Hour}
}

// Key implements KeySource.
func (j *JWKSKeys) Key(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if k, ok := j.keys[kid]; ok && time.Since(j.fetchedAt) < j.TTL {
		return k, nil
	}
	// Refresh at most once a minute, whether for expiry or an unknown kid.
	if j.keys == nil || time.Since(j.fetchedAt) > time.Minute {
		if err := j.refresh(ctx); err != nil {
			if k, ok := j.keys[kid]; ok {
				return k, nil // Apple unreachable: keep serving the cached key
			}
			return nil, err
		}
	}
	if k, ok := j.keys[kid]; ok {
		return k, nil
	}
	return nil, fmt.Errorf("apple: unknown key id")
}

func (j *JWKSKeys) refresh(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, j.URL, nil)
	if err != nil {
		return err
	}
	resp, err := j.Client.Do(req)
	if err != nil {
		return fmt.Errorf("apple: fetch keys: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("apple: fetch keys: status %d", resp.StatusCode)
	}
	var body struct {
		Keys []struct {
			Kid string `json:"kid"`
			Kty string `json:"kty"`
			N   string `json:"n"`
			E   string `json:"e"`
		} `json:"keys"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body); err != nil {
		return fmt.Errorf("apple: decode keys: %w", err)
	}
	keys := make(map[string]*rsa.PublicKey, len(body.Keys))
	for _, k := range body.Keys {
		if k.Kty != "RSA" {
			continue
		}
		n, err1 := base64.RawURLEncoding.DecodeString(k.N)
		e, err2 := base64.RawURLEncoding.DecodeString(k.E)
		if err1 != nil || err2 != nil {
			continue
		}
		keys[k.Kid] = &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}
	}
	j.keys, j.fetchedAt = keys, time.Now()
	return nil
}
