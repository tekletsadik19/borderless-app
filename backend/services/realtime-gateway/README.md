# realtime-gateway

WebSocket delivery for Chat Pay (and any future live event). Apps connect to `GET /ws`
(port 8081) with `Authorization: Bearer <access token>`; services push with the internal
gRPC `RealtimeService.Publish` (port 8080).

## Behaviour

- **Auth**: the token is checked with identity-auth *before* the upgrade. No token or an
  inactive one: 401, no socket. Identity down: 503 (fails closed). A live socket is rechecked
  every 5 minutes and closed when the session is revoked; an identity outage does not drop
  live sessions.
- **Frames** are JSON text: `{"type":"chat.message","data":{...}}`. The app sends nothing we act on.
- **Heartbeat**: server ping every 25 s, 10 s to answer, so dead sockets and NAT drops are noticed.
- **Back-pressure**: each connection has a 32-event queue. A publisher never blocks; a client
  that cannot keep up is closed ("slow consumer"). At most 5 connections per person (oldest closed).
- **Reconnect** is the client's job (back off, reconnect, then `ListMessages(after_seq)` for what was
  missed). Delivery is best effort, at most once per open connection; the owning service is the
  source of truth, so nothing is lost by a dropped event.

## Limits / not done

- **One replica.** Connections live in this process. Scaling out needs a shared pub/sub (Redis or
  similar) so `Publish` reaches whichever replica holds the socket. The manifest pins `replicas: 1`.
- Public route: `/ws` on the API gateway/ingress still has to point at this service's port 8081
  (WebSocket upgrade, long idle timeout). No ingress change is made here.
- Tokens are sent in the `Authorization` header only (fine for the native app, not for browsers).
- iOS: `StubChatPayClient`'s polling is not yet replaced with a WebSocket client (#40, app side).
- Push when a member is offline needs a notifications kind (#25).

Tests: `go test -race ./internal/...` (real WebSocket round trips, revocation, slow consumer, outage).
