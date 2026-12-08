package server

import (
	"context"
	"testing"

	privacyv1 "github.com/borderless/backend/gen/go/privacy/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	notificationsv1 "github.com/borderless/backend/gen/go/notifications/v1"
	"github.com/borderless/backend/services/notifications/internal/notify"
)

type memPrefs struct {
	notify.Store
	prefs   map[string]notify.Preferences
	devices []notify.Device
}

func (m *memPrefs) Preferences(_ context.Context, u string) (notify.Preferences, error) {
	if p, ok := m.prefs[u]; ok {
		return p, nil
	}
	return notify.DefaultPreferences(), nil
}
func (m *memPrefs) SetPreferences(_ context.Context, u string, p notify.Preferences) error {
	m.prefs[u] = p
	return nil
}
func (m *memPrefs) AddDevice(_ context.Context, d notify.Device) error {
	m.devices = append(m.devices, d)
	return nil
}

func code(err error) codes.Code { return status.Code(err) }

func TestRegisterDevice_Validation(t *testing.T) {
	s := &Server{Store: &memPrefs{prefs: map[string]notify.Preferences{}}}
	ctx := context.Background()
	for name, req := range map[string]*notificationsv1.RegisterDeviceRequest{
		"no platform": {UserId: "u", Token: "t"},
		"no user":     {Platform: notificationsv1.Platform_PLATFORM_IOS, Token: "t"},
		"no token":    {UserId: "u", Platform: notificationsv1.Platform_PLATFORM_IOS},
	} {
		if _, err := s.RegisterDevice(ctx, req); code(err) != codes.InvalidArgument {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := s.RegisterDevice(ctx, &notificationsv1.RegisterDeviceRequest{UserId: "u", Platform: notificationsv1.Platform_PLATFORM_IOS, Token: " abc "}); err != nil {
		t.Fatal(err)
	}
	if got := s.Store.(*memPrefs).devices; len(got) != 1 || got[0].Token != "abc" {
		t.Fatalf("devices = %+v", got)
	}
}

func TestPreferences_RoundTripAndValidation(t *testing.T) {
	s := &Server{Store: &memPrefs{prefs: map[string]notify.Preferences{}}}
	ctx := context.Background()
	got, err := s.GetPreferences(ctx, &notificationsv1.GetPreferencesRequest{UserId: "u"})
	if err != nil || got.GetPreferences().GetLocale() != "en" || !got.GetPreferences().GetPushEnabled() || got.GetPreferences().GetQuietStartMinutes() != -1 {
		t.Fatalf("defaults: %v %v", got, err)
	}
	set := &notificationsv1.Preferences{Locale: "om", PushEnabled: false, QuietStartMinutes: 22 * 60, QuietEndMinutes: 6 * 60, UtcOffsetMinutes: 180}
	if _, err := s.UpdatePreferences(ctx, &notificationsv1.UpdatePreferencesRequest{UserId: "u", Preferences: set}); err != nil {
		t.Fatal(err)
	}
	got, _ = s.GetPreferences(ctx, &notificationsv1.GetPreferencesRequest{UserId: "u"})
	if got.GetPreferences().GetLocale() != "om" || got.GetPreferences().GetPushEnabled() {
		t.Fatalf("round trip: %v", got)
	}
	bad := &notificationsv1.Preferences{Locale: "klingon", QuietStartMinutes: -1, QuietEndMinutes: -1}
	if _, err := s.UpdatePreferences(ctx, &notificationsv1.UpdatePreferencesRequest{UserId: "u", Preferences: bad}); code(err) != codes.InvalidArgument {
		t.Fatalf("bad locale: %v", err)
	}
}

func TestNotify_RequiresAKind(t *testing.T) {
	s := &Server{}
	if _, err := s.Notify(context.Background(), &notificationsv1.NotifyRequest{EventId: "e", UserId: "u"}); code(err) != codes.InvalidArgument {
		t.Fatalf("%v", err)
	}
}

type shredSpy struct {
	user, reason string
}

func (s *shredSpy) ShredPII(_ context.Context, user, reason string) error {
	s.user, s.reason = user, reason
	return nil
}

func TestPrivacyShredSubjectRequiresToken(t *testing.T) {
	spy := &shredSpy{}
	s := &Privacy{Shredder: spy, Token: "secret"}
	req := &privacyv1.ShredSubjectRequest{SubjectId: "u1", Reason: "retention"}
	if _, err := s.ShredSubject(context.Background(), req); code(err) != codes.PermissionDenied {
		t.Fatalf("without token: %v", err)
	}
	ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("x-borderless-pii-shred-token", "secret"))
	if _, err := s.ShredSubject(ctx, req); err != nil {
		t.Fatal(err)
	}
	if spy.user != "u1" || spy.reason != "retention" {
		t.Fatalf("shred call = %#v", spy)
	}
}
