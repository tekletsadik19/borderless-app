package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/services/audit/internal/audit"
	"github.com/borderless/backend/services/audit/internal/postgres"
	"github.com/borderless/backend/services/audit/internal/testdb"
)

var t0 = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

func entry(t *testing.T, action, targetID string) audit.Entry {
	t.Helper()
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatal(err)
	}
	e := audit.Normalize(audit.Entry{
		ID: id.String(), OccurredAt: t0, ActorType: audit.ActorStaff, ActorID: "ops@borderless",
		Action: action, TargetType: "transfer", TargetID: targetID, Reason: "test",
		Outcome: audit.Succeeded, Details: map[string]string{"run_id": "r-1"},
	}, t0)
	if err := audit.Validate(e); err != nil {
		t.Fatal(err)
	}
	return e
}

func appendN(t *testing.T, s *postgres.Store, n int) []audit.Record {
	t.Helper()
	out := make([]audit.Record, n)
	for i := range out {
		r, created, err := s.Append(context.Background(), entry(t, "transfer.refund.approved", fmt.Sprint("t-", i)))
		if err != nil || !created {
			t.Fatalf("Append() = %v, created %v", err, created)
		}
		out[i] = r
	}
	return out
}

func verify(t *testing.T, s *postgres.Store, from, to int64) *audit.ChainCheck {
	t.Helper()
	c, err := s.Verify(context.Background(), from, to)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestAppend_ConcurrentAppendsFormOneUnbrokenChain(t *testing.T) {
	_, pool := testdb.New(t)
	s := &postgres.Store{Pool: pool}
	const workers, each = 8, 25
	var wg sync.WaitGroup
	errs := make(chan error, workers*each)
	for w := range workers {
		batch := make([]audit.Entry, each)
		for i := range batch {
			batch[i] = entry(t, "transfer.refund.approved", fmt.Sprint(w, "-", i))
		}
		wg.Go(func() {
			for _, e := range batch {
				if _, _, err := s.Append(context.Background(), e); err != nil {
					errs <- err
				}
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}

	c := verify(t, s, 0, 0)
	if c.Broken != nil || c.Checked != workers*each || c.LastSeq != workers*each {
		t.Fatalf("Verify() broken=%+v checked=%d last=%d, want %d linked records", c.Broken, c.Checked, c.LastSeq, workers*each)
	}
}

func TestAppend_IdempotentOnRecordID(t *testing.T) {
	_, pool := testdb.New(t)
	s := &postgres.Store{Pool: pool}
	ctx := context.Background()
	appendN(t, s, 2)
	e := entry(t, "transfer.refund.approved", "t-x")

	// Concurrent retries of one record: exactly one link.
	var wg sync.WaitGroup
	results := make(chan bool, 10)
	for range 10 {
		wg.Go(func() {
			r, created, err := s.Append(ctx, e)
			if err != nil || r.Seq != 3 {
				t.Errorf("Append(retry) = seq %d, %v", r.Seq, err)
			}
			results <- created
		})
	}
	wg.Wait()
	close(results)
	created := 0
	for c := range results {
		if c {
			created++
		}
	}
	if created != 1 {
		t.Fatalf("%d appends reported created, want 1", created)
	}

	stored, again, err := s.Append(ctx, e)
	if err != nil || again || stored.Seq != 3 || !audit.SameEntry(stored.Entry, e) {
		t.Fatalf("retry = %+v created=%v err=%v, want the stored record", stored, again, err)
	}
	if head, _, _ := s.Head(ctx, time.Time{}); head != 3 {
		t.Fatalf("head = %d, want 3", head)
	}

	changed := e
	changed.Reason = "something else"
	if _, _, err := s.Append(ctx, changed); !errors.Is(err, audit.ErrConflict) {
		t.Fatalf("same id, different content: err = %v, want ErrConflict", err)
	}
}

func TestAppend_RoundTripKeepsTheHash(t *testing.T) {
	_, pool := testdb.New(t)
	s := &postgres.Store{Pool: pool}
	e := entry(t, "transfer.refund.approved", "t-1")
	e.OccurredAt = time.Date(2026, 12, 1, 9, 0, 0, 123456000, time.UTC)
	e.Details = map[string]string{"partner_id": "telebirr", "note_ref": "ünïcödé \"quoted\""}
	e.Simulated, e.RequestID, e.TraceID = true, "req", "trace"
	r, _, err := s.Append(context.Background(), e)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Query(context.Background(), postgres.Filter{Limit: 10})
	if err != nil || len(got) != 1 {
		t.Fatalf("Query() = %d records, %v", len(got), err)
	}
	if string(audit.Hash(got[0])) != string(r.Hash) || !audit.SameEntry(got[0].Entry, e) {
		t.Fatalf("stored record %+v does not hash back to %x", got[0], r.Hash)
	}
}

// tamper runs sql against the table with its write-once triggers
// bypassed, as someone with superuser access could.
func tamper(t *testing.T, owner *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	ctx := context.Background()
	tx, err := owner.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
		t.Skipf("cannot bypass triggers with this login: %v", err)
	}
	if _, err := tx.Exec(ctx, sql, args...); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestVerify_FindsTheFirstBrokenLink(t *testing.T) {
	for _, tc := range []struct {
		name   string
		sql    string
		seq    int64 // first broken position
		reason string
		hasID  bool
	}{
		{"edited field", `UPDATE audit_records SET reason = 'nothing to see' WHERE seq = 3`, 3, audit.BrokenHash, true},
		{"edited details", `UPDATE audit_records SET details = '{"run_id":"r-2"}' WHERE seq = 3`, 3, audit.BrokenHash, true},
		{"edited flag", `UPDATE audit_records SET simulated = true WHERE seq = 3`, 3, audit.BrokenHash, true},
		{"deleted record", `DELETE FROM audit_records WHERE seq = 3`, 3, audit.BrokenGap, false},
		{"relinked record", `UPDATE audit_records SET prev_hash = sha256('x') WHERE seq = 3`, 3, audit.BrokenPrevHash, true},
		{"replaced hash", `UPDATE audit_records SET hash = sha256('y') WHERE seq = 3`, 3, audit.BrokenHash, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			owner, pool := testdb.New(t)
			s := &postgres.Store{Pool: pool}
			rs := appendN(t, s, 5)
			if c := verify(t, s, 0, 0); c.Broken != nil {
				t.Fatalf("before tampering: %+v", c.Broken)
			}
			tamper(t, owner, tc.sql)

			c := verify(t, s, 0, 0)
			want := audit.BrokenLink{Seq: tc.seq, Reason: tc.reason}
			if tc.hasID {
				want.RecordID = rs[tc.seq-1].ID
			}
			if c.Broken == nil || *c.Broken != want {
				t.Fatalf("Verify() broken = %+v, want %+v", c.Broken, want)
			}
			if c.Checked != tc.seq-1 {
				t.Errorf("checked = %d, want %d", c.Checked, tc.seq-1)
			}
			// A range that spans the damage finds it too.
			if c := verify(t, s, 2, 4); c.Broken == nil || c.Broken.Seq != tc.seq {
				t.Errorf("range over damage: %+v", c.Broken)
			}
		})
	}
}

// Someone who knows the scheme edits a record and recomputes its hash: the
// record is self-consistent, but the next one no longer points at it.
func TestVerify_EditHiddenByRehashBreaksTheNextLink(t *testing.T) {
	owner, pool := testdb.New(t)
	s := &postgres.Store{Pool: pool}
	rs := appendN(t, s, 5)
	forged := rs[2]
	forged.Reason = "nothing to see"
	tamper(t, owner, `UPDATE audit_records SET reason = $1, hash = $2 WHERE seq = 3`, forged.Reason, audit.Hash(forged))

	c := verify(t, s, 0, 0)
	if want := (audit.BrokenLink{Seq: 4, RecordID: rs[3].ID, Reason: audit.BrokenPrevHash}); c.Broken == nil || *c.Broken != want {
		t.Fatalf("Verify() broken = %+v, want %+v", c.Broken, want)
	}
}

func TestRecords_AreWriteOnce(t *testing.T) {
	owner, pool := testdb.New(t)
	s := &postgres.Store{Pool: pool}
	appendN(t, s, 2)
	ctx := context.Background()
	// As the owner, which role grants alone would not stop.
	for _, sql := range []string{
		`UPDATE audit_records SET reason = 'x' WHERE seq = 1`,
		`DELETE FROM audit_records WHERE seq = 2`,
		`TRUNCATE audit_records`,
	} {
		if _, err := owner.Exec(ctx, sql); err == nil {
			t.Errorf("%s succeeded, want it refused", sql)
		}
	}
	// The schema refuses a fork too: two records with one predecessor.
	if _, err := owner.Exec(ctx, `
		INSERT INTO audit_records (seq, id, occurred_at, recorded_at, actor_type, actor_id, action, target_type, target_id,
		                           simulated, outcome, prev_hash, hash)
		SELECT 99, gen_random_uuid(), now(), now(), 'system', 'x', 'a.b', 'x', 'x', false, 'succeeded', prev_hash, sha256('fork')
		FROM audit_records WHERE seq = 2`); err == nil {
		t.Error("a second record linked to the same predecessor was stored")
	}
	if c := verify(t, s, 0, 0); c.Broken != nil || c.Checked != 2 {
		t.Fatalf("after refused writes: broken=%+v checked=%d", c.Broken, c.Checked)
	}
}

func TestQuery_FiltersAndPages(t *testing.T) {
	_, pool := testdb.New(t)
	s := &postgres.Store{Pool: pool}
	ctx := context.Background()
	for i := range 7 {
		e := entry(t, "transfer.refund.approved", "t-a")
		if i%2 == 1 {
			e = entry(t, "reconciliation.exception.resolved", "t-b")
			e.ActorType, e.ActorID = audit.ActorSystem, "scheduler"
		}
		e.OccurredAt = t0.Add(time.Duration(i) * time.Hour)
		if _, _, err := s.Append(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	seqs := func(f postgres.Filter) []int64 {
		t.Helper()
		if f.Limit == 0 {
			f.Limit = 100
		}
		rs, err := s.Query(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		out := []int64{}
		for _, r := range rs {
			out = append(out, r.Seq)
		}
		return out
	}
	for name, tc := range map[string]struct {
		f    postgres.Filter
		want string
	}{
		"all, newest first": {postgres.Filter{}, "[7 6 5 4 3 2 1]"},
		"by action":         {postgres.Filter{Action: "reconciliation.exception.resolved"}, "[6 4 2]"},
		"by actor":          {postgres.Filter{ActorType: audit.ActorStaff, ActorID: "ops@borderless"}, "[7 5 3 1]"},
		"by target":         {postgres.Filter{TargetType: "transfer", TargetID: "t-b"}, "[6 4 2]"},
		"by time window":    {postgres.Filter{From: t0.Add(2 * time.Hour), To: t0.Add(5 * time.Hour)}, "[5 4 3]"},
		"page after 5":      {postgres.Filter{BeforeSeq: 5, Limit: 2}, "[4 3]"},
		"combined":          {postgres.Filter{ActorType: audit.ActorStaff, From: t0.Add(time.Hour)}, "[7 5 3]"},
	} {
		if got := fmt.Sprint(seqs(tc.f)); got != tc.want {
			t.Errorf("%s: seqs %s, want %s", name, got, tc.want)
		}
	}

	if seq, _, err := s.Head(ctx, t0.Add(-time.Hour)); err != nil || seq != 0 {
		t.Errorf("Head(before any record) = %d, %v", seq, err)
	}
}
