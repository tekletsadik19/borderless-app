// Integration tests against a real Postgres. Skipped unless
// COMPLIANCE_TEST_DATABASE_URL is set — see this service's README.
package postgres

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/libs/piivault"
	"github.com/borderless/backend/services/compliance/internal/compliance"
	"github.com/borderless/backend/services/compliance/internal/screening"
)

func newScreening(subj screening.Subject, trigger screening.Trigger, score float64, at time.Time) screening.Screening {
	var matches []screening.Match
	if score > 0 {
		matches = []screening.Match{{EntityID: "NK-" + subj.ID, Caption: "Listed Person", Score: score, Datasets: []string{"eu_fsf"}, Topics: []string{"sanction"}}}
	}
	sc := screening.Screening{
		ID: uuid.NewString(), Subject: subj, Trigger: trigger, Dataset: "sanctions",
		List:  screening.ListVersion{Dataset: "sanctions", Version: "20261203120501-abc", UpdatedAt: at.Add(-time.Hour), Provider: "yente"},
		Names: []string{subj.FullName}, Thresholds: screening.DefaultThresholds, Matches: matches,
		AuditRecordID: uuid.Must(uuid.NewV7()).String(), ScreenedAt: at,
	}
	sc.Outcome = sc.Thresholds.Decide(matches)
	sc.TopScore = screening.TopScore(matches)
	if trigger == screening.TriggerDaily {
		sc.RunDate = time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, time.UTC)
	}
	return sc
}

func beneficiary() screening.Subject {
	return screening.Subject{Kind: screening.KindBeneficiary, ID: uuid.NewString(), OwnerUserID: "u-" + uuid.NewString(), FullName: "ግርማ ወልደ"}
}

func secureScreeningStore(t *testing.T, pool *pgxpool.Pool) *ScreeningStore {
	t.Helper()
	wrapper, err := piivault.NewLocalWrapper("screening-test", bytes.Repeat([]byte{9}, 32))
	if err != nil {
		t.Fatal(err)
	}
	store, err := NewSecureScreeningStore(pool, piivault.New(pool, wrapper, 0))
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func TestScreeningStore_CaseLifecycle(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	st := secureScreeningStore(t, pool)
	subj := beneficiary()
	now := time.Now().UTC().Truncate(time.Microsecond)

	first, err := st.SaveScreening(ctx, newScreening(subj, screening.TriggerBeneficiaryAdded, 0.8, now))
	if err != nil {
		t.Fatal(err)
	}
	if !first.CaseOpened || first.CaseID == "" {
		t.Fatalf("first = %+v, want a case opened", first)
	}
	second, err := st.SaveScreening(ctx, newScreening(subj, screening.TriggerTransfer, 0.8, now.Add(time.Second)))
	if err != nil || second.CaseOpened || second.CaseID != first.CaseID {
		t.Fatalf("second = %+v, %v: want it to join the open case", second, err)
	}
	if ok, _ := st.HasScreening(ctx, subj.Ref()); !ok {
		t.Fatal("HasScreening = false")
	}

	cases, err := st.BlockingCases(ctx, []screening.SubjectRef{subj.Ref(), {Kind: screening.KindCustomer, ID: subj.OwnerUserID}})
	if err != nil || len(cases) != 1 || cases[0].Status != screening.CaseOpen || cases[0].Matches[0].Score != 0.8 || cases[0].ListVersion != "20261203120501-abc" {
		t.Fatalf("BlockingCases = %+v, %v", cases, err)
	}
	open, err := st.ListCases(ctx, screening.CaseOpen, "", 500)
	if err != nil || !containsCase(open, first.CaseID) {
		t.Fatalf("ListCases(OPEN) = %d cases, %v", len(open), err)
	}

	// A decision whose audit fails is not made.
	auditErr := errors.New("audit down")
	if _, err := st.ResolveCase(ctx, first.CaseID, screening.CaseFalsePositive, "ops", "n", now, func(context.Context, screening.Case) error { return auditErr }); !errors.Is(err, auditErr) {
		t.Fatalf("ResolveCase with audit down = %v", err)
	}
	if cases, _ := st.BlockingCases(ctx, []screening.SubjectRef{subj.Ref()}); len(cases) != 1 {
		t.Fatal("the case was decided despite the audit failure")
	}

	var audited screening.Case
	c, err := st.ResolveCase(ctx, first.CaseID, screening.CaseFalsePositive, "ops-alice", "ID shows a different person", now,
		func(_ context.Context, c screening.Case) error { audited = c; return nil })
	if err != nil || c.Status != screening.CaseFalsePositive || c.DecidedBy != "ops-alice" || audited.ID != c.ID {
		t.Fatalf("ResolveCase = %+v, %v", c, err)
	}
	if _, err := st.ResolveCase(ctx, first.CaseID, screening.CaseTrueMatch, "ops-bob", "n", now, func(context.Context, screening.Case) error { return nil }); !errors.Is(err, screening.ErrCaseDecided) {
		t.Fatalf("second decision = %v", err)
	}
	if _, err := st.ResolveCase(ctx, uuid.NewString(), screening.CaseTrueMatch, "ops", "n", now, func(context.Context, screening.Case) error { return nil }); !errors.Is(err, screening.ErrCaseNotFound) {
		t.Fatalf("unknown case = %v", err)
	}
	if cases, _ := st.BlockingCases(ctx, []screening.SubjectRef{subj.Ref()}); len(cases) != 0 {
		t.Fatal("a false positive must stop blocking")
	}

	// The same match at the same score is now suppressed; a higher one is not.
	again, err := st.SaveScreening(ctx, newScreening(subj, screening.TriggerDaily, 0.8, now.Add(2*time.Second)))
	if err != nil || !again.Suppressed || again.CaseID != "" {
		t.Fatalf("again = %+v, %v; want suppressed", again, err)
	}
	higher, err := st.SaveScreening(ctx, newScreening(subj, screening.TriggerTransfer, 0.95, now.Add(3*time.Second)))
	if err != nil || !higher.CaseOpened || higher.Suppressed {
		t.Fatalf("higher = %+v, %v; want a new case", higher, err)
	}
}

func TestScreeningStore_StoresOnlyCiphertextAndShreds(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	st := secureScreeningStore(t, pool)
	subj := beneficiary()
	at := time.Now().UTC().Truncate(time.Microsecond)
	sc, err := st.SaveScreening(ctx, newScreening(subj, screening.TriggerOnboarding, 0, at))
	if err != nil {
		t.Fatal(err)
	}
	var subjectCipher, namesCipher, matchesCipher []byte
	if err := pool.QueryRow(ctx, `
		SELECT ss.full_name_ciphertext, s.screened_names_ciphertext, s.matches_ciphertext
		FROM screenings s JOIN screening_subjects ss ON ss.id = s.subject_row_id WHERE s.id = $1
	`, sc.ID).Scan(&subjectCipher, &namesCipher, &matchesCipher); err != nil {
		t.Fatal(err)
	}
	if len(subjectCipher) == 0 || len(namesCipher) == 0 || len(matchesCipher) == 0 {
		t.Fatalf("screening ciphertext missing: lengths=%d/%d/%d", len(subjectCipher), len(namesCipher), len(matchesCipher))
	}
	if err := st.vault.Shred(ctx, subj.OwnerUserID, "test erasure"); err != nil {
		t.Fatal(err)
	}
	rows, err := st.Unaudited(ctx, at.Add(time.Hour), 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.ID == sc.ID {
			t.Fatal("erased screening was returned by Unaudited")
		}
	}
}

func containsCase(cs []screening.Case, id string) bool {
	for _, c := range cs {
		if c.ID == id {
			return true
		}
	}
	return false
}

func TestScreeningStore_DailyOncePerDayAndDue(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	st := secureScreeningStore(t, pool)
	subj := beneficiary()
	// A day far in the future, so other tests' subjects are all due too
	// but this subject's status is ours to check.
	day := time.Date(2099, 1, 2, 0, 0, 0, 0, time.UTC)

	if _, err := st.SaveScreening(ctx, newScreening(subj, screening.TriggerBeneficiaryAdded, 0, day.Add(-time.Hour))); err != nil {
		t.Fatal(err)
	}
	if !isDue(t, st, day, subj.Ref()) {
		t.Fatal("a screened subject must be due for the daily run")
	}
	if _, err := st.SaveScreening(ctx, newScreening(subj, screening.TriggerDaily, 0, day.Add(time.Hour))); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveScreening(ctx, newScreening(subj, screening.TriggerDaily, 0, day.Add(2*time.Hour))); !errors.Is(err, screening.ErrAlreadyScreened) {
		t.Fatalf("second daily = %v, want ErrAlreadyScreened", err)
	}
	if isDue(t, st, day, subj.Ref()) {
		t.Fatal("a subject screened today must not be due")
	}

	// A changed name is the current one for the re-screen.
	renamed := subj
	renamed.FullName = "Girma Wolde"
	if _, err := st.SaveScreening(ctx, newScreening(renamed, screening.TriggerTransfer, 0, day.Add(3*time.Hour))); err != nil {
		t.Fatal(err)
	}
	due, err := st.DueForRescreen(ctx, day.AddDate(0, 0, 1), 1_000_000)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range due {
		if s.Ref() == subj.Ref() && s.FullName != "Girma Wolde" {
			t.Fatalf("due subject = %+v, want the latest name", s)
		}
	}
}

func isDue(t *testing.T, st *ScreeningStore, day time.Time, ref screening.SubjectRef) bool {
	t.Helper()
	due, err := st.DueForRescreen(context.Background(), day, 1_000_000)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range due {
		if s.Ref() == ref {
			return true
		}
	}
	return false
}

func TestScreeningStore_AuditsAndListVersions(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	st := secureScreeningStore(t, pool)
	now := time.Now().UTC().Truncate(time.Microsecond)
	subj := screening.Subject{Kind: screening.KindCustomer, ID: "u-" + uuid.NewString(), FullName: "Abebe Bikila", BirthDate: "1932-08-07", Nationality: "et"}
	subj.OwnerUserID = subj.ID

	sc, err := st.SaveScreening(ctx, newScreening(subj, screening.TriggerOnboarding, 0, now.Add(-time.Hour)))
	if err != nil {
		t.Fatal(err)
	}
	pending, err := st.Unaudited(ctx, now, 100_000)
	if err != nil {
		t.Fatal(err)
	}
	var got *screening.Screening
	for i := range pending {
		if pending[i].ID == sc.ID {
			got = &pending[i]
		}
	}
	if got == nil || got.AuditRecordID != sc.AuditRecordID || got.Subject.BirthDate != "1932-08-07" || got.Subject.Nationality != "et" {
		t.Fatalf("unaudited = %+v", got)
	}
	if err := st.MarkAudited(ctx, sc.ID, now); err != nil {
		t.Fatal(err)
	}
	if err := st.MarkAudited(ctx, sc.ID, now); err != nil {
		t.Fatalf("marking twice must be harmless: %v", err)
	}
	pending, _ = st.Unaudited(ctx, now, 100_000)
	for _, p := range pending {
		if p.ID == sc.ID {
			t.Fatal("an audited screening is still pending")
		}
	}

	dataset := "test-" + uuid.NewString()
	if _, ok, _ := st.CurrentListVersion(ctx, dataset); ok {
		t.Fatal("unknown dataset has a version")
	}
	for i, v := range []string{"v1", "v2", "v2"} {
		if err := st.RecordListVersion(ctx, screening.ListVersion{Dataset: dataset, Version: v, UpdatedAt: now.Add(time.Duration(i) * time.Hour), Provider: "yente"}, now.Add(time.Duration(i)*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	cur, ok, err := st.CurrentListVersion(ctx, dataset)
	if err != nil || !ok || cur.Version != "v2" || !cur.UpdatedAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("current = %+v, %v, %v (first sighting of v2 wins)", cur, ok, err)
	}
}

func TestScreeningTables_AreAppendOnly(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	st := secureScreeningStore(t, pool)
	sc, err := st.SaveScreening(ctx, newScreening(beneficiary(), screening.TriggerBeneficiaryAdded, 0.95, time.Now().UTC()))
	if err != nil {
		t.Fatal(err)
	}
	for name, stmt := range map[string]string{
		"UPDATE screenings":         `UPDATE screenings SET outcome = 'CLEAR' WHERE id = '` + sc.ID + `'`,
		"DELETE screening_cases":    `DELETE FROM screening_cases WHERE id = '` + sc.CaseID + `'`,
		"UPDATE screening_subjects": `UPDATE screening_subjects SET full_name = 'x'`,
		"TRUNCATE screenings":       `TRUNCATE screenings CASCADE`,
		"DELETE list versions":      `DELETE FROM sanctions_list_versions`,
	} {
		if _, err := pool.Exec(ctx, stmt); err == nil {
			t.Fatalf("%s succeeded, want it rejected as append-only", name)
		}
	}
}

// A hold raised by a screening case cannot be cleared until the case is
// resolved as a false positive.
func TestStore_ClearHold_BlockedByScreeningCase(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	st := secureScreeningStore(t, pool)
	store := NewStore(pool)
	now := time.Now().UTC().Truncate(time.Microsecond)
	sc, err := st.SaveScreening(ctx, newScreening(beneficiary(), screening.TriggerBeneficiaryAdded, 0.8, now))
	if err != nil {
		t.Fatal(err)
	}
	h := compliance.Hold{
		ID: uuid.NewString(), TransferID: "t-screen", UserID: "u1", Reason: "review", CreatedAt: now,
		EstimatedClearBy: now.Add(24 * time.Hour), ScreeningCaseIDs: []string{sc.CaseID},
	}
	if err := store.CreateHold(ctx, h); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ClearHold(ctx, h.ID, "ops", now); !errors.Is(err, compliance.ErrHoldUnderScreeningReview) {
		t.Fatalf("ClearHold with an open case = %v", err)
	}
	if _, err := st.ResolveCase(ctx, sc.CaseID, screening.CaseFalsePositive, "ops", "not them", now, func(context.Context, screening.Case) error { return nil }); err != nil {
		t.Fatal(err)
	}
	cleared, err := store.ClearHold(ctx, h.ID, "ops", now)
	if err != nil || cleared.Outcome != compliance.OutcomeApproved {
		t.Fatalf("ClearHold after a false positive = %+v, %v", cleared, err)
	}
}

func TestLocker_OneHolderAtATime(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	l := Locker{Pool: pool}
	key := "test:" + uuid.NewString()
	unlock, ok, err := l.TryLock(ctx, key)
	if err != nil || !ok {
		t.Fatalf("first TryLock = %v, %v", ok, err)
	}
	if _, ok, _ := l.TryLock(ctx, key); ok {
		t.Fatal("second TryLock got a held lock")
	}
	unlock()
	unlock2, ok, err := l.TryLock(ctx, key)
	if err != nil || !ok {
		t.Fatalf("TryLock after unlock = %v, %v", ok, err)
	}
	unlock2()
}
