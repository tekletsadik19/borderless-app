package screening

import (
	"context"
	"errors"
	"testing"
	"time"

	auditv1 "github.com/borderless/backend/gen/go/audit/v1"
	"github.com/borderless/backend/services/compliance/internal/compliance"
)

func TestThresholds_Decide(t *testing.T) {
	th := Thresholds{Hit: 0.90, Review: 0.70}
	for _, tc := range []struct {
		scores []float64
		want   Outcome
	}{
		{nil, OutcomeClear},
		{[]float64{0.69}, OutcomeClear},
		{[]float64{0.70}, OutcomePotentialMatch},
		{[]float64{0.5, 0.89}, OutcomePotentialMatch},
		{[]float64{0.90}, OutcomeHit},
		{[]float64{0.71, 0.99}, OutcomeHit},
	} {
		var m []Match
		for _, s := range tc.scores {
			m = append(m, Match{EntityID: "e", Score: s})
		}
		if got := th.Decide(m); got != tc.want {
			t.Errorf("Decide(%v) = %s, want %s", tc.scores, got, tc.want)
		}
	}
}

func TestThresholds_Validate(t *testing.T) {
	for _, th := range []Thresholds{{Hit: 0.9, Review: 0.9}, {Hit: 0.7, Review: 0.9}, {Hit: 1.1, Review: 0.7}, {Hit: 0.9, Review: 0}} {
		if err := th.Validate(); !errors.Is(err, ErrInvalid) {
			t.Errorf("Validate(%+v) = %v, want ErrInvalid", th, err)
		}
	}
	if err := DefaultThresholds.Validate(); err != nil {
		t.Fatalf("DefaultThresholds invalid: %v", err)
	}
}

func TestNeedsCase(t *testing.T) {
	flagged := []Match{{EntityID: "a", Score: 0.8}, {EntityID: "b", Score: 0.75}}
	if !NeedsCase(flagged, nil) {
		t.Fatal("nothing discounted: needs a case")
	}
	if NeedsCase(flagged, map[string]float64{"a": 0.8, "b": 0.9}) {
		t.Fatal("every match discounted at an equal or higher score: no case")
	}
	if !NeedsCase(flagged, map[string]float64{"a": 0.79, "b": 0.9}) {
		t.Fatal("a scores higher than when discounted: needs a case")
	}
	if !NeedsCase(flagged, map[string]float64{"a": 0.9}) {
		t.Fatal("b was never discounted: needs a case")
	}
}

func TestCleanSubject(t *testing.T) {
	ok := Subject{Kind: KindCustomer, ID: "u1", OwnerUserID: "u1", FullName: "  Abebe   Bikila ", BirthDate: "1932-08-07", Nationality: "ET"}
	got, err := CleanSubject(ok)
	if err != nil || got.FullName != "Abebe Bikila" || got.Nationality != "et" {
		t.Fatalf("CleanSubject = %+v, %v", got, err)
	}
	for name, s := range map[string]Subject{
		"no name":     {Kind: KindCustomer, ID: "u1", OwnerUserID: "u1"},
		"bad date":    {Kind: KindCustomer, ID: "u1", OwnerUserID: "u1", FullName: "A", BirthDate: "07/08/1932"},
		"bad country": {Kind: KindCustomer, ID: "u1", OwnerUserID: "u1", FullName: "A", Nationality: "eth"},
		"no kind":     {ID: "u1", OwnerUserID: "u1", FullName: "A"},
		"no owner":    {Kind: KindBeneficiary, ID: "r1", FullName: "A"},
		"control":     {Kind: KindCustomer, ID: "u1", OwnerUserID: "u1", FullName: "A\x00B"},
	} {
		if _, err := CleanSubject(s); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
}

func TestScreenCustomer_ClearIsRecordedAndAudited(t *testing.T) {
	svc, store, scr, aud := newTestService()
	sc, err := svc.ScreenCustomer(context.Background(), Subject{ID: "u1", FullName: "Abebe Bikila", BirthDate: "1932-08-07", Nationality: "et"})
	if err != nil {
		t.Fatal(err)
	}
	if sc.Outcome != OutcomeClear || sc.CaseID != "" || sc.Dataset != "default" || sc.List.Version != "v1" {
		t.Fatalf("screening = %+v", sc)
	}
	if q := scr.queries[0][0]; q.BirthDate != "1932-08-07" || q.Nationality != "et" {
		t.Fatalf("query = %+v", q)
	}
	if len(aud.entries) != 1 || !store.audited[sc.ID] {
		t.Fatalf("audit entries = %d, audited = %v", len(aud.entries), store.audited[sc.ID])
	}
	e := aud.entries[0]
	if e.GetAction() != "compliance.screening.clear" || e.GetTargetType() != "customer" || e.GetTargetId() != "u1" ||
		e.GetOutcome() != auditv1.Outcome_OUTCOME_SUCCEEDED || e.GetDetails()["list_version"] != "v1" || e.GetRecordId() != sc.AuditRecordID {
		t.Fatalf("audit entry = %+v", e)
	}
}

func TestScreenBeneficiary_HitOpensCaseUsingSanctionsDataset(t *testing.T) {
	svc, _, scr, aud := newTestService()
	scr.scores["Ivan Sanctionov"] = 0.97
	sc, err := svc.ScreenBeneficiary(context.Background(), Subject{ID: "r1", OwnerUserID: "u1", FullName: "Ivan Sanctionov"})
	if err != nil {
		t.Fatal(err)
	}
	if sc.Outcome != OutcomeHit || !sc.CaseOpened || sc.CaseID == "" || sc.Dataset != "sanctions" {
		t.Fatalf("screening = %+v", sc)
	}
	e := aud.entries[0]
	if e.GetAction() != "compliance.screening.hit" || e.GetOutcome() != auditv1.Outcome_OUTCOME_DENIED ||
		e.GetDetails()["case_id"] != sc.CaseID || e.GetDetails()["match_1_entity"] != "E-Ivan Sanctionov" {
		t.Fatalf("audit entry = %+v", e)
	}
}

// Ge'ez names are screened in both scripts, so a list that only has the
// Latin spelling still finds them.
func TestScreen_GeezNameMatchesLatinListing(t *testing.T) {
	svc, _, scr, _ := newTestService()
	scr.scores["Girma Welde"] = 0.95
	sc, err := svc.ScreenBeneficiary(context.Background(), Subject{ID: "r1", OwnerUserID: "u1", FullName: "ግርማ ወልደ"})
	if err != nil {
		t.Fatal(err)
	}
	if sc.Outcome != OutcomeHit {
		t.Fatalf("outcome = %s, want HIT via the transliteration", sc.Outcome)
	}
	if got := scr.queries[0][0].Names; len(got) != 2 || got[1] != "Girma Welde" {
		t.Fatalf("names screened = %q", got)
	}
}

// Fail closed: a provider that cannot answer is never "clear", and
// nothing is recorded as if it had answered.
func TestScreen_ProviderDownIsUnavailable(t *testing.T) {
	svc, store, scr, _ := newTestService()
	scr.err = errors.New("connection refused")
	_, err := svc.ScreenCustomer(context.Background(), Subject{ID: "u1", FullName: "Abebe Bikila"})
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
	if len(store.screenings) != 0 {
		t.Fatal("a failed screening was recorded")
	}
}

// A hit blocks even when the audit log is down; the audit record is
// appended later, under the same record ID.
func TestScreen_HitWithAuditDownStillBlocksAndIsAuditedLater(t *testing.T) {
	svc, store, scr, aud := newTestService()
	scr.scores["Ivan Sanctionov"] = 0.97
	aud.setErr(errAuditDown)
	sc, err := svc.ScreenBeneficiary(context.Background(), Subject{ID: "r1", OwnerUserID: "u1", FullName: "Ivan Sanctionov"})
	if err != nil {
		t.Fatal(err)
	}
	if sc.Effective() != OutcomeHit || store.audited[sc.ID] {
		t.Fatalf("outcome %s, audited %v", sc.Effective(), store.audited[sc.ID])
	}
	cases, _ := store.BlockingCases(context.Background(), []SubjectRef{{Kind: KindBeneficiary, ID: "r1"}})
	if len(cases) != 1 {
		t.Fatalf("blocking cases = %d, want 1", len(cases))
	}

	aud.setErr(nil)
	svc.Now = func() time.Time { return testNow.Add(2 * time.Minute) }
	n, err := svc.FlushAudits(context.Background())
	if err != nil || n != 1 {
		t.Fatalf("FlushAudits = %d, %v", n, err)
	}
	if aud.entries[0].GetRecordId() != sc.AuditRecordID || !store.audited[sc.ID] {
		t.Fatal("the flushed record must reuse the screening's audit record ID")
	}
	if n, _ := svc.FlushAudits(context.Background()); n != 0 {
		t.Fatalf("second flush appended %d", n)
	}
}

func TestScreen_SameSubjectJoinsOpenCase(t *testing.T) {
	svc, store, scr, _ := newTestService()
	scr.scores["Ivan Sanctionov"] = 0.8
	first, _ := svc.ScreenBeneficiary(context.Background(), Subject{ID: "r1", OwnerUserID: "u1", FullName: "Ivan Sanctionov"})
	second, _ := svc.ScreenBeneficiary(context.Background(), Subject{ID: "r1", OwnerUserID: "u1", FullName: "Ivan Sanctionov"})
	if !first.CaseOpened || second.CaseOpened || second.CaseID != first.CaseID {
		t.Fatalf("first %+v second %+v: the second should join the open case", first, second)
	}
	// A HIT does not hide inside an open POTENTIAL_MATCH case.
	scr.scores["Ivan Sanctionov"] = 0.95
	third, _ := svc.ScreenBeneficiary(context.Background(), Subject{ID: "r1", OwnerUserID: "u1", FullName: "Ivan Sanctionov"})
	if !third.CaseOpened || third.CaseID == first.CaseID {
		t.Fatalf("a hit must open its own case, got %+v", third)
	}
	if len(store.caseOrder) != 2 {
		t.Fatalf("cases = %d, want 2", len(store.caseOrder))
	}
}

func TestResolveCase_FalsePositiveSuppressesTheSameMatch(t *testing.T) {
	svc, _, scr, aud := newTestService()
	scr.scores["Ivan Sanctionov"] = 0.8
	sc, _ := svc.ScreenCustomer(context.Background(), Subject{ID: "u1", FullName: "Ivan Sanctionov"})
	c, err := svc.ResolveCase(context.Background(), sc.CaseID, CaseFalsePositive, "ops-alice", "different birth date on ID")
	if err != nil || c.Status != CaseFalsePositive {
		t.Fatalf("ResolveCase = %+v, %v", c, err)
	}
	last := aud.entries[len(aud.entries)-1]
	if last.GetAction() != CaseResolvedAction || last.GetActorType() != auditv1.ActorType_ACTOR_TYPE_STAFF || last.GetActorId() != "ops-alice" {
		t.Fatalf("resolution audit = %+v", last)
	}

	again, _ := svc.ScreenCustomer(context.Background(), Subject{ID: "u1", FullName: "Ivan Sanctionov"})
	if !again.Suppressed || again.Effective() != OutcomeClear || again.CaseID != "" {
		t.Fatalf("re-screen of a discounted match = %+v, want suppressed", again)
	}
	// A better score is reviewed again.
	scr.scores["Ivan Sanctionov"] = 0.85
	worse, _ := svc.ScreenCustomer(context.Background(), Subject{ID: "u1", FullName: "Ivan Sanctionov"})
	if worse.Suppressed || !worse.CaseOpened {
		t.Fatalf("higher score = %+v, want a new case", worse)
	}

	if _, err := svc.ResolveCase(context.Background(), sc.CaseID, CaseTrueMatch, "ops-bob", "x"); !errors.Is(err, ErrCaseDecided) {
		t.Fatalf("second decision err = %v", err)
	}
}

// Fail closed for staff actions: no audit record, no decision.
func TestResolveCase_AuditDownDecidesNothing(t *testing.T) {
	svc, store, scr, aud := newTestService()
	scr.scores["Ivan Sanctionov"] = 0.95
	sc, _ := svc.ScreenCustomer(context.Background(), Subject{ID: "u1", FullName: "Ivan Sanctionov"})
	aud.setErr(errAuditDown)
	if _, err := svc.ResolveCase(context.Background(), sc.CaseID, CaseFalsePositive, "ops-alice", "note"); !errors.Is(err, ErrAuditUnavailable) {
		t.Fatalf("err = %v, want ErrAuditUnavailable", err)
	}
	if store.cases[sc.CaseID].Status != CaseOpen {
		t.Fatal("the case was decided without an audit record")
	}
	for _, bad := range [][3]string{{"", "a", "n"}, {sc.CaseID, "", "n"}, {sc.CaseID, "a", ""}} {
		if _, err := svc.ResolveCase(context.Background(), bad[0], CaseFalsePositive, bad[1], bad[2]); !errors.Is(err, ErrInvalid) {
			t.Fatalf("ResolveCase(%q) err = %v", bad, err)
		}
	}
}

func freshLists(svc *Service, store *memStore, age time.Duration) {
	for _, d := range svc.datasets() {
		store.lists[d] = ListVersion{Dataset: d, Version: "v1", UpdatedAt: testNow.Add(-age), Provider: "fake"}
	}
}

func TestCheckParties(t *testing.T) {
	ctx := context.Background()
	beneficiary := compliance.Beneficiary{RecipientID: "r1", Name: "Almaz Bekele"}

	t.Run("clear sender and screened beneficiary pass", func(t *testing.T) {
		svc, store, _, _ := newTestService()
		freshLists(svc, store, time.Hour)
		if _, err := svc.ScreenBeneficiary(ctx, Subject{ID: "r1", OwnerUserID: "u1", FullName: "Almaz Bekele"}); err != nil {
			t.Fatal(err)
		}
		pc, err := svc.CheckParties(ctx, "t1", "u1", beneficiary)
		if err != nil || pc.Hold {
			t.Fatalf("CheckParties = %+v, %v", pc, err)
		}
	})

	t.Run("sender with an open case is held, even without a beneficiary", func(t *testing.T) {
		svc, store, scr, _ := newTestService()
		scr.scores["Ivan Sanctionov"] = 0.8
		sc, _ := svc.ScreenCustomer(ctx, Subject{ID: "u1", FullName: "Ivan Sanctionov"})
		pc, err := svc.CheckParties(ctx, "t1", "u1", compliance.Beneficiary{})
		if err != nil || !pc.Hold || len(pc.CaseIDs) != 1 || pc.CaseIDs[0] != sc.CaseID {
			t.Fatalf("CheckParties = %+v, %v", pc, err)
		}
		_ = store
	})

	t.Run("beneficiary with an open case is held", func(t *testing.T) {
		svc, store, scr, _ := newTestService()
		freshLists(svc, store, time.Hour)
		scr.scores["Almaz Bekele"] = 0.75
		sc, _ := svc.ScreenBeneficiary(ctx, Subject{ID: "r1", OwnerUserID: "u1", FullName: "Almaz Bekele"})
		pc, _ := svc.CheckParties(ctx, "t1", "u1", beneficiary)
		if !pc.Hold || pc.CaseIDs[0] != sc.CaseID || pc.ReviewWindow != CaseReviewWindow {
			t.Fatalf("CheckParties = %+v", pc)
		}
	})

	t.Run("a confirmed true match stays blocked", func(t *testing.T) {
		svc, store, scr, _ := newTestService()
		freshLists(svc, store, time.Hour)
		scr.scores["Almaz Bekele"] = 0.95
		sc, _ := svc.ScreenBeneficiary(ctx, Subject{ID: "r1", OwnerUserID: "u1", FullName: "Almaz Bekele"})
		if _, err := svc.ResolveCase(ctx, sc.CaseID, CaseTrueMatch, "ops", "confirmed"); err != nil {
			t.Fatal(err)
		}
		if pc, _ := svc.CheckParties(ctx, "t1", "u1", beneficiary); !pc.Hold {
			t.Fatal("a confirmed match must keep blocking")
		}
	})

	t.Run("stale lists hold payouts but not savings moves", func(t *testing.T) {
		svc, store, _, _ := newTestService()
		freshLists(svc, store, 37*time.Hour)
		pc, err := svc.CheckParties(ctx, "t1", "u1", beneficiary)
		if err != nil || !pc.Hold || pc.Reason != reasonStale {
			t.Fatalf("CheckParties = %+v, %v", pc, err)
		}
		if pc, _ := svc.CheckParties(ctx, "t2", "u1", compliance.Beneficiary{}); pc.Hold {
			t.Fatal("a move without a beneficiary is not gated on list freshness")
		}
	})

	t.Run("unknown list version is stale", func(t *testing.T) {
		svc, _, _, _ := newTestService()
		if pc, _ := svc.CheckParties(ctx, "t1", "u1", beneficiary); !pc.Hold {
			t.Fatal("no recorded list version must hold payouts")
		}
	})

	t.Run("never-screened beneficiary is screened now", func(t *testing.T) {
		svc, store, scr, _ := newTestService()
		freshLists(svc, store, time.Hour)
		pc, err := svc.CheckParties(ctx, "t1", "u1", beneficiary)
		if err != nil || pc.Hold {
			t.Fatalf("clear first screening: %+v, %v", pc, err)
		}
		if store.count(TriggerTransfer) != 1 {
			t.Fatal("the beneficiary was not screened at transfer time")
		}
		if pc, _ := svc.CheckParties(ctx, "t2", "u1", beneficiary); pc.Hold || store.count(TriggerTransfer) != 1 {
			t.Fatal("an already screened beneficiary must not be screened per transfer")
		}

		scr.scores["Hirut Kassa"] = 0.93
		pc, _ = svc.CheckParties(ctx, "t3", "u1", compliance.Beneficiary{RecipientID: "r2", Name: "Hirut Kassa"})
		if !pc.Hold || len(pc.CaseIDs) != 1 {
			t.Fatalf("hit at transfer time: %+v", pc)
		}
	})

	t.Run("never-screened beneficiary with the provider down is held", func(t *testing.T) {
		svc, store, scr, _ := newTestService()
		freshLists(svc, store, time.Hour)
		scr.err = errors.New("timeout")
		pc, err := svc.CheckParties(ctx, "t1", "u1", beneficiary)
		if err != nil || !pc.Hold {
			t.Fatalf("CheckParties = %+v, %v; want a hold (fail closed)", pc, err)
		}
		if pc, _ := svc.CheckParties(ctx, "t1", "u1", compliance.Beneficiary{RecipientID: "r9"}); !pc.Hold {
			t.Fatal("a never-screened beneficiary without a name must be held")
		}
	})
}

func TestRefreshLists_RecordsVersionsAndFlagsStale(t *testing.T) {
	svc, store, scr, _ := newTestService()
	if err := svc.RefreshLists(context.Background()); err != nil {
		t.Fatal(err)
	}
	states, _ := svc.ListStates(context.Background())
	if len(states) != 2 || states[0].Stale || states[0].Version != "v1" {
		t.Fatalf("states = %+v", states)
	}
	scr.version.UpdatedAt = testNow.Add(-40 * time.Hour)
	scr.version.Version = "v0"
	_ = svc.RefreshLists(context.Background())
	if v := store.lists["sanctions"]; v.Version != "v0" {
		t.Fatalf("current = %+v", v)
	}
	if states, _ := svc.ListStates(context.Background()); !states[0].Stale {
		t.Fatal("a 40h-old list must be stale at the default 36h max age")
	}
	scr.err = errors.New("down")
	if err := svc.RefreshLists(context.Background()); err == nil {
		t.Fatal("a provider failure must be reported")
	}
}
