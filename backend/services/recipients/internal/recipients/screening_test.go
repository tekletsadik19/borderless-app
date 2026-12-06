package recipients

import (
	"context"
	"errors"
	"testing"
)

type fakeScreener struct {
	outcome ScreeningOutcome
	err     error
	got     []string
}

func (f *fakeScreener) ScreenBeneficiary(_ context.Context, owner, id, name string) (ScreeningOutcome, error) {
	f.got = append(f.got, owner+"|"+id+"|"+name)
	return f.outcome, f.err
}

func TestAdd_ScreensTheConfirmedName(t *testing.T) {
	for _, tc := range []struct {
		name    string
		screen  fakeScreener
		wantErr error
		saved   bool
	}{
		{"clear is saved", fakeScreener{outcome: ScreeningClear}, nil, true},
		{"possible match is saved (payouts held by compliance)", fakeScreener{outcome: ScreeningReview}, nil, true},
		{"hit is refused", fakeScreener{outcome: ScreeningHit}, ErrNotAllowed, false},
		{"screening down is refused", fakeScreener{err: ErrScreeningUnavailable}, ErrScreeningUnavailable, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, store, _ := newService()
			scr := tc.screen
			svc.Screening = &scr
			r, err := svc.Add(context.Background(), "u1", RailTelebirr, "0911223344", "", "Mom", "tigist alemu")
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Add err = %v, want %v", err, tc.wantErr)
			}
			// The partner's spelling is what gets screened, for the saved ID.
			if len(scr.got) != 1 || scr.got[0] != "u1|r1|Tigist Alemu" {
				t.Fatalf("screened %q", scr.got)
			}
			list, _ := store.List(context.Background(), "u1")
			if (len(list) == 1) != tc.saved {
				t.Fatalf("saved recipients = %d, want saved=%v", len(list), tc.saved)
			}
			if tc.saved && r.ID != "r1" {
				t.Fatalf("recipient = %+v", r)
			}
		})
	}
}

// A duplicate never reaches compliance.
func TestAdd_DuplicateIsNotScreened(t *testing.T) {
	svc, _, _ := newService()
	scr := &fakeScreener{}
	svc.Screening = scr
	if _, err := svc.Add(context.Background(), "u1", RailTelebirr, "0911223344", "", "Mom", "Tigist Alemu"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Add(context.Background(), "u1", RailTelebirr, "911223344", "", "Mom", "Tigist Alemu"); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("err = %v", err)
	}
	if len(scr.got) != 1 {
		t.Fatalf("screened %d times, want 1", len(scr.got))
	}
}
