package regulatory

import (
	"context"
	"errors"
	"testing"
	"time"
)

func obligation(due time.Time) Obligation {
	return Obligation{ID: "tfr-eu-2023-1113", Version: 1, Jurisdiction: "EU", Authority: "European Union", Title: "Transfer information", Summary: "Keep payer and payee information with transfers.", SourceURL: "https://eur-lex.europa.eu/example", EffectiveAt: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC), ReviewDueAt: due, Owner: "compliance", Status: StatusOpen, CreatedAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}
}

func TestMemStore_VersionedAndAppendOnly(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	s := NewMemStore()
	o := obligation(now.Add(-time.Hour))
	if err := s.Put(ctx, o); err != nil {
		t.Fatal(err)
	}
	if err := s.Put(ctx, o); !errors.Is(err, ErrExists) {
		t.Fatalf("duplicate = %v", err)
	}
	if err := s.AddEvent(ctx, Event{ObligationID: o.ID, Version: o.Version, Status: StatusAtRisk, Note: "owner review overdue", Actor: "compliance-lead", At: now}); err != nil {
		t.Fatal(err)
	}
	due, err := s.Due(ctx, now, 10)
	if err != nil || len(due) != 1 {
		t.Fatalf("due = %+v, %v", due, err)
	}
	if _, ok, _ := s.Get(ctx, o.ID, 2); ok {
		t.Fatal("unregistered obligation version returned")
	}
}

func TestValidate_RequiresHTTPSAndReviewWindow(t *testing.T) {
	o := obligation(time.Now().UTC())
	o.SourceURL = "http://example.test"
	if !errors.Is(Validate(o), ErrInvalid) {
		t.Fatal("http source accepted")
	}
	o = obligation(time.Now().UTC().Add(-time.Hour))
	o.ReviewDueAt = o.EffectiveAt.Add(-time.Hour)
	if !errors.Is(Validate(o), ErrInvalid) {
		t.Fatal("review before effective date accepted")
	}
}
