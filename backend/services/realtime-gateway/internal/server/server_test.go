package server

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	realtimev1 "github.com/borderless/backend/gen/go/realtime/v1"
	"github.com/borderless/backend/services/realtime-gateway/internal/hub"
)

type fakeAuth struct {
	users  map[string]string // token -> user
	revoke atomic.Bool
	down   atomic.Bool
}

func (f *fakeAuth) Introspect(_ context.Context, token string) (string, bool, error) {
	if f.down.Load() {
		return "", false, errors.New("identity down")
	}
	u, ok := f.users[token]
	return u, ok && !f.revoke.Load(), nil
}

func setup(t *testing.T) (*Gateway, *fakeAuth, string) {
	t.Helper()
	auth := &fakeAuth{users: map[string]string{"tok-amira": "amira", "tok-yonas": "yonas"}}
	gw := &Gateway{Hub: hub.New(), Auth: auth, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), PingEvery: 50 * time.Millisecond, PongWithin: time.Second, RecheckEvery: 50 * time.Millisecond}
	srv := httptest.NewServer(http.HandlerFunc(gw.ServeWS))
	t.Cleanup(srv.Close)
	return gw, auth, "ws" + strings.TrimPrefix(srv.URL, "http")
}

// dial returns the socket, or the HTTP status of the refusal (0 if none).
func dial(t *testing.T, url, token string) (*websocket.Conn, int, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	h := http.Header{}
	if token != "" {
		h.Set("Authorization", "Bearer "+token)
	}
	c, resp, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: h})
	code := 0
	if resp != nil {
		code = resp.StatusCode
		if err != nil { // on success the body is the socket itself
			_ = resp.Body.Close()
		}
	}
	return c, code, err
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	for i := 0; i < 100; i++ {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("condition not reached")
}

func TestUnauthenticatedClientsNeverGetASocket(t *testing.T) {
	_, auth, url := setup(t)
	if _, code, err := dial(t, url, ""); err == nil || code != http.StatusUnauthorized {
		t.Fatalf("no token: %v %v", err, code)
	}
	if _, code, err := dial(t, url, "bogus"); err == nil || code != http.StatusUnauthorized {
		t.Fatalf("bad token: %v %v", err, code)
	}
	auth.down.Store(true)
	if _, code, err := dial(t, url, "tok-amira"); err == nil || code != http.StatusServiceUnavailable {
		t.Fatalf("identity down must fail closed: %v %v", err, code)
	}
}

func TestPublishedEventArrivesOnlyForTheRightUser(t *testing.T) {
	gw, _, url := setup(t)
	amira, _, err := dial(t, url, "tok-amira")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = amira.CloseNow() }()
	yonas, _, err := dial(t, url, "tok-yonas")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = yonas.CloseNow() }()
	waitFor(t, func() bool { return gw.Hub.Count() == 2 })

	res, err := gw.Publish(context.Background(), &realtimev1.PublishRequest{UserIds: []string{"yonas"}, EventType: "chat.message", Payload: []byte(`{"seq":7}`)})
	if err != nil || res.GetDelivered() != 1 {
		t.Fatalf("%v %v", res, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, msg, err := yonas.Read(ctx)
	if err != nil || string(msg) != `{"type":"chat.message","data":{"seq":7}}` {
		t.Fatalf("%q %v", msg, err)
	}
	short, c2 := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer c2()
	if _, got, err := amira.Read(short); err == nil {
		t.Fatalf("amira received yonas's event: %q", got)
	}
}

func TestPublishValidation(t *testing.T) {
	gw, _, _ := setup(t)
	for name, r := range map[string]*realtimev1.PublishRequest{
		"no users":  {EventType: "x", Payload: []byte(`{}`)},
		"no type":   {UserIds: []string{"a"}, Payload: []byte(`{}`)},
		"not json":  {UserIds: []string{"a"}, EventType: "x", Payload: []byte(`nope`)},
		"too large": {UserIds: []string{"a"}, EventType: "x", Payload: []byte(`"` + strings.Repeat("a", MaxEventBytes) + `"`)},
	} {
		if _, err := gw.Publish(context.Background(), r); status.Code(err) != codes.InvalidArgument {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestRevokedSessionLosesItsSocket(t *testing.T) {
	gw, auth, url := setup(t)
	c, _, err := dial(t, url, "tok-amira")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.CloseNow() }()
	waitFor(t, func() bool { return gw.Hub.Count() == 1 })
	auth.revoke.Store(true)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, _, err := c.Read(ctx); err == nil {
		t.Fatal("still connected after revocation")
	}
	waitFor(t, func() bool { return gw.Hub.Count() == 0 })
}

func TestIdentityOutageDoesNotDisconnectEveryone(t *testing.T) {
	gw, auth, url := setup(t)
	c, _, err := dial(t, url, "tok-amira")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.CloseNow() }()
	waitFor(t, func() bool { return gw.Hub.Count() == 1 })
	auth.down.Store(true)
	time.Sleep(300 * time.Millisecond) // several rechecks
	if gw.Hub.Count() != 1 {
		t.Fatal("an identity outage dropped a live session")
	}
}

func TestClosedClientIsRemoved(t *testing.T) {
	gw, _, url := setup(t)
	c, _, err := dial(t, url, "tok-amira")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return gw.Hub.Count() == 1 })
	_ = c.Close(websocket.StatusNormalClosure, "bye")
	waitFor(t, func() bool { return gw.Hub.Count() == 0 })
}
