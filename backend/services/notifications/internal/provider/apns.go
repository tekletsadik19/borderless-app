package provider

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/borderless/backend/services/notifications/internal/notify"
)

// APNsProduction and APNsSandbox are Apple's push endpoints.
const (
	APNsProduction = "https://api.push.apple.com"
	APNsSandbox    = "https://api.sandbox.push.apple.com"
)

// APNs sends to iOS devices with Apple's token-based authentication: a JWT
// signed with the team's .p8 key, refreshed before Apple's one-hour limit.
// It needs an Apple Developer account's key, which only a person can create.
type APNs struct {
	Endpoint string
	KeyID    string
	TeamID   string
	// Topic is the app's bundle ID.
	Topic string
	Key   *ecdsa.PrivateKey
	HTTP  *http.Client
	Now   func() time.Time

	mu      sync.Mutex
	jwt     string
	jwtTime time.Time
}

var _ notify.Provider = (*APNs)(nil)

// ParseKey reads the PKCS#8 PEM of an APNs .p8 key.
func ParseKey(pemBytes []byte) (*ecdsa.PrivateKey, error) {
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return nil, errors.New("apns: key is not PEM")
	}
	k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("apns: key: %w", err)
	}
	ec, ok := k.(*ecdsa.PrivateKey)
	if !ok {
		return nil, errors.New("apns: key is not an ECDSA key")
	}
	return ec, nil
}

// Name implements notify.Provider.
func (*APNs) Name() string { return "apns" }

func (a *APNs) token() (string, error) {
	now := time.Now
	if a.Now != nil {
		now = a.Now
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.jwt != "" && now().Sub(a.jwtTime) < 40*time.Minute {
		return a.jwt, nil
	}
	t := jwt.NewWithClaims(jwt.SigningMethodES256, jwt.MapClaims{"iss": a.TeamID, "iat": now().Unix()})
	t.Header["kid"] = a.KeyID
	signed, err := t.SignedString(a.Key)
	if err != nil {
		return "", err
	}
	a.jwt, a.jwtTime = signed, now()
	return signed, nil
}

// Send implements notify.Provider. Apple's 410 (Unregistered) and 400
// BadDeviceToken mean the token is dead.
func (a *APNs) Send(ctx context.Context, d notify.Device, m notify.Message) error {
	if d.Platform != notify.IOS {
		return fmt.Errorf("apns: %s device", d.Platform)
	}
	tok, err := a.token()
	if err != nil {
		return err
	}
	payload, _ := json.Marshal(map[string]any{
		"aps":  map[string]any{"alert": map[string]string{"title": m.Title, "body": m.Body}, "sound": "default"},
		"kind": string(m.Kind),
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.Endpoint+"/3/device/"+d.Token, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("authorization", "bearer "+tok)
	req.Header.Set("apns-topic", a.Topic)
	req.Header.Set("apns-push-type", "alert")
	client := a.HTTP
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("apns: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	switch {
	case resp.StatusCode == http.StatusOK:
		return nil
	case resp.StatusCode == http.StatusGone:
		return notify.ErrBadToken
	case resp.StatusCode == http.StatusBadRequest && bytes.Contains(body, []byte("BadDeviceToken")):
		return notify.ErrBadToken
	default:
		return fmt.Errorf("apns: status %d: %s", resp.StatusCode, bytes.TrimSpace(body))
	}
}
