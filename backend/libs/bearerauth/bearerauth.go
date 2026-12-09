// Package bearerauth authenticates the public (mobile-facing) HTTP front of
// a service: it checks the caller's bearer token with identity-auth and
// hands the service the user's ID as x-user-id metadata.
package bearerauth

import (
	"context"
	"strings"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	identityv1 "github.com/borderless/backend/gen/go/identity/v1"
)

// Introspector asks identity-auth whether an access token is valid right
// now (signature, expiry, session not revoked, account not frozen) and,
// if so, who it belongs to.
type Introspector interface {
	Introspect(ctx context.Context, accessToken string) (userID string, active bool, err error)
}

// DetailsIntrospector optionally returns the verified session and device.
type DetailsIntrospector interface {
	IntrospectDetails(ctx context.Context, accessToken string) (userID, sessionID, deviceID string, active bool, err error)
}

// Interceptor is for the public (mobile-facing) HTTP front. It
// turns a verified bearer token into the x-user-id the service trusts.
//
// Whatever x-user-id the caller sent is discarded first: on this path the
// header is only ever set from the introspection result, so a client can
// never act as another user. A missing or inactive token is rejected, and
// an identity outage fails closed (Unavailable), never open.
func Interceptor(in Introspector) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
		md, _ := metadata.FromIncomingContext(ctx)
		md = md.Copy()
		delete(md, "x-user-id")

		var token string
		if v := md.Get("authorization"); len(v) > 0 {
			token = strings.TrimSpace(strings.TrimPrefix(v[0], "Bearer "))
		}
		if token == "" {
			return nil, status.Error(codes.Unauthenticated, "missing bearer token")
		}
		uid, sessionID, deviceID, active, err := introspect(ctx, in, token)
		if err != nil {
			return nil, status.Error(codes.Unavailable, "could not verify the session")
		}
		if !active || uid == "" {
			return nil, status.Error(codes.Unauthenticated, "invalid or revoked token")
		}
		md.Set("x-user-id", uid)
		if sessionID != "" {
			md.Set("x-session-id", sessionID)
		}
		if deviceID != "" {
			md.Set("x-device-id", deviceID)
		}
		return next(metadata.NewIncomingContext(ctx, md), req)
	}
}

func introspect(ctx context.Context, in Introspector, token string) (userID, sessionID, deviceID string, active bool, err error) {
	if detailed, ok := in.(DetailsIntrospector); ok {
		return detailed.IntrospectDetails(ctx, token)
	}
	userID, active, err = in.Introspect(ctx, token)
	return userID, "", "", active, err
}

// Identity implements Introspector against identity-auth's internal
// TokenIntrospectionService.
type Identity struct {
	Client identityv1.TokenIntrospectionServiceClient
}

// Introspect reports who an access token belongs to, and whether it is
// still valid (not expired, revoked or frozen).
func (c Identity) Introspect(ctx context.Context, accessToken string) (string, bool, error) {
	userID, _, _, active, err := c.IntrospectDetails(ctx, accessToken)
	return userID, active, err
}

// IntrospectDetails returns the verified session and bound device context.
func (c Identity) IntrospectDetails(ctx context.Context, accessToken string) (string, string, string, bool, error) {
	r, err := c.Client.IntrospectToken(ctx, &identityv1.IntrospectTokenRequest{AccessToken: accessToken})
	if err != nil {
		return "", "", "", false, err
	}
	return r.GetUserId(), r.GetSessionId(), r.GetDeviceId(), r.GetActive(), nil
}
