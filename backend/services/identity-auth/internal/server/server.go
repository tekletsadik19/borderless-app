// Package server exposes internal/auth over gRPC: the public
// IdentityService, the internal TokenIntrospectionService, and the
// interceptor that authenticates the RPCs that require a session.
package server

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	identityv1 "github.com/borderless/backend/gen/go/identity/v1"
	"github.com/borderless/backend/services/identity-auth/internal/attest"
	"github.com/borderless/backend/services/identity-auth/internal/auth"
	"github.com/borderless/backend/services/identity-auth/internal/pin"
	"github.com/borderless/backend/services/identity-auth/internal/token"
)

type ctxKey struct{}

// Server implements IdentityService and TokenIntrospectionService.
type Server struct {
	identityv1.UnimplementedIdentityServiceServer
	identityv1.UnimplementedTokenIntrospectionServiceServer

	Auth   *auth.Service
	Logger *slog.Logger
}

var (
	_ identityv1.IdentityServiceServer           = (*Server)(nil)
	_ identityv1.TokenIntrospectionServiceServer = (*Server)(nil)
)

// New returns a Server.
func New(svc *auth.Service, logger *slog.Logger) *Server {
	return &Server{Auth: svc, Logger: logger}
}

// authenticatedMethods require a valid access token; everything else on
// IdentityService is part of the login flow itself.
var authenticatedMethods = map[string]bool{
	identityv1.IdentityService_RegisterDevice_FullMethodName: true,
	identityv1.IdentityService_ListDevices_FullMethodName:    true,
	identityv1.IdentityService_RevokeDevice_FullMethodName:   true,
	identityv1.IdentityService_FreezeAccount_FullMethodName:  true,
	identityv1.IdentityService_ChangePin_FullMethodName:      true,
}

// AuthInterceptor verifies the bearer token (including a live check that
// the session and account are still valid) for authenticated methods and
// stores the claims in the context.
func (s *Server) AuthInterceptor(ctx context.Context, req any, info *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
	if !authenticatedMethods[info.FullMethod] {
		return next(ctx, req)
	}
	md, _ := metadata.FromIncomingContext(ctx)
	var raw string
	if v := md.Get("authorization"); len(v) > 0 {
		raw = strings.TrimSpace(strings.TrimPrefix(v[0], "Bearer "))
	}
	if raw == "" {
		return nil, status.Error(codes.Unauthenticated, "missing bearer token")
	}
	claims, active, err := s.Auth.Introspect(ctx, raw)
	if err != nil {
		return nil, s.mapErr(err)
	}
	if !active {
		return nil, status.Error(codes.Unauthenticated, "invalid or revoked token")
	}
	return next(context.WithValue(ctx, ctxKey{}, claims), req)
}

func claimsFrom(ctx context.Context) (token.Claims, error) {
	c, ok := ctx.Value(ctxKey{}).(token.Claims)
	if !ok {
		return token.Claims{}, status.Error(codes.Unauthenticated, "unauthenticated")
	}
	return c, nil
}

// mapErr translates domain errors into coarse gRPC statuses. Unknown
// errors are logged and returned as an opaque Internal.
func (s *Server) mapErr(err error) error {
	switch {
	case errors.Is(err, auth.ErrInvalidCredentials):
		return status.Error(codes.Unauthenticated, "invalid credentials")
	case errors.Is(err, auth.ErrUnauthenticated):
		return status.Error(codes.Unauthenticated, "unauthenticated")
	case errors.Is(err, auth.ErrLocked), errors.Is(err, auth.ErrTooManyRequests):
		return status.Error(codes.ResourceExhausted, "too many attempts, try again later")
	case errors.Is(err, auth.ErrAccountFrozen):
		return status.Error(codes.PermissionDenied, "account frozen")
	case errors.Is(err, auth.ErrNotFound):
		return status.Error(codes.NotFound, "not found")
	case errors.Is(err, auth.ErrDeviceAlreadyRegistered):
		return status.Error(codes.FailedPrecondition, "device already registered")
	case errors.Is(err, auth.ErrUnsupported):
		return status.Error(codes.Unimplemented, "this sign-in method is not available")
	default:
		s.Logger.Error("internal error", "error", err)
		return status.Error(codes.Internal, "internal error")
	}
}

func session(t auth.Tokens) *identityv1.AuthSession {
	return &identityv1.AuthSession{
		UserId:                      t.UserID,
		AccessToken:                 t.AccessToken,
		AccessTokenExpiresInSeconds: int32(t.AccessExpiresIn / time.Second), //nolint:gosec // bounded by the 10 minute token TTL
		RefreshToken:                t.RefreshToken,
	}
}

func attestation(a *identityv1.DeviceAttestation) attest.Attestation {
	return attest.Attestation{Platform: a.GetPlatform(), Object: a.GetAttestationObject(), PublicKey: a.GetPublicKey()}
}

// RequestOtp implements identityv1.IdentityServiceServer.
func (s *Server) RequestOtp(ctx context.Context, req *identityv1.RequestOtpRequest) (*identityv1.RequestOtpResponse, error) {
	if strings.TrimSpace(req.GetIdentifier()) == "" {
		return nil, status.Error(codes.InvalidArgument, "identifier is required")
	}
	id, after, err := s.Auth.RequestOTP(ctx, req.GetIdentifier())
	if err != nil {
		return nil, s.mapErr(err)
	}
	return &identityv1.RequestOtpResponse{OtpRequestId: id, ResendAfterSeconds: int32(after / time.Second)}, nil //nolint:gosec // bounded cooldown
}

// VerifyOtp implements identityv1.IdentityServiceServer.
func (s *Server) VerifyOtp(ctx context.Context, req *identityv1.VerifyOtpRequest) (*identityv1.VerifyOtpResponse, error) {
	pre, isNew, err := s.Auth.VerifyOTP(ctx, req.GetOtpRequestId(), req.GetCode())
	if err != nil {
		return nil, s.mapErr(err)
	}
	return &identityv1.VerifyOtpResponse{IsNewUser: isNew, PreAuthToken: pre}, nil
}

// VerifyAppleIdentity implements identityv1.IdentityServiceServer.
func (s *Server) VerifyAppleIdentity(ctx context.Context, req *identityv1.VerifyAppleIdentityRequest) (*identityv1.VerifyAppleIdentityResponse, error) {
	pre, isNew, err := s.Auth.VerifyApple(ctx, req.GetIdentityToken(), req.GetNonce())
	if err != nil {
		return nil, s.mapErr(err)
	}
	return &identityv1.VerifyAppleIdentityResponse{IsNewUser: isNew, PreAuthToken: pre}, nil
}

// ResetPin implements identityv1.IdentityServiceServer.
func (s *Server) ResetPin(ctx context.Context, req *identityv1.ResetPinRequest) (*identityv1.ResetPinResponse, error) {
	t, err := s.Auth.ResetPin(ctx, req.GetPreAuthToken(), req.GetNewPin())
	if err != nil {
		return nil, s.mapPinErr(err)
	}
	return &identityv1.ResetPinResponse{Session: session(t)}, nil
}

// SetPin implements identityv1.IdentityServiceServer.
func (s *Server) SetPin(ctx context.Context, req *identityv1.SetPinRequest) (*identityv1.SetPinResponse, error) {
	if req.GetDeviceAttestation() == nil {
		return nil, status.Error(codes.InvalidArgument, "device_attestation is required")
	}
	t, err := s.Auth.SetPin(ctx, auth.SetPinInput{
		PreAuthToken: req.GetPreAuthToken(),
		PIN:          req.GetPin(),
		Language:     int32(req.GetPreferredLanguage()),
		Attestation:  attestation(req.GetDeviceAttestation()),
		DeviceName:   req.GetDeviceAttestation().GetPlatform(),
	})
	if err != nil {
		return nil, s.mapPinErr(err)
	}
	return &identityv1.SetPinResponse{Session: session(t)}, nil
}

// mapPinErr surfaces weak-PIN rejections as InvalidArgument (the client
// needs to tell the user to pick another PIN) and defers to mapErr for
// everything else.
func (s *Server) mapPinErr(err error) error {
	if errors.Is(err, pin.ErrWeak) || errors.Is(err, pin.ErrFormat) {
		return status.Error(codes.InvalidArgument, "PIN must be 6 digits and not trivially guessable")
	}
	return s.mapErr(err)
}

// Login implements identityv1.IdentityServiceServer.
func (s *Server) Login(ctx context.Context, req *identityv1.LoginRequest) (*identityv1.LoginResponse, error) {
	var (
		t   auth.Tokens
		err error
	)
	switch c := req.GetCredential().(type) {
	case *identityv1.LoginRequest_Pin:
		t, err = s.Auth.LoginPIN(ctx, c.Pin.GetPreAuthToken(), c.Pin.GetPin())
	case *identityv1.LoginRequest_Biometric:
		t, err = s.Auth.LoginBiometric(ctx, c.Biometric.GetDeviceId(), c.Biometric.GetChallengeId(), c.Biometric.GetAssertion())
	default:
		return nil, status.Error(codes.InvalidArgument, "credential is required")
	}
	if err != nil {
		return nil, s.mapErr(err)
	}
	return &identityv1.LoginResponse{Session: session(t)}, nil
}

// ChangePin implements identityv1.IdentityServiceServer.
func (s *Server) ChangePin(ctx context.Context, req *identityv1.ChangePinRequest) (*identityv1.ChangePinResponse, error) {
	c, err := claimsFrom(ctx)
	if err != nil {
		return nil, err
	}
	r, err := s.Auth.ChangePin(ctx, c.UserID, c.SessionID, req.GetCurrentPin(), req.GetNewPin())
	if err != nil {
		return nil, s.mapErr(err)
	}
	out := &identityv1.ChangePinResponse{
		AttemptsLeft:      int32(r.AttemptsLeft),             //nolint:gosec // bounded by MaxPinAttempts
		RetryAfterSeconds: int32(r.RetryAfter / time.Second), //nolint:gosec // bounded by the lock duration
	}
	switch r.Status {
	case auth.PinChanged:
		out.Status = identityv1.ChangePinStatus_CHANGE_PIN_STATUS_CHANGED
	case auth.PinWrongCurrent:
		out.Status = identityv1.ChangePinStatus_CHANGE_PIN_STATUS_WRONG_CURRENT_PIN
	case auth.PinLocked:
		out.Status = identityv1.ChangePinStatus_CHANGE_PIN_STATUS_LOCKED
	case auth.PinWeakNew:
		out.Status = identityv1.ChangePinStatus_CHANGE_PIN_STATUS_WEAK_NEW_PIN
	case auth.PinSameAsCurrent:
		out.Status = identityv1.ChangePinStatus_CHANGE_PIN_STATUS_SAME_AS_CURRENT
	}
	return out, nil
}

// CreateLoginChallenge implements identityv1.IdentityServiceServer.
func (s *Server) CreateLoginChallenge(ctx context.Context, req *identityv1.CreateLoginChallengeRequest) (*identityv1.CreateLoginChallengeResponse, error) {
	c, err := s.Auth.CreateLoginChallenge(ctx, req.GetDeviceId())
	if err != nil {
		return nil, s.mapErr(err)
	}
	return &identityv1.CreateLoginChallengeResponse{
		ChallengeId: c.ID, Challenge: c.Bytes, ExpiresInSeconds: int32(auth.LoginChallengeTTL / time.Second),
	}, nil
}

// RefreshToken implements identityv1.IdentityServiceServer.
func (s *Server) RefreshToken(ctx context.Context, req *identityv1.RefreshTokenRequest) (*identityv1.RefreshTokenResponse, error) {
	t, err := s.Auth.Refresh(ctx, req.GetRefreshToken())
	if err != nil {
		return nil, s.mapErr(err)
	}
	return &identityv1.RefreshTokenResponse{Session: session(t)}, nil
}

// RegisterDevice implements identityv1.IdentityServiceServer.
func (s *Server) RegisterDevice(ctx context.Context, req *identityv1.RegisterDeviceRequest) (*identityv1.RegisterDeviceResponse, error) {
	c, err := claimsFrom(ctx)
	if err != nil {
		return nil, err
	}
	id, err := s.Auth.RegisterDevice(ctx, c.UserID, attestation(req.GetDeviceAttestation()), req.GetDeviceDisplayName())
	if err != nil {
		return nil, s.mapErr(err)
	}
	return &identityv1.RegisterDeviceResponse{DeviceId: id}, nil
}

// ListDevices implements identityv1.IdentityServiceServer.
func (s *Server) ListDevices(ctx context.Context, _ *identityv1.ListDevicesRequest) (*identityv1.ListDevicesResponse, error) {
	c, err := claimsFrom(ctx)
	if err != nil {
		return nil, err
	}
	devs, err := s.Auth.ListDevices(ctx, c.UserID)
	if err != nil {
		return nil, s.mapErr(err)
	}
	out := make([]*identityv1.Device, 0, len(devs))
	for _, d := range devs {
		out = append(out, &identityv1.Device{
			DeviceId: d.ID, DisplayName: d.DisplayName, Platform: d.Platform,
			LastSeenAt: d.LastSeenAt.UTC().Format(time.RFC3339), IsCurrentDevice: d.ID == c.DeviceID,
		})
	}
	return &identityv1.ListDevicesResponse{Devices: out}, nil
}

// RevokeDevice implements identityv1.IdentityServiceServer.
func (s *Server) RevokeDevice(ctx context.Context, req *identityv1.RevokeDeviceRequest) (*identityv1.RevokeDeviceResponse, error) {
	c, err := claimsFrom(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.Auth.RevokeDevice(ctx, c.UserID, req.GetDeviceId()); err != nil {
		return nil, s.mapErr(err)
	}
	return &identityv1.RevokeDeviceResponse{}, nil
}

// FreezeAccount implements identityv1.IdentityServiceServer.
func (s *Server) FreezeAccount(ctx context.Context, req *identityv1.FreezeAccountRequest) (*identityv1.FreezeAccountResponse, error) {
	c, err := claimsFrom(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.Auth.Freeze(ctx, c.UserID); err != nil {
		return nil, s.mapErr(err)
	}
	s.Logger.Warn("account frozen", "user_id", c.UserID, "reason", req.GetReason())
	return &identityv1.FreezeAccountResponse{}, nil
}

// IntrospectToken implements identityv1.TokenIntrospectionServiceServer.
func (s *Server) IntrospectToken(ctx context.Context, req *identityv1.IntrospectTokenRequest) (*identityv1.IntrospectTokenResponse, error) {
	c, active, err := s.Auth.Introspect(ctx, req.GetAccessToken())
	if err != nil {
		return nil, s.mapErr(err)
	}
	if !active {
		return &identityv1.IntrospectTokenResponse{Active: false}, nil
	}
	return &identityv1.IntrospectTokenResponse{
		Active: true, UserId: c.UserID, SessionId: c.SessionID, DeviceId: c.DeviceID,
		ExpiresAt: c.ExpiresAt.UTC().Format(time.RFC3339),
	}, nil
}
