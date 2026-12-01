package server

import (
	"context"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	partneradaptersv1 "github.com/borderless/backend/gen/go/partneradapters/v1"
	"github.com/borderless/backend/libs/adapters"
	"github.com/borderless/backend/services/partner-adapters/internal/registry"
	"github.com/borderless/backend/services/partner-adapters/internal/simulated"
)

type downStore struct{ emptyStore }

func (downStore) ActiveScenario(context.Context, string, string, string) (string, bool, error) {
	return simulated.ScenarioDown, true, nil
}

func newNamesServer(store registry.Store) *Server {
	r := &simulated.NameResolver{Registry: store, Latency: simulated.LatencyProfile{Min: time.Millisecond, Max: 2 * time.Millisecond}, NoBaselineFailures: true}
	return &Server{Registry: registry.New(store), RegistryStore: store, Names: r}
}

func TestResolveAccountName(t *testing.T) {
	s := newNamesServer(emptyStore{})
	ctx := context.Background()

	got, err := s.ResolveAccountName(ctx, &partneradaptersv1.ResolveAccountNameRequest{PartnerId: "telebirr", AccountReference: "911223344"})
	if err != nil || !got.GetFound() || got.GetResolvedName() != "Selam Tesfaye" || !got.GetSimulated() {
		t.Fatalf("got %v, %v", got, err)
	}
	got, err = s.ResolveAccountName(ctx, &partneradaptersv1.ResolveAccountNameRequest{PartnerId: "telebirr", AccountReference: "911223300"})
	if err != nil || got.GetFound() {
		t.Fatalf("unknown account: got %v, %v", got, err)
	}
	if _, err := s.ResolveAccountName(ctx, &partneradaptersv1.ResolveAccountNameRequest{PartnerId: "telebirr"}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("missing reference: %v", err)
	}
}

func TestResolveAccountName_PartnerDownIsUnavailable(t *testing.T) {
	s := newNamesServer(downStore{})
	_, err := s.ResolveAccountName(context.Background(), &partneradaptersv1.ResolveAccountNameRequest{PartnerId: "telebirr", AccountReference: "911223344"})
	if status.Code(err) != codes.Unavailable {
		t.Fatalf("err = %v, want Unavailable", err)
	}
}

var _ adapters.AccountNameResolver = (*simulated.NameResolver)(nil)
