package staffauth

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"google.golang.org/grpc/metadata"
)

const aud = "/projects/123/global/backendServices/456"

var now = time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

type staticKeys map[string]*ecdsa.PublicKey

func (s staticKeys) Key(_ context.Context, kid string) (*ecdsa.PublicKey, error) {
	if k, ok := s[kid]; ok {
		return k, nil
	}
	return nil, errors.New("unknown kid")
}

func newKey(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func goodClaims() jwt.MapClaims {
	return jwt.MapClaims{
		"iss": IAPIssuer, "aud": aud, "sub": "accounts.google.com:1234",
		"email": "Amina@Borderless.example", "hd": "borderless.example",
		"iat": now.Add(-time.Minute).Unix(), "exp": now.Add(9 * time.Minute).Unix(),
	}
}

func sign(t *testing.T, key *ecdsa.PrivateKey, kid string, claims jwt.MapClaims) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodES256, claims)
	tok.Header["kid"] = kid
	s, err := tok.SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func verifier(key *ecdsa.PrivateKey) *IAP {
	return &IAP{Keys: staticKeys{"k1": &key.PublicKey}, Audience: aud, HostedDomain: "borderless.example", Now: func() time.Time { return now }}
}

func TestIAP_AcceptsAValidAssertion(t *testing.T) {
	key := newKey(t)
	md := metadata.Pairs(IAPHeader, sign(t, key, "k1", goodClaims()))
	s, err := verifier(key).Authenticate(context.Background(), md)
	if err != nil {
		t.Fatal(err)
	}
	if s.Email != "amina@borderless.example" || s.Subject != "accounts.google.com:1234" {
		t.Fatalf("%+v", s)
	}
}

func TestIAP_RejectsEverythingElse(t *testing.T) {
	key, other := newKey(t), newKey(t)
	with := func(k string, v any) jwt.MapClaims {
		c := goodClaims()
		if v == nil {
			delete(c, k)
		} else {
			c[k] = v
		}
		return c
	}
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	rs := jwt.NewWithClaims(jwt.SigningMethodRS256, goodClaims())
	rs.Header["kid"] = "k1"
	rsSigned, _ := rs.SignedString(rsaKey)
	none := jwt.NewWithClaims(jwt.SigningMethodNone, goodClaims())
	none.Header["kid"] = "k1"
	noneSigned, _ := none.SignedString(jwt.UnsafeAllowNoneSignatureType)
	good := sign(t, key, "k1", goodClaims())
	parts := strings.Split(good, ".")
	tamperedPayload, _ := json.Marshal(with("email", "mallory@borderless.example"))
	tampered := parts[0] + "." + base64.RawURLEncoding.EncodeToString(tamperedPayload) + "." + parts[2]

	cases := map[string]string{
		"wrong signing key":       sign(t, other, "k1", goodClaims()),
		"unknown kid":             sign(t, key, "k2", goodClaims()),
		"no kid":                  sign(t, key, "", goodClaims()),
		"wrong audience":          sign(t, key, "k1", with("aud", "/projects/123/global/backendServices/999")),
		"no audience":             sign(t, key, "k1", with("aud", nil)),
		"wrong issuer":            sign(t, key, "k1", with("iss", "https://accounts.google.com")),
		"expired":                 sign(t, key, "k1", with("exp", now.Add(-time.Minute).Unix())),
		"no expiry":               sign(t, key, "k1", with("exp", nil)),
		"issued in the future":    sign(t, key, "k1", with("iat", now.Add(5*time.Minute).Unix())),
		"no iat":                  sign(t, key, "k1", with("iat", nil)),
		"no subject":              sign(t, key, "k1", with("sub", nil)),
		"no email":                sign(t, key, "k1", with("email", nil)),
		"email with display name": sign(t, key, "k1", with("email", "Amina <amina@borderless.example>")),
		"other workspace domain":  sign(t, key, "k1", with("hd", "evil.example")),
		"consumer account":        sign(t, key, "k1", with("hd", nil)),
		"RS256 (alg confusion)":   rsSigned,
		"alg none":                noneSigned,
		"tampered payload":        tampered,
		"garbage":                 "not.a.jwt",
	}
	for name, assertion := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := verifier(key).Authenticate(context.Background(), metadata.Pairs(IAPHeader, assertion)); !errors.Is(err, ErrUnauthenticated) {
				t.Fatalf("got %v, want ErrUnauthenticated", err)
			}
		})
	}
}

func TestIAP_HeaderAndConfigProblemsFailClosed(t *testing.T) {
	key := newKey(t)
	a := sign(t, key, "k1", goodClaims())
	for name, c := range map[string]struct {
		v  *IAP
		md metadata.MD
	}{
		"no header":          {verifier(key), metadata.MD{}},
		"two headers":        {verifier(key), metadata.MD{IAPHeader: {a, a}}},
		"only a dev header":  {verifier(key), metadata.Pairs(DevHeader, "amina@borderless.example")},
		"no audience config": {&IAP{Keys: staticKeys{"k1": &key.PublicKey}, Now: func() time.Time { return now }}, metadata.Pairs(IAPHeader, a)},
		"no key source":      {&IAP{Audience: aud, Now: func() time.Time { return now }}, metadata.Pairs(IAPHeader, a)},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := c.v.Authenticate(context.Background(), c.md); !errors.Is(err, ErrUnauthenticated) {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestIAP_ToleratesSmallClockSkew(t *testing.T) {
	key := newKey(t)
	c := goodClaims()
	c["iat"] = now.Add(20 * time.Second).Unix()
	c["exp"] = now.Add(-20 * time.Second).Unix()
	if _, err := verifier(key).Verify(context.Background(), sign(t, key, "k1", c)); err != nil {
		t.Fatalf("20s skew should pass: %v", err)
	}
}

func TestDev(t *testing.T) {
	d := Dev{Default: "dev@borderless.local"}
	s, err := d.Authenticate(context.Background(), metadata.MD{})
	if err != nil || s.Email != "dev@borderless.local" {
		t.Fatalf("%+v %v", s, err)
	}
	s, err = d.Authenticate(context.Background(), metadata.Pairs(DevHeader, "Checker@borderless.local"))
	if err != nil || s.Email != "checker@borderless.local" {
		t.Fatalf("%+v %v", s, err)
	}
	if _, err := d.Authenticate(context.Background(), metadata.Pairs(DevHeader, "nobody")); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("bad dev email: %v", err)
	}
}

func jwks(keys map[string]*ecdsa.PublicKey) []byte {
	var out struct {
		Keys []map[string]string `json:"keys"`
	}
	for kid, k := range keys {
		b, _ := k.Bytes() // 0x04 || X || Y
		out.Keys = append(out.Keys, map[string]string{
			"kid": kid, "kty": "EC", "crv": "P-256", "alg": "ES256", "use": "sig",
			"x": base64.RawURLEncoding.EncodeToString(b[1:33]), "y": base64.RawURLEncoding.EncodeToString(b[33:]),
		})
	}
	// Keys Google might add that we must skip, not choke on.
	out.Keys = append(out.Keys, map[string]string{"kid": "rsa", "kty": "RSA", "n": "AQAB", "e": "AQAB"})
	b, _ := json.Marshal(out)
	return b
}

func TestJWKSKeys_FetchCacheRotateAndFailClosed(t *testing.T) {
	k1, k2 := newKey(t), newKey(t)
	var served atomic.Value
	served.Store(jwks(map[string]*ecdsa.PublicKey{"k1": &k1.PublicKey}))
	var fetches, failing atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fetches.Add(1)
		if failing.Load() == 1 {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write(served.Load().([]byte))
	}))
	defer srv.Close()

	clock := now
	j := NewJWKSKeys(srv.URL)
	j.Now = func() time.Time { return clock }
	ctx := context.Background()

	if k, err := j.Key(ctx, "k1"); err != nil || !k.Equal(&k1.PublicKey) {
		t.Fatalf("first fetch: %v", err)
	}
	if _, err := j.Key(ctx, "k1"); err != nil || fetches.Load() != 1 {
		t.Fatalf("cached: fetches=%d err=%v", fetches.Load(), err)
	}

	// Google rotates in k2. An unknown kid refreshes, but at most once a
	// minute.
	served.Store(jwks(map[string]*ecdsa.PublicKey{"k1": &k1.PublicKey, "k2": &k2.PublicKey}))
	if _, err := j.Key(ctx, "k2"); err == nil {
		t.Fatal("refresh is rate-limited; k2 should not be known yet")
	}
	if _, err := j.Key(ctx, "forged"); err == nil || fetches.Load() != 1 {
		t.Fatalf("forged kids must not trigger fetches: %d", fetches.Load())
	}
	clock = clock.Add(2 * time.Minute)
	if k, err := j.Key(ctx, "k2"); err != nil || !k.Equal(&k2.PublicKey) || fetches.Load() != 2 {
		t.Fatalf("after a minute, k2 is fetched: fetches=%d err=%v", fetches.Load(), err)
	}

	// Google unreachable after the TTL: cached keys keep working, unknown
	// ones fail.
	failing.Store(1)
	clock = clock.Add(2 * time.Hour)
	if _, err := j.Key(ctx, "k1"); err != nil {
		t.Fatalf("stale cached key should still serve while Google is down: %v", err)
	}
	clock = clock.Add(2 * time.Minute)
	if _, err := j.Key(ctx, "k3"); err == nil {
		t.Fatal("unknown key with Google down must fail")
	}

	// Never fetched and Google down: closed.
	cold := NewJWKSKeys(srv.URL)
	if _, err := cold.Key(ctx, "k1"); err == nil {
		t.Fatal("no keys at all must fail closed")
	}
	if err := cold.Prime(ctx); err == nil {
		t.Fatal("prime must report the failure")
	}
}

func TestParseJWKS_RejectsUnusableSets(t *testing.T) {
	for name, body := range map[string]string{
		"not json":     "nope",
		"no keys":      `{"keys": []}`,
		"only rsa":     `{"keys": [{"kid": "a", "kty": "RSA"}]}`,
		"off curve":    fmt.Sprintf(`{"keys": [{"kid": "a", "kty": "EC", "crv": "P-256", "x": %q, "y": %q}]}`, base64.RawURLEncoding.EncodeToString(make([]byte, 32)), base64.RawURLEncoding.EncodeToString(make([]byte, 32))),
		"wrong curve":  `{"keys": [{"kid": "a", "kty": "EC", "crv": "P-384", "x": "AA", "y": "AA"}]}`,
		"short coords": `{"keys": [{"kid": "a", "kty": "EC", "crv": "P-256", "x": "AA", "y": "AA"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseJWKS(strings.NewReader(body)); err == nil {
				t.Fatal("want error")
			}
		})
	}
}
