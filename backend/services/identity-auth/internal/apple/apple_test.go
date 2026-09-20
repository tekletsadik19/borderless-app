package apple

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const clientID = "app.borderless.Borderless"

type staticKeys map[string]*rsa.PublicKey

func (s staticKeys) Key(_ context.Context, kid string) (*rsa.PublicKey, error) {
	if k, ok := s[kid]; ok {
		return k, nil
	}
	return nil, ErrInvalid
}

func nonceClaim(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func newKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func sign(t *testing.T, key *rsa.PrivateKey, kid string, method jwt.SigningMethod, claims jwt.MapClaims) string {
	t.Helper()
	tok := jwt.NewWithClaims(method, claims)
	tok.Header["kid"] = kid
	s, err := tok.SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func validClaims(now time.Time, rawNonce string) jwt.MapClaims {
	return jwt.MapClaims{
		"iss": Issuer, "aud": clientID, "sub": "001234.abcdef", "nonce": nonceClaim(rawNonce),
		"iat": now.Unix(), "exp": now.Add(10 * time.Minute).Unix(),
	}
}

func TestVerify(t *testing.T) {
	now := time.Now()
	key, other := newKey(t), newKey(t)
	v := &Verifier{Keys: staticKeys{"k1": &key.PublicKey}, ClientID: clientID, Now: func() time.Time { return now }}
	ctx := context.Background()

	good := sign(t, key, "k1", jwt.SigningMethodRS256, validClaims(now, "nonce-1"))
	id, err := v.Verify(ctx, good, "nonce-1")
	if err != nil || id.Subject != "001234.abcdef" {
		t.Fatalf("valid token: %v %+v", err, id)
	}

	mutate := func(f func(jwt.MapClaims)) string {
		c := validClaims(now, "nonce-1")
		f(c)
		return sign(t, key, "k1", jwt.SigningMethodRS256, c)
	}
	cases := map[string]string{
		"wrong nonce":        good, // verified below with a different raw nonce
		"wrong audience":     mutate(func(c jwt.MapClaims) { c["aud"] = "com.other.app" }),
		"wrong issuer":       mutate(func(c jwt.MapClaims) { c["iss"] = "https://evil.example" }),
		"expired":            mutate(func(c jwt.MapClaims) { c["exp"] = now.Add(-time.Minute).Unix() }),
		"no expiry":          mutate(func(c jwt.MapClaims) { delete(c, "exp") }),
		"no subject":         mutate(func(c jwt.MapClaims) { delete(c, "sub") }),
		"unknown key id":     sign(t, key, "nope", jwt.SigningMethodRS256, validClaims(now, "nonce-1")),
		"signed by attacker": sign(t, other, "k1", jwt.SigningMethodRS256, validClaims(now, "nonce-1")),
		"wrong algorithm":    sign(t, key, "k1", jwt.SigningMethodRS512, validClaims(now, "nonce-1")),
		"garbage":            "not.a.jwt",
		"empty":              "",
	}
	for name, token := range cases {
		nonce := "nonce-1"
		if name == "wrong nonce" {
			nonce = "a-different-nonce"
		}
		if _, err := v.Verify(ctx, token, nonce); err == nil {
			t.Errorf("%s: must be rejected", name)
		}
	}
	if _, err := v.Verify(ctx, good, ""); err == nil {
		t.Error("empty nonce must be rejected")
	}
}

func jwksHandler(key *rsa.PublicKey, kid string, hits *atomic.Int32) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kid": kid, "kty": "RSA",
			"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
		}}})
	}
}

func TestJWKSKeysFetchesCachesAndRefusesUnknownKeys(t *testing.T) {
	key := newKey(t)
	var hits atomic.Int32
	srv := httptest.NewServer(jwksHandler(&key.PublicKey, "k1", &hits))
	defer srv.Close()

	keys := &JWKSKeys{URL: srv.URL, Client: srv.Client(), TTL: time.Hour}
	ctx := context.Background()
	got, err := keys.Key(ctx, "k1")
	if err != nil || got.N.Cmp(key.N) != 0 {
		t.Fatalf("first fetch: %v", err)
	}
	if _, err := keys.Key(ctx, "k1"); err != nil || hits.Load() != 1 {
		t.Fatalf("second lookup must be cached, hits=%d err=%v", hits.Load(), err)
	}
	for range 5 {
		if _, err := keys.Key(ctx, "forged"); err == nil {
			t.Fatal("unknown kid must fail")
		}
	}
	if hits.Load() > 1 {
		t.Fatalf("forged key ids must not cause repeated fetches (rate limit), hits=%d", hits.Load())
	}
}

func TestEndToEndWithJWKSKeys(t *testing.T) {
	key := newKey(t)
	var hits atomic.Int32
	srv := httptest.NewServer(jwksHandler(&key.PublicKey, "k1", &hits))
	defer srv.Close()
	v := &Verifier{Keys: &JWKSKeys{URL: srv.URL, Client: srv.Client(), TTL: time.Hour}, ClientID: clientID}
	token := sign(t, key, "k1", jwt.SigningMethodRS256, validClaims(time.Now(), "n"))
	if _, err := v.Verify(context.Background(), token, "n"); err != nil {
		t.Fatal(err)
	}
}
