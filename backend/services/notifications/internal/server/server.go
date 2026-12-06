// Package server is the notifications gRPC surface (internal only).
package server

import (
	"context"
	"errors"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	notificationsv1 "github.com/borderless/backend/gen/go/notifications/v1"
	"github.com/borderless/backend/services/notifications/internal/notify"
)

// Server implements notificationsv1.NotificationsServiceServer.
type Server struct {
	notificationsv1.UnimplementedNotificationsServiceServer
	Svc   *notify.Service
	Store notify.Store
}

var _ notificationsv1.NotificationsServiceServer = (*Server)(nil)

var kinds = map[notificationsv1.Kind]notify.Kind{
	notificationsv1.Kind_KIND_TRANSFER_COMPLETED:  notify.TransferCompleted,
	notificationsv1.Kind_KIND_TRANSFER_FAILED:     notify.TransferFailed,
	notificationsv1.Kind_KIND_TRANSFER_HELD:       notify.TransferHeld,
	notificationsv1.Kind_KIND_SECURITY_NEW_DEVICE: notify.SecurityNewDevice,
	notificationsv1.Kind_KIND_RATE_ALERT:          notify.RateAlert,
	notificationsv1.Kind_KIND_RECURRING_SKIPPED:   notify.RecurringSkipped,
}

var results = map[notify.Status]notificationsv1.Result{
	notify.Sent:       notificationsv1.Result_RESULT_SENT,
	notify.Deferred:   notificationsv1.Result_RESULT_DEFERRED,
	notify.Suppressed: notificationsv1.Result_RESULT_SUPPRESSED,
	notify.NoDevice:   notificationsv1.Result_RESULT_NO_DEVICE,
	notify.Failed:     notificationsv1.Result_RESULT_FAILED,
	"CLAIMED":         notificationsv1.Result_RESULT_DEFERRED, // being handled right now
}

// Notify implements the RPC.
func (s *Server) Notify(ctx context.Context, req *notificationsv1.NotifyRequest) (*notificationsv1.NotifyResponse, error) {
	kind, ok := kinds[req.GetKind()]
	if !ok {
		return nil, status.Error(codes.InvalidArgument, "kind is required")
	}
	st, dup, err := s.Svc.Notify(ctx, req.GetEventId(), req.GetUserId(), kind, req.GetParams())
	if errors.Is(err, notify.ErrInvalid) {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	if err != nil {
		return nil, status.Error(codes.Internal, "notify")
	}
	return &notificationsv1.NotifyResponse{Result: results[st], Duplicate: dup}, nil
}

// RegisterDevice implements the RPC.
func (s *Server) RegisterDevice(ctx context.Context, req *notificationsv1.RegisterDeviceRequest) (*notificationsv1.RegisterDeviceResponse, error) {
	var platform notify.Platform
	switch req.GetPlatform() {
	case notificationsv1.Platform_PLATFORM_IOS:
		platform = notify.IOS
	case notificationsv1.Platform_PLATFORM_ANDROID:
		platform = notify.Android
	default:
		return nil, status.Error(codes.InvalidArgument, "platform is required")
	}
	token := strings.TrimSpace(req.GetToken())
	if req.GetUserId() == "" || token == "" || len(token) > 512 {
		return nil, status.Error(codes.InvalidArgument, "user_id and a token of at most 512 characters are required")
	}
	if err := s.Store.AddDevice(ctx, notify.Device{UserID: req.GetUserId(), Platform: platform, Token: token}); err != nil {
		return nil, status.Error(codes.Internal, "register device")
	}
	return &notificationsv1.RegisterDeviceResponse{}, nil
}

// UnregisterDevice implements the RPC.
func (s *Server) UnregisterDevice(ctx context.Context, req *notificationsv1.UnregisterDeviceRequest) (*notificationsv1.UnregisterDeviceResponse, error) {
	if req.GetUserId() == "" || req.GetToken() == "" {
		return nil, status.Error(codes.InvalidArgument, "user_id and token are required")
	}
	if err := s.Store.RemoveDevice(ctx, req.GetUserId(), req.GetToken()); err != nil {
		return nil, status.Error(codes.Internal, "unregister device")
	}
	return &notificationsv1.UnregisterDeviceResponse{}, nil
}

func toProto(p notify.Preferences) *notificationsv1.Preferences {
	// Minutes are validated to 0..1439 (offset to +-14h) before they are stored.
	return &notificationsv1.Preferences{
		Locale:            string(p.Locale),
		PushEnabled:       p.PushEnabled,
		QuietStartMinutes: int32(p.QuietStart), // #nosec G115 -- validated range
		QuietEndMinutes:   int32(p.QuietEnd),   // #nosec G115 -- validated range
		UtcOffsetMinutes:  int32(p.UTCOffset),  // #nosec G115 -- validated range
	}
}

// GetPreferences implements the RPC.
func (s *Server) GetPreferences(ctx context.Context, req *notificationsv1.GetPreferencesRequest) (*notificationsv1.GetPreferencesResponse, error) {
	if req.GetUserId() == "" {
		return nil, status.Error(codes.InvalidArgument, "user_id is required")
	}
	p, err := s.Store.Preferences(ctx, req.GetUserId())
	if err != nil {
		return nil, status.Error(codes.Internal, "get preferences")
	}
	return &notificationsv1.GetPreferencesResponse{Preferences: toProto(p)}, nil
}

// UpdatePreferences implements the RPC.
func (s *Server) UpdatePreferences(ctx context.Context, req *notificationsv1.UpdatePreferencesRequest) (*notificationsv1.UpdatePreferencesResponse, error) {
	in := req.GetPreferences()
	p := notify.Preferences{
		Locale: notify.Locale(in.GetLocale()), PushEnabled: in.GetPushEnabled(),
		QuietStart: int(in.GetQuietStartMinutes()), QuietEnd: int(in.GetQuietEndMinutes()), UTCOffset: int(in.GetUtcOffsetMinutes()),
	}
	if req.GetUserId() == "" || !p.Valid() {
		return nil, status.Error(codes.InvalidArgument, "user_id and valid preferences (locale en, am, om or ti; quiet hours within a day) are required")
	}
	if err := s.Store.SetPreferences(ctx, req.GetUserId(), p); err != nil {
		return nil, status.Error(codes.Internal, "update preferences")
	}
	return &notificationsv1.UpdatePreferencesResponse{Preferences: toProto(p)}, nil
}
