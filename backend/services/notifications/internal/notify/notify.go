package notify

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Platform is a push platform.
type Platform string

// Platforms.
const (
	IOS     Platform = "IOS"
	Android Platform = "ANDROID"
)

// Device is a registered push token.
type Device struct {
	ID       string
	UserID   string
	Platform Platform
	Token    string
}

// Message is what a provider delivers.
type Message struct {
	Title, Body string
	Kind        Kind
}

// ErrBadToken means the provider says the token is no longer valid (the app
// was uninstalled): the device is removed.
var ErrBadToken = errors.New("notify: push token is no longer valid")

// Provider delivers a message to one device (APNs, FCM, or the simulator).
type Provider interface {
	Name() string
	Send(ctx context.Context, d Device, m Message) error
}

// Status of a delivery.
type Status string

// Statuses.
const (
	Sent       Status = "SENT"
	Deferred   Status = "DEFERRED"
	Suppressed Status = "SUPPRESSED"
	NoDevice   Status = "NO_DEVICE"
	Failed     Status = "FAILED"
)

// Delivery is the record of one event for one person.
type Delivery struct {
	EventID   string
	UserID    string
	Kind      Kind
	Params    map[string]string
	Status    Status
	DeliverAt time.Time // when a DEFERRED one is due
}

// Store is the persistence boundary.
type Store interface {
	Preferences(ctx context.Context, userID string) (Preferences, error)
	SetPreferences(ctx context.Context, userID string, p Preferences) error
	// Devices lists a person's active devices.
	Devices(ctx context.Context, userID string) ([]Device, error)
	AddDevice(ctx context.Context, d Device) error
	RemoveDevice(ctx context.Context, userID, token string) error
	// RemoveToken drops a token whatever person holds it (the provider says it is dead).
	RemoveToken(ctx context.Context, token string) error
	// Begin records the event for the person and returns the stored delivery
	// and whether it already existed; a FAILED existing one is reset to be retried.
	Begin(ctx context.Context, d Delivery) (stored Delivery, existed bool, err error)
	Finish(ctx context.Context, eventID, userID string, s Status, provider, detail string) error
	// Defer parks a delivery until at.
	Defer(ctx context.Context, eventID, userID string, at time.Time) error
	// ClaimDue takes up to limit deferred deliveries that are due, so one
	// replica sends each.
	ClaimDue(ctx context.Context, now time.Time, limit int) ([]Delivery, error)
}

// Service sends notifications.
type Service struct {
	Store    Store
	Provider Provider
	Now      func() time.Time
}

// ErrInvalid is returned for a request that cannot be processed.
var ErrInvalid = errors.New("notify: invalid request")

// Notify handles one event for one person, once.
func (s *Service) Notify(ctx context.Context, eventID, userID string, kind Kind, params map[string]string) (Status, bool, error) {
	if strings.TrimSpace(eventID) == "" || strings.TrimSpace(userID) == "" {
		return "", false, fmt.Errorf("%w: event_id and user_id are required", ErrInvalid)
	}
	if !Known(kind) {
		return "", false, fmt.Errorf("%w: unknown kind", ErrInvalid)
	}
	prefs, err := s.Store.Preferences(ctx, userID)
	if err != nil {
		return "", false, err
	}
	if _, ok := Render(kind, prefs.Locale, params); !ok {
		return "", false, fmt.Errorf("%w: a parameter this notification needs is missing", ErrInvalid)
	}

	d, existed, err := s.Store.Begin(ctx, Delivery{EventID: eventID, UserID: userID, Kind: kind, Params: params, Status: Failed})
	if err != nil {
		return "", false, err
	}
	if existed {
		return d.Status, true, nil // handled before: send nothing more
	}

	now := s.Now()
	if !kind.Security() && !prefs.PushEnabled {
		return s.finish(ctx, eventID, userID, Suppressed, "", "push turned off")
	}
	if !kind.Security() {
		if until, quiet := prefs.QuietUntil(now); quiet {
			if err := s.Store.Defer(ctx, eventID, userID, until); err != nil {
				return "", false, err
			}
			return Deferred, false, nil
		}
	}
	return s.deliver(ctx, Delivery{EventID: eventID, UserID: userID, Kind: kind, Params: params}, prefs)
}

func (s *Service) finish(ctx context.Context, eventID, userID string, st Status, provider, detail string) (Status, bool, error) {
	if err := s.Store.Finish(ctx, eventID, userID, st, provider, detail); err != nil {
		return "", false, err
	}
	return st, false, nil
}

// deliver sends to every device the person has.
func (s *Service) deliver(ctx context.Context, d Delivery, prefs Preferences) (Status, bool, error) {
	devices, err := s.Store.Devices(ctx, d.UserID)
	if err != nil {
		return "", false, err
	}
	if len(devices) == 0 {
		return s.finish(ctx, d.EventID, d.UserID, NoDevice, "", "")
	}
	copy_, _ := Render(d.Kind, prefs.Locale, d.Params)
	sent, lastErr := 0, error(nil)
	for _, dev := range devices {
		err := s.Provider.Send(ctx, dev, Message{Title: copy_.Title, Body: copy_.Body, Kind: d.Kind})
		switch {
		case err == nil:
			sent++
		case errors.Is(err, ErrBadToken):
			_ = s.Store.RemoveToken(ctx, dev.Token)
		default:
			lastErr = err
		}
	}
	switch {
	case sent > 0:
		return s.finish(ctx, d.EventID, d.UserID, Sent, s.Provider.Name(), "")
	case lastErr != nil:
		_, _, _ = s.finish(ctx, d.EventID, d.UserID, Failed, s.Provider.Name(), lastErr.Error())
		return Failed, false, nil
	default: // every token was dead
		return s.finish(ctx, d.EventID, d.UserID, NoDevice, s.Provider.Name(), "all tokens invalid")
	}
}

// SendDue sends the deferred notifications whose quiet hours have ended and
// returns how many it handled.
func (s *Service) SendDue(ctx context.Context, limit int) (int, error) {
	due, err := s.Store.ClaimDue(ctx, s.Now(), limit)
	if err != nil {
		return 0, err
	}
	for _, d := range due {
		prefs, err := s.Store.Preferences(ctx, d.UserID)
		if err != nil {
			return 0, err
		}
		if _, _, err := s.deliver(ctx, d, prefs); err != nil {
			return 0, err
		}
	}
	return len(due), nil
}
