package postgres

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/services/audit/internal/audit"
)

// chainLock is the transaction-scoped advisory lock every append holds
// while it reads the head and links the next record, so the chain stays
// linear however many replicas and requests append at once.
const chainLock = `SELECT pg_advisory_xact_lock(hashtext('audit:chain'))`

const columns = `seq, id::text, occurred_at, recorded_at, actor_type, actor_id, action, target_type, target_id,
	reason, request_id, trace_id, simulated, outcome, details, prev_hash, hash`

// Store reads and appends audit records.
type Store struct {
	Pool *pgxpool.Pool
	// Now is the clock records are stamped with (default time.Now).
	Now func() time.Time
}

var _ audit.Appender = (*Store)(nil)

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Append implements audit.Appender. e must already be valid
// (audit.Validate) and normalized (audit.Normalize).
func (s *Store) Append(ctx context.Context, e audit.Entry) (audit.Record, bool, error) {
	// Most retries find their record without queueing for the chain lock.
	if r, ok, err := byID(ctx, s.Pool, e.ID); err != nil || ok {
		return retried(r, e, err)
	}

	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return audit.Record{}, false, fmt.Errorf("audit: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, chainLock); err != nil {
		return audit.Record{}, false, fmt.Errorf("audit: lock chain: %w", err)
	}
	// Under the lock, each statement sees every append committed before
	// it, including a concurrent retry of this same record.
	if r, ok, err := byID(ctx, tx, e.ID); err != nil || ok {
		return retried(r, e, err)
	}
	r := audit.Record{Entry: e, Seq: 1, RecordedAt: s.now().UTC().Truncate(time.Microsecond), PrevHash: audit.GenesisHash}
	var headSeq int64
	var headHash []byte
	switch err := tx.QueryRow(ctx, `SELECT seq, hash FROM audit_records ORDER BY seq DESC LIMIT 1`).Scan(&headSeq, &headHash); {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return audit.Record{}, false, fmt.Errorf("audit: read head: %w", err)
	default:
		r.Seq, r.PrevHash = headSeq+1, headHash
	}
	r.Hash = audit.Hash(r)

	details := r.Details
	if details == nil {
		details = map[string]string{}
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO audit_records (seq, id, occurred_at, recorded_at, actor_type, actor_id, action, target_type, target_id,
		                           reason, request_id, trace_id, simulated, outcome, details, prev_hash, hash)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)`,
		r.Seq, r.ID, r.OccurredAt, r.RecordedAt, string(r.ActorType), r.ActorID, r.Action, r.TargetType, r.TargetID,
		r.Reason, r.RequestID, r.TraceID, r.Simulated, string(r.Outcome), details, r.PrevHash, r.Hash); err != nil {
		return audit.Record{}, false, fmt.Errorf("audit: insert: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return audit.Record{}, false, fmt.Errorf("audit: commit: %w", err)
	}
	return r, true, nil
}

func retried(stored audit.Record, e audit.Entry, err error) (audit.Record, bool, error) {
	if err != nil {
		return audit.Record{}, false, err
	}
	if !audit.SameEntry(stored.Entry, e) {
		return audit.Record{}, false, audit.ErrConflict
	}
	return stored, false, nil
}

func byID(ctx context.Context, q querier, id string) (audit.Record, bool, error) {
	rows, err := q.Query(ctx, `SELECT `+columns+` FROM audit_records WHERE id = $1`, id)
	if err != nil {
		return audit.Record{}, false, fmt.Errorf("audit: look up record: %w", err)
	}
	r, err := pgx.CollectExactlyOneRow(rows, scanRecord)
	if errors.Is(err, pgx.ErrNoRows) {
		return audit.Record{}, false, nil
	}
	if err != nil {
		return audit.Record{}, false, fmt.Errorf("audit: look up record: %w", err)
	}
	return r, true, nil
}

func scanRecord(row pgx.CollectableRow) (audit.Record, error) {
	var r audit.Record
	var actorType, outcome string
	err := row.Scan(&r.Seq, &r.ID, &r.OccurredAt, &r.RecordedAt, &actorType, &r.ActorID, &r.Action, &r.TargetType, &r.TargetID,
		&r.Reason, &r.RequestID, &r.TraceID, &r.Simulated, &outcome, &r.Details, &r.PrevHash, &r.Hash)
	r.ActorType, r.Outcome = audit.ActorType(actorType), audit.Outcome(outcome)
	r.OccurredAt, r.RecordedAt = r.OccurredAt.UTC(), r.RecordedAt.UTC()
	if len(r.Details) == 0 {
		r.Details = nil
	}
	return r, err
}

// Filter selects records; zero fields match everything.
type Filter struct {
	ActorType  audit.ActorType
	ActorID    string
	TargetType string
	TargetID   string
	Action     string
	From, To   time.Time // occurred_at in [From, To)
	// BeforeSeq continues a previous page: only records older than it.
	BeforeSeq int64
	Limit     int
}

// Query returns records matching f, newest first.
func (s *Store) Query(ctx context.Context, f Filter) ([]audit.Record, error) {
	where, args := "TRUE", []any{}
	add := func(cond string, v any) {
		args = append(args, v)
		where += " AND " + cond + " $" + strconv.Itoa(len(args))
	}
	if f.ActorType != "" {
		add("actor_type =", string(f.ActorType))
	}
	if f.ActorID != "" {
		add("actor_id =", f.ActorID)
	}
	if f.TargetType != "" {
		add("target_type =", f.TargetType)
	}
	if f.TargetID != "" {
		add("target_id =", f.TargetID)
	}
	if f.Action != "" {
		add("action =", f.Action)
	}
	if !f.From.IsZero() {
		add("occurred_at >=", f.From)
	}
	if !f.To.IsZero() {
		add("occurred_at <", f.To)
	}
	if f.BeforeSeq > 0 {
		add("seq <", f.BeforeSeq)
	}
	args = append(args, f.Limit)
	rows, err := s.Pool.Query(ctx, `SELECT `+columns+` FROM audit_records WHERE `+where+
		` ORDER BY seq DESC LIMIT $`+strconv.Itoa(len(args)), args...)
	if err != nil {
		return nil, fmt.Errorf("audit: query: %w", err)
	}
	out, err := pgx.CollectRows(rows, scanRecord)
	if err != nil {
		return nil, fmt.Errorf("audit: query: %w", err)
	}
	return out, nil
}

// Head returns the last record's position and hash, or zero and nil for
// an empty chain. With before set, it is the last record stored before
// that time (a day's closing head, for anchoring).
func (s *Store) Head(ctx context.Context, before time.Time) (int64, []byte, error) {
	var seq int64
	var hash []byte
	var err error
	if before.IsZero() {
		err = s.Pool.QueryRow(ctx, `SELECT seq, hash FROM audit_records ORDER BY seq DESC LIMIT 1`).Scan(&seq, &hash)
	} else {
		// recorded_at is stamped under the chain lock, so it follows seq
		// order up to clock skew between replicas.
		err = s.Pool.QueryRow(ctx, `SELECT seq, hash FROM audit_records WHERE recorded_at < $1 ORDER BY seq DESC LIMIT 1`, before).Scan(&seq, &hash)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil, nil
	}
	if err != nil {
		return 0, nil, fmt.Errorf("audit: read head: %w", err)
	}
	return seq, hash, nil
}

// HashAt returns the stored hash of the record at position seq, and false
// if there is none.
func (s *Store) HashAt(ctx context.Context, seq int64) ([]byte, bool, error) {
	var hash []byte
	err := s.Pool.QueryRow(ctx, `SELECT hash FROM audit_records WHERE seq = $1`, seq).Scan(&hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("audit: read hash at %d: %w", seq, err)
	}
	return hash, true, nil
}

// verifyBatch bounds how many records verification holds at once.
const verifyBatch = 1000

// Verify recomputes the chain from position from to position to (zero:
// from the start; to the current head) and returns the outcome, which
// names the first broken link if there is one. Records appended while it
// runs are past the head it read and are left for the next run.
func (s *Store) Verify(ctx context.Context, from, to int64) (*audit.ChainCheck, error) {
	if from <= 0 {
		from = 1
	}
	head, _, err := s.Head(ctx, time.Time{})
	if err != nil {
		return nil, err
	}
	if to <= 0 || to > head {
		to = head
	}

	prev := audit.GenesisHash
	if from > 1 {
		var ok bool
		if prev, ok, err = s.HashAt(ctx, from-1); err != nil {
			return nil, err
		} else if !ok {
			// The range's predecessor is gone: report it, as a full run would.
			c := audit.NewChainCheck(from-1, nil)
			c.End(from - 1)
			return c, nil
		}
	}
	check := audit.NewChainCheck(from, prev)
	for next := from; next <= to; {
		rows, err := s.Pool.Query(ctx, `SELECT `+columns+` FROM audit_records WHERE seq >= $1 AND seq <= $2 ORDER BY seq LIMIT $3`,
			next, to, verifyBatch)
		if err != nil {
			return nil, fmt.Errorf("audit: read chain: %w", err)
		}
		batch, err := pgx.CollectRows(rows, scanRecord)
		if err != nil {
			return nil, fmt.Errorf("audit: read chain: %w", err)
		}
		if len(batch) == 0 {
			break
		}
		for _, r := range batch {
			if !check.Add(r) {
				return check, nil
			}
		}
		next = batch[len(batch)-1].Seq + 1
	}
	check.End(to)
	return check, nil
}
