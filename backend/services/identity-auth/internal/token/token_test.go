package token

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

func newSigner(t *testing.T, now *time.Time) *Signer {
	t.Helper()
	priv, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	return NewSigner(priv, func() time.Time { return *now })
}

func TestIssueVerify_RoundTrip(t *testing.T) {
	now := t0
	s := newSigner(t, &now)

	raw, exp, err := s.Issue("user-1", "sess-1", "dev-1")
	if err != nil {
		t.Fatalf("Issue() error = %v", err)
	}
	if !exp.Equal(t0.Add(AccessTokenTTL)) {
		t.Fatalf("expiry = %v, want issue time + %v", exp, AccessTokenTTL)
	}
	c, err := s.Verify(raw)
	if err != nil {
		t.Fatalf("Verify() error = %v", err)
	}
	if c.UserID != "user-1" || c.SessionID != "sess-1" || c.DeviceID != "dev-1" {
		t.Fatalf("claims = %+v", c)
	}
}

func TestVerify_ExpiredToken_Rejected(t *testing.T) {
	now := t0
	s := newSigner(t, &now)
	raw, _, _ := s.Issue("u", "s", "")

	now = t0.Add(AccessTokenTTL + time.Minute)
	if _, err := s.Verify(raw); !errors.Is(err, ErrInvalid) {
		t.Fatalf("Verify(expired) error = %v, want ErrInvalid", err)
	}
}

func TestVerify_WrongKey_Rejected(t *testing.T) {
	now := t0
	a, b := newSigner(t, &now), newSigner(t, &now)
	raw, _, _ := a.Issue("u", "s", "")
	if _, err := b.Verify(raw); !errors.Is(err, ErrInvalid) {
		t.Fatalf("Verify(token from another key) error = %v, want ErrInvalid", err)
	}
}

func TestVerify_TamperedPayload_Rejected(t *testing.T) {
	now := t0
	s := newSigner(t, &now)
	raw, _, _ := s.Issue("victim", "s", "")

	parts := strings.Split(raw, ".")
	payload, _ := base64.RawURLEncoding.DecodeString(parts[1])
	var m map[string]any
	_ = json.Unmarshal(payload, &m)
	m["sub"] = "attacker"
	forged, _ := json.Marshal(m)
	parts[1] = base64.RawURLEncoding.EncodeToString(forged)

	if _, err := s.Verify(strings.Join(parts, ".")); !errors.Is(err, ErrInvalid) {
		t.Fatalf("Verify(tampered) error = %v, want ErrInvalid", err)
	}
}

func TestVerify_AlgNone_Rejected(t *testing.T) {
	now := t0
	s := newSigner(t, &now)
	hdr := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
	body := base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"u","sid":"s","iss":"` + Issuer + `","aud":"` + Audience + `","exp":` + "9999999999" + `}`))
	if _, err := s.Verify(hdr + "." + body + "."); !errors.Is(err, ErrInvalid) {
		t.Fatalf("Verify(alg=none) error = %v, want ErrInvalid", err)
	}
}

func TestVerify_Garbage_Rejected(t *testing.T) {
	now := t0
	s := newSigner(t, &now)
	for _, g := range []string{"", "a.b.c", "not a jwt"} {
		if _, err := s.Verify(g); !errors.Is(err, ErrInvalid) {
			t.Errorf("Verify(%q) error = %v, want ErrInvalid", g, err)
		}
	}
}

func TestParsePrivateKeyPEM_RoundTrip(t *testing.T) {
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	der, _ := x509.MarshalPKCS8PrivateKey(priv)
	got, err := ParsePrivateKeyPEM(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	if err != nil {
		t.Fatalf("ParsePrivateKeyPEM() error = %v", err)
	}
	if !got.Equal(priv) {
		t.Fatal("parsed key differs from the original")
	}
	if _, err := ParsePrivateKeyPEM([]byte("nope")); err == nil {
		t.Fatal("ParsePrivateKeyPEM(garbage) error = nil")
	}
}
