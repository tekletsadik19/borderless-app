package provider

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/golang-jwt/jwt/v5"

	"github.com/borderless/backend/services/notifications/internal/notify"
)

func testKey(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestAPNs_SendsASignedAlertAndMapsDeadTokens(t *testing.T) {
	key := testKey(t)
	var gotPath, gotTopic, gotBody, gotAuth string
	status := http.StatusOK
	respBody := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotTopic, gotAuth = r.URL.Path, r.Header.Get("apns-topic"), r.Header.Get("authorization")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(respBody))
	}))
	defer srv.Close()
	a := &APNs{Endpoint: srv.URL, KeyID: "KEY123", TeamID: "TEAM123", Topic: "com.example.app", Key: key, HTTP: srv.Client()}
	dev := notify.Device{Platform: notify.IOS, Token: "abc123"}

	if err := a.Send(context.Background(), dev, notify.Message{Title: "Hi", Body: "There", Kind: notify.TransferCompleted}); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/3/device/abc123" || gotTopic != "com.example.app" || !strings.Contains(gotBody, `"title":"Hi"`) {
		t.Fatalf("path %q topic %q body %q", gotPath, gotTopic, gotBody)
	}
	// the bearer is a JWT signed by our key naming the team and key
	tok, err := jwt.Parse(strings.TrimPrefix(gotAuth, "bearer "), func(*jwt.Token) (any, error) { return &key.PublicKey, nil }, jwt.WithValidMethods([]string{"ES256"}))
	if err != nil || tok.Header["kid"] != "KEY123" {
		t.Fatalf("token: %v %v", tok, err)
	}
	if c, _ := tok.Claims.(jwt.MapClaims); c["iss"] != "TEAM123" {
		t.Fatalf("claims %v", c)
	}

	status, respBody = http.StatusGone, ""
	if err := a.Send(context.Background(), dev, notify.Message{}); !errors.Is(err, notify.ErrBadToken) {
		t.Fatalf("410: %v", err)
	}
	status, respBody = http.StatusBadRequest, `{"reason":"BadDeviceToken"}`
	if err := a.Send(context.Background(), dev, notify.Message{}); !errors.Is(err, notify.ErrBadToken) {
		t.Fatalf("BadDeviceToken: %v", err)
	}
	status, respBody = http.StatusInternalServerError, `{"reason":"InternalServerError"}`
	if err := a.Send(context.Background(), dev, notify.Message{}); err == nil || errors.Is(err, notify.ErrBadToken) {
		t.Fatalf("500 must be a plain failure: %v", err)
	}
	if err := a.Send(context.Background(), notify.Device{Platform: notify.Android, Token: "x"}, notify.Message{}); err == nil {
		t.Fatal("an Android device must not go through APNs")
	}
}

func TestParseKey(t *testing.T) {
	k := testKey(t)
	der, _ := x509.MarshalPKCS8PrivateKey(k)
	if _, err := ParseKey(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseKey([]byte("nope")); err == nil {
		t.Fatal("garbage accepted")
	}
}

func TestSimulated_DeadTokensAreReported(t *testing.T) {
	if err := (Simulated{}).Send(context.Background(), notify.Device{Token: "dead-1"}, notify.Message{}); !errors.Is(err, notify.ErrBadToken) {
		t.Fatal(err)
	}
	if err := (Simulated{}).Send(context.Background(), notify.Device{Token: "ok"}, notify.Message{}); err != nil {
		t.Fatal(err)
	}
}
