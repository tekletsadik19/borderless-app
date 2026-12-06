// Package provider holds the push providers: the simulator (the default, so
// nothing real is sent without credentials) and APNs.
package provider

import (
	"context"
	"log/slog"
	"strings"

	"github.com/borderless/backend/services/notifications/internal/notify"
)

// Simulated records what it would have sent and delivers nothing. A token
// starting "dead-" is reported as invalid, so the removal path can be seen.
type Simulated struct {
	Logger *slog.Logger
}

var _ notify.Provider = Simulated{}

// Name implements notify.Provider.
func (Simulated) Name() string { return "simulated" }

// Send implements notify.Provider.
func (s Simulated) Send(ctx context.Context, d notify.Device, m notify.Message) error {
	if strings.HasPrefix(d.Token, "dead-") {
		return notify.ErrBadToken
	}
	if s.Logger != nil {
		// The text is not logged: it can name a person's recipient.
		s.Logger.InfoContext(ctx, "simulated push", "platform", string(d.Platform), "kind", string(m.Kind))
	}
	return nil
}
