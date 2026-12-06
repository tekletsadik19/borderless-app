package screening

import (
	"context"
	"testing"
	"time"
)

func seedSubjects(t *testing.T, svc *Service) {
	t.Helper()
	ctx := context.Background()
	for _, id := range []string{"u1", "u2", "u3"} {
		if _, err := svc.ScreenCustomer(ctx, Subject{ID: id, FullName: "Customer " + id}); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"r1", "r2"} {
		if _, err := svc.ScreenBeneficiary(ctx, Subject{ID: id, OwnerUserID: "u1", FullName: "Beneficiary " + id}); err != nil {
			t.Fatal(err)
		}
	}
}

// The daily re-screen runs once per subject per day however many ticks
// fire, and uses each kind's dataset.
func TestScheduler_DailyRescreenIsIdempotentPerDay(t *testing.T) {
	svc, store, scr, _ := newTestService()
	seedSubjects(t, svc)
	sched := &Scheduler{Service: svc, Locker: &fixedLocker{}, Batch: 2}

	rep, err := sched.Tick(context.Background())
	if err != nil || !rep.Ran || rep.Rescreened != 5 {
		t.Fatalf("first tick = %+v, %v", rep, err)
	}
	rep, err = sched.Tick(context.Background())
	if err != nil || rep.Rescreened != 0 {
		t.Fatalf("second tick = %+v, %v; want nothing left today", rep, err)
	}
	if n := store.count(TriggerDaily); n != 5 {
		t.Fatalf("daily screenings = %d, want 5", n)
	}
	for _, s := range store.screenings {
		if s.Trigger == TriggerDaily && s.Dataset != svc.Datasets.For(s.Subject.Kind) {
			t.Fatalf("%s screened against %s", s.Subject.Kind, s.Dataset)
		}
	}
	if _, ok := store.lists["sanctions"]; !ok {
		t.Fatal("the tick did not record the list version")
	}
	_ = scr

	// The next day everyone is due again.
	svc.Now = func() time.Time { return testNow.Add(24 * time.Hour) }
	if rep, _ := sched.Tick(context.Background()); rep.Rescreened != 5 {
		t.Fatalf("next day = %+v", rep)
	}
}

// A tick that fails halfway leaves the rest for the next one.
func TestScheduler_ResumesAfterProviderFailure(t *testing.T) {
	svc, store, scr, _ := newTestService()
	seedSubjects(t, svc)
	scr.calls = 0
	scr.failAt = 2 // the second batch fails
	sched := &Scheduler{Service: svc, Locker: &fixedLocker{}, Batch: 2}

	rep, err := sched.Tick(context.Background())
	if err == nil || rep.Rescreened != 2 {
		t.Fatalf("failing tick = %+v, %v", rep, err)
	}
	rep, err = sched.Tick(context.Background())
	if err != nil || rep.Rescreened != 3 {
		t.Fatalf("resumed tick = %+v, %v", rep, err)
	}
	if n := store.count(TriggerDaily); n != 5 {
		t.Fatalf("daily screenings = %d, want 5", n)
	}
}

func TestScheduler_SkipsWhenAnotherReplicaHoldsTheLock(t *testing.T) {
	svc, store, _, _ := newTestService()
	seedSubjects(t, svc)
	rep, err := (&Scheduler{Service: svc, Locker: &fixedLocker{held: true}}).Tick(context.Background())
	if err != nil || rep.Ran || store.count(TriggerDaily) != 0 {
		t.Fatalf("tick = %+v, %v", rep, err)
	}
}

// A daily hit on a subject opens a case that then holds its transfers.
func TestScheduler_DailyHitOpensCase(t *testing.T) {
	svc, store, scr, _ := newTestService()
	seedSubjects(t, svc)
	scr.scores["Beneficiary r2"] = 0.96 // newly listed overnight
	if _, err := (&Scheduler{Service: svc, Locker: &fixedLocker{}}).Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	cases, _ := store.BlockingCases(context.Background(), []SubjectRef{{Kind: KindBeneficiary, ID: "r2"}})
	if len(cases) != 1 || cases[0].Severity != OutcomeHit {
		t.Fatalf("cases = %+v", cases)
	}
}
