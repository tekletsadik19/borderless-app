// Package server is the realtime-gateway: a WebSocket endpoint for the apps and
// an internal gRPC Publish for the services.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	realtimev1 "github.com/borderless/backend/gen/go/realtime/v1"
	"github.com/borderless/backend/libs/bearerauth"
	"github.com/borderless/backend/services/realtime-gateway/internal/hub"
)

// Timings. Heartbeats keep a dead connection from lingering and keep idle
// mobile networks (NATs) from dropping a quiet socket.
const (
	PingEvery     = 25 * time.Second
	PongWithin    = 10 * time.Second
	WriteTimeout  = 10 * time.Second
	RecheckEvery  = 5 * time.Minute
	MaxEventBytes = 64 << 10
)

// Gateway serves both faces.
type Gateway struct {
	realtimev1.UnimplementedRealtimeServiceServer
	Hub    *hub.Hub
	Auth   bearerauth.Introspector
	Logger *slog.Logger
	// Overridable for tests.
	PingEvery, PongWithin, RecheckEvery time.Duration
}

func (g *Gateway) ping() time.Duration  { return orDefault(g.PingEvery, PingEvery) }
func (g *Gateway) pong() time.Duration  { return orDefault(g.PongWithin, PongWithin) }
func (g *Gateway) check() time.Duration { return orDefault(g.RecheckEvery, RecheckEvery) }
func orDefault(v, d time.Duration) time.Duration {
	if v > 0 {
		return v
	}
	return d
}

// Publish implements realtimev1.RealtimeServiceServer.
func (g *Gateway) Publish(_ context.Context, r *realtimev1.PublishRequest) (*realtimev1.PublishResponse, error) {
	if len(r.GetUserIds()) == 0 || r.GetEventType() == "" || len(r.GetPayload()) > MaxEventBytes || !json.Valid(r.GetPayload()) {
		return nil, status.Error(codes.InvalidArgument, "user_ids, event_type and a JSON payload of up to 64 KiB are required")
	}
	frame, err := json.Marshal(struct {
		Type string          `json:"type"`
		Data json.RawMessage `json:"data"`
	}{r.GetEventType(), r.GetPayload()})
	if err != nil {
		return nil, status.Error(codes.Internal, "could not frame the event")
	}
	return &realtimev1.PublishResponse{Delivered: int32(g.Hub.Deliver(r.GetUserIds(), frame))}, nil // #nosec G115 -- bounded by connection count
}

// ServeWS is the apps' endpoint. The bearer token is checked with identity-auth
// before the upgrade, so an unauthenticated client never gets a socket, and again
// every few minutes so a revoked session loses it.
func (g *Gateway) ServeWS(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	if token == "" {
		http.Error(w, "missing bearer token", http.StatusUnauthorized)
		return
	}
	user, active, err := g.Auth.Introspect(r.Context(), token)
	if err != nil {
		http.Error(w, "could not verify the session", http.StatusServiceUnavailable) // fail closed
		return
	}
	if !active || user == "" {
		http.Error(w, "invalid or revoked token", http.StatusUnauthorized)
		return
	}
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: nil})
	if err != nil {
		return // Accept already wrote the response
	}
	ws.SetReadLimit(4 << 10)

	ctx, cancel := context.WithCancel(r.Context())
	var once sync.Once
	closeWith := func(reason string) {
		once.Do(func() {
			cancel()
			_ = ws.Close(websocket.StatusPolicyViolation, reason)
		})
	}
	c := &hub.Conn{User: user, Out: make(chan []byte, hub.QueueSize), Close: closeWith}
	g.Hub.Add(c)
	defer func() { g.Hub.Remove(c); closeWith("bye") }()

	// Reader: the app sends nothing we act on, but reading is what lets the
	// library process pongs and notice a close.
	go func() {
		defer cancel()
		for {
			if _, _, err := ws.Read(ctx); err != nil {
				return
			}
		}
	}()

	ping, recheck := time.NewTicker(g.ping()), time.NewTicker(g.check())
	defer ping.Stop()
	defer recheck.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case frame := <-c.Out:
			wctx, wcancel := context.WithTimeout(ctx, WriteTimeout)
			err := ws.Write(wctx, websocket.MessageText, frame)
			wcancel()
			if err != nil {
				return
			}
		case <-ping.C:
			pctx, pcancel := context.WithTimeout(ctx, g.pong())
			err := ws.Ping(pctx)
			pcancel()
			if err != nil {
				g.Logger.Debug("no pong; closing", "user", user)
				return
			}
		case <-recheck.C:
			// Only a definite "no" ends the session; an identity outage must
			// not disconnect everyone.
			if _, ok, err := g.Auth.Introspect(ctx, token); err == nil && !ok {
				closeWith("session ended")
				return
			} else if err != nil && !errors.Is(err, context.Canceled) {
				g.Logger.Warn("could not recheck a session", "error", err)
			}
		}
	}
}
