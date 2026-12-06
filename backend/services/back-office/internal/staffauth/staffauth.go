// Package staffauth establishes which staff member is calling.
//
// In production staff reach the back office only through Google Cloud
// Identity-Aware Proxy. IAP signs every request it forwards with a JWT in
// the x-goog-iap-jwt-assertion header (ES256, keys published by Google).
// Verifying that signature, rather than trusting a plain e-mail header,
// means nothing that bypasses IAP (another pod, a port-forward, a
// misrouted load balancer) can act as staff: no valid assertion, no
// access. See https://cloud.google.com/iap/docs/signed-headers-howto.
//
// For local development only, an explicitly configured identity
// (STAFF_DEV_IDENTITY) stands in for IAP. The two are mutually exclusive.
package staffauth

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"google.golang.org/grpc/metadata"
)

const (
	// IAPHeader carries IAP's signed assertion.
	IAPHeader = "x-goog-iap-jwt-assertion"
	// IAPIssuer is the iss of every IAP assertion.
	IAPIssuer = "https://cloud.google.com/iap"
	// IAPKeysURL is where Google publishes IAP's signing keys as a JWK set.
	IAPKeysURL = "https://www.gstatic.com/iap/verify/public_key-jwk"
	// DevHeader picks a staff identity in development mode, so two people
	// can be simulated locally to exercise maker-checker.
	DevHeader = "x-dev-staff-email"
)

// ErrUnauthenticated covers every reason a caller is not accepted; the
// caller is never told which check failed.
var ErrUnauthenticated = errors.New("staffauth: not an authenticated staff member")

// Staff is the authenticated caller.
type Staff struct {
	// Email is lower-cased; it is the staff member's identity everywhere
	// (roles, maker/checker, audit actor).
	Email string
	// Subject is the stable Google account ID ("accounts.google.com:...").
	Subject string
}

// Authenticator turns a request's metadata into a staff member.
type Authenticator interface {
	Authenticate(ctx context.Context, md metadata.MD) (Staff, error)
}

// KeySource returns IAP's public key for a key ID.
type KeySource interface {
	Key(ctx context.Context, kid string) (*ecdsa.PublicKey, error)
}

// IAP verifies IAP's signed header.
type IAP struct {
	Keys KeySource
	// Audience is the backend service's audience:
	// /projects/PROJECT_NUMBER/global/backendServices/SERVICE_ID.
	Audience string
	// HostedDomain, if set, must equal the assertion's hd claim (the
	// Google Workspace domain), refusing consumer and other-domain
	// accounts even if IAP's access policy were too broad.
	HostedDomain string
	Now          func() time.Time
}

// leeway absorbs clock skew between Google and us.
const leeway = 30 * time.Second

// Authenticate implements Authenticator.
func (v *IAP) Authenticate(ctx context.Context, md metadata.MD) (Staff, error) {
	vals := md.Get(IAPHeader)
	if len(vals) != 1 || vals[0] == "" {
		return Staff{}, ErrUnauthenticated
	}
	return v.Verify(ctx, vals[0])
}

// Verify checks an assertion: ES256 signature by a current IAP key,
// issuer, audience, expiry, issued-at, and a usable e-mail.
func (v *IAP) Verify(ctx context.Context, assertion string) (Staff, error) {
	if v.Audience == "" || v.Keys == nil {
		return Staff{}, ErrUnauthenticated // misconfigured: fail closed
	}
	now := time.Now
	if v.Now != nil {
		now = v.Now
	}
	var claims struct {
		Email string `json:"email"`
		HD    string `json:"hd"`
		jwt.RegisteredClaims
	}
	_, err := jwt.ParseWithClaims(assertion, &claims, func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		if kid == "" {
			return nil, ErrUnauthenticated
		}
		return v.Keys.Key(ctx, kid)
	},
		jwt.WithValidMethods([]string{"ES256"}), // pin the algorithm: never trust the header's choice
		jwt.WithIssuer(IAPIssuer),
		jwt.WithAudience(v.Audience),
		jwt.WithExpirationRequired(),
		jwt.WithIssuedAt(),
		jwt.WithLeeway(leeway),
		jwt.WithTimeFunc(now),
	)
	if err != nil {
		return Staff{}, ErrUnauthenticated
	}
	if claims.IssuedAt == nil || claims.Subject == "" {
		return Staff{}, ErrUnauthenticated
	}
	if v.HostedDomain != "" && !strings.EqualFold(claims.HD, v.HostedDomain) {
		return Staff{}, ErrUnauthenticated
	}
	email, ok := plainEmail(claims.Email)
	if !ok {
		return Staff{}, ErrUnauthenticated
	}
	return Staff{Email: email, Subject: claims.Subject}, nil
}

// Dev is the local-development stand-in for IAP: every request is
// Default, or whoever the x-dev-staff-email header names. Never enable it
// where real customers exist; main refuses it alongside IAP settings and
// the prod overlay check refuses STAFF_DEV_IDENTITY.
type Dev struct {
	Default string
}

// Authenticate implements Authenticator.
func (d Dev) Authenticate(_ context.Context, md metadata.MD) (Staff, error) {
	who := d.Default
	if v := md.Get(DevHeader); len(v) == 1 && v[0] != "" {
		who = v[0]
	}
	email, ok := plainEmail(who)
	if !ok {
		return Staff{}, ErrUnauthenticated
	}
	return Staff{Email: email, Subject: "dev:" + email}, nil
}

func plainEmail(s string) (string, bool) {
	addr, err := mail.ParseAddress(s)
	if err != nil || addr.Name != "" || addr.Address != s {
		return "", false
	}
	return strings.ToLower(addr.Address), true
}

// JWKSKeys fetches and caches IAP's JWK set. Keys are refreshed after TTL;
// a key ID we have not seen triggers a refresh (Google rotates keys), but
// at most once per MinRefresh so a stream of forged key IDs cannot turn
// us into a request amplifier. If Google is unreachable, keys already
// cached keep working; with no key, verification fails (closed).
type JWKSKeys struct {
	URL        string
	Client     *http.Client
	TTL        time.Duration
	MinRefresh time.Duration
	Now        func() time.Time

	mu        sync.Mutex
	keys      map[string]*ecdsa.PublicKey
	fetchedAt time.Time
	triedAt   time.Time
}

// NewJWKSKeys returns a key source for Google's IAP endpoint.
func NewJWKSKeys(url string) *JWKSKeys {
	if url == "" {
		url = IAPKeysURL
	}
	return &JWKSKeys{URL: url, Client: &http.Client{Timeout: 5 * time.Second}, TTL: time.Hour, MinRefresh: time.Minute}
}

// Key implements KeySource.
func (j *JWKSKeys) Key(ctx context.Context, kid string) (*ecdsa.PublicKey, error) {
	now := time.Now
	if j.Now != nil {
		now = j.Now
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	k, known := j.keys[kid]
	if known && now().Sub(j.fetchedAt) < j.TTL {
		return k, nil
	}
	if j.triedAt.IsZero() || now().Sub(j.triedAt) >= j.MinRefresh {
		j.triedAt = now()
		if err := j.refresh(ctx, now()); err != nil && !known {
			return nil, err
		}
	}
	if k, ok := j.keys[kid]; ok {
		return k, nil
	}
	return nil, errors.New("staffauth: unknown key id")
}

// Prime fetches the keys once, so a configuration problem shows at
// startup rather than on the first staff request.
func (j *JWKSKeys) Prime(ctx context.Context) error {
	now := time.Now
	if j.Now != nil {
		now = j.Now
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.triedAt = now()
	return j.refresh(ctx, now())
}

func (j *JWKSKeys) refresh(ctx context.Context, now time.Time) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, j.URL, nil)
	if err != nil {
		return err
	}
	resp, err := j.Client.Do(req)
	if err != nil {
		return fmt.Errorf("staffauth: fetch iap keys: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("staffauth: fetch iap keys: status %d", resp.StatusCode)
	}
	keys, err := ParseJWKS(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	j.keys, j.fetchedAt = keys, now
	return nil
}

// ParseJWKS reads a JWK set and keeps its P-256 (ES256) keys. A set with
// none is an error: replacing good keys with nothing would lock staff out
// for no reason.
func ParseJWKS(r io.Reader) (map[string]*ecdsa.PublicKey, error) {
	var body struct {
		Keys []struct {
			Kid string `json:"kid"`
			Kty string `json:"kty"`
			Crv string `json:"crv"`
			Alg string `json:"alg"`
			X   string `json:"x"`
			Y   string `json:"y"`
		} `json:"keys"`
	}
	if err := json.NewDecoder(r).Decode(&body); err != nil {
		return nil, fmt.Errorf("staffauth: decode iap keys: %w", err)
	}
	keys := make(map[string]*ecdsa.PublicKey, len(body.Keys))
	for _, k := range body.Keys {
		if k.Kty != "EC" || k.Crv != "P-256" || (k.Alg != "" && k.Alg != "ES256") || k.Kid == "" {
			continue
		}
		x, err1 := base64.RawURLEncoding.DecodeString(k.X)
		y, err2 := base64.RawURLEncoding.DecodeString(k.Y)
		if err1 != nil || err2 != nil || len(x) != 32 || len(y) != 32 {
			continue
		}
		// ParseUncompressedPublicKey checks the point is on the curve.
		pub, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), append(append([]byte{4}, x...), y...))
		if err != nil {
			continue
		}
		keys[k.Kid] = pub
	}
	if len(keys) == 0 {
		return nil, errors.New("staffauth: no usable ES256 keys in the iap key set")
	}
	return keys, nil
}
