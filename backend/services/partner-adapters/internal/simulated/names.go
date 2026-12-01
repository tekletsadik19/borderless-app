package simulated

import (
	"context"
	"strings"
	"time"

	"github.com/borderless/backend/libs/adapters"
	"github.com/borderless/backend/services/partner-adapters/internal/registry"
)

// simulatedHolders are the names the simulated payout partners have on
// record. Kept identical to the iOS StubRecipientsClient so the app behaves
// the same against the stub and the real (simulated) backend.
var simulatedHolders = []string{"Abebe Kebede", "Selam Tesfaye", "Tigist Alemu", "Dawit Bekele", "Hana Girma", "Yonas Haile", "Meron Assefa"}

// NameResolver is the simulated AccountNameResolver. The same reference
// always resolves to the same holder; references with fewer than nine
// digits, or ending in "00", are unknown accounts so the not-found path
// can be exercised. A forced DOWN scenario on the PAYOUT capability makes
// the lookup fail like the partner itself would.
type NameResolver struct {
	Registry           registry.Store
	Latency            LatencyProfile
	NoBaselineFailures bool
}

// NewNameResolver returns a NameResolver with a short latency (a name
// lookup is a quick read, not a payment).
func NewNameResolver(store registry.Store) *NameResolver {
	return &NameResolver{Registry: store, Latency: LatencyProfile{Min: 100 * time.Millisecond, Max: 400 * time.Millisecond}}
}

var _ adapters.AccountNameResolver = (*NameResolver)(nil)

// ResolveAccountName implements adapters.AccountNameResolver.
func (r *NameResolver) ResolveAccountName(ctx context.Context, req adapters.AccountNameRequest) (adapters.AccountNameResult, error) {
	if err := resolveOutcomeRate(ctx, r.Registry, registry.CapabilityPayout, req.PartnerID, req.AccountRef, r.Latency, baselineRate(r.NoBaselineFailures)); err != nil {
		return adapters.AccountNameResult{}, err
	}
	name, ok := SimulatedHolder(req.AccountRef)
	return adapters.AccountNameResult{Found: ok, Name: name, Simulated: true}, nil
}

// SimulatedHolder is the deterministic name behind a simulated account.
func SimulatedHolder(accountRef string) (string, bool) {
	var digits strings.Builder
	sum := 0
	for _, c := range accountRef {
		if c >= '0' && c <= '9' {
			digits.WriteRune(c)
			sum += int(c - '0')
		}
	}
	d := digits.String()
	if len(d) < 9 || strings.HasSuffix(d, "00") {
		return "", false
	}
	return simulatedHolders[sum%len(simulatedHolders)], true
}
