package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/services/back-office/internal/approval"
)

// Errors.
var (
	ErrNotFound = errors.New("not found")
	// ErrBusy: another replica is carrying out the same request right now.
	ErrBusy = errors.New("this request is being carried out by another call")
)

// Store persists the back office's own records.
type Store struct{ Pool *pgxpool.Pool }

// Hook runs inside a write's transaction, after the row is written and
// before it commits; an error rolls the write back. The server uses it to
// write the audit record first, so an action that cannot be audited is
// never stored (fail closed).
type Hook func(ctx context.Context) error

// CreateRequest stores a maker's request.
func (s *Store) CreateRequest(ctx context.Context, r approval.Request, hook Hook) error {
	params, err := json.Marshal(r.Params)
	if err != nil {
		return err
	}
	return s.inTx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO approval_requests (id, kind, params, target_type, target_id, reason, maker, created_at, expires_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
			r.ID, string(r.Kind), params, r.TargetType, r.TargetID, r.Reason, r.Maker, r.CreatedAt, r.ExpiresAt)
		if err != nil {
			return fmt.Errorf("postgres: insert request: %w", err)
		}
		return hook(ctx)
	})
}

// Decide stores a request's one decision. A request that already has one
// is approval.ErrNotPending; the database's four-eyes and expiry checks
// map to approval.ErrSelfApproval, approval.ErrNotMaker and
// approval.ErrExpired.
func (s *Store) Decide(ctx context.Context, d approval.Decision, hook Hook) error {
	return s.inTx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO approval_decisions (request_id, outcome, checker, reason, decided_at)
			VALUES ($1, $2, $3, $4, $5)`,
			d.RequestID, string(d.Outcome), d.Checker, d.Reason, d.DecidedAt)
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) {
				switch {
				case pgErr.Code == "23505":
					return approval.ErrNotPending
				case pgErr.Code == "23514" && strings.Contains(pgErr.Message, "expired"):
					return approval.ErrExpired
				case pgErr.Code == "23514" && strings.Contains(pgErr.Message, "four eyes"):
					return approval.ErrSelfApproval
				case pgErr.Code == "23514" && strings.Contains(pgErr.Message, "withdraw"):
					return approval.ErrNotMaker
				}
			}
			return fmt.Errorf("postgres: insert decision: %w", err)
		}
		return hook(ctx)
	})
}

// RecordExecution stores one attempt to carry out an approved request.
// A second success is not stored (the action took effect once) and
// reports recorded=false.
func (s *Store) RecordExecution(ctx context.Context, e approval.Execution) (recorded bool, err error) {
	tag, err := s.Pool.Exec(ctx, `
		INSERT INTO approval_executions (id, request_id, outcome, detail, executed_by, executed_at)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (request_id) WHERE outcome = 'SUCCEEDED' DO NOTHING`,
		e.ID, e.RequestID, string(e.Outcome), e.Detail, e.ExecutedBy, e.ExecutedAt)
	if err != nil {
		return false, fmt.Errorf("postgres: insert execution: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

// WithExecutionLock runs fn holding a Postgres advisory lock on the
// request, so two replicas (or two clicks) never carry out the same
// approved request at the same time. ErrBusy if the lock is held.
func (s *Store) WithExecutionLock(ctx context.Context, requestID string, fn func(ctx context.Context) error) error {
	conn, err := s.Pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	key := lockKey(requestID)
	var got bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, key).Scan(&got); err != nil {
		return fmt.Errorf("postgres: execution lock: %w", err)
	}
	if !got {
		return ErrBusy
	}
	defer func() { _, _ = conn.Exec(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock($1)`, key) }()
	return fn(ctx)
}

// lockKey namespaces the advisory lock to this service's requests.
func lockKey(requestID string) int64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte("backoffice.approval:" + requestID))
	return int64(h.Sum64()) // #nosec G115 -- a hash; wrapping is fine
}

const stateQuery = `
	SELECT r.id, r.kind, r.params, r.target_type, r.target_id, r.reason, r.maker, r.created_at, r.expires_at,
	       d.outcome, d.checker, d.reason, d.decided_at,
	       e.id, e.outcome, e.detail, e.executed_by, e.executed_at,
	       EXISTS (SELECT 1 FROM approval_executions x WHERE x.request_id = r.id AND x.outcome = 'SUCCEEDED')
	FROM approval_requests r
	LEFT JOIN approval_decisions d ON d.request_id = r.id
	LEFT JOIN LATERAL (
		SELECT * FROM approval_executions x WHERE x.request_id = r.id
		ORDER BY (x.outcome = 'SUCCEEDED') DESC, x.executed_at DESC, x.id DESC LIMIT 1
	) e ON true`

// Get returns a request with its decision and execution state.
func (s *Store) Get(ctx context.Context, id string) (approval.State, error) {
	st, err := scanState(s.Pool.QueryRow(ctx, stateQuery+` WHERE r.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return approval.State{}, ErrNotFound
	}
	return st, err
}

// Filter narrows List.
type Filter struct {
	Status approval.Status // "" for any
	Kind   approval.Kind   // "" for any
	Limit  int
}

// List returns requests matching f, newest first.
func (s *Store) List(ctx context.Context, f Filter, now time.Time) ([]approval.State, error) {
	var where []string
	args := []any{}
	arg := func(v any) string { args = append(args, v); return fmt.Sprintf("$%d", len(args)) }
	switch f.Status {
	case "":
	case approval.Pending:
		where = append(where, "d.request_id IS NULL AND r.expires_at > "+arg(now))
	case approval.Expired:
		where = append(where, "d.request_id IS NULL AND r.expires_at <= "+arg(now))
	default:
		where = append(where, "d.outcome = "+arg(string(f.Status)))
	}
	if f.Kind != "" {
		where = append(where, "r.kind = "+arg(string(f.Kind)))
	}
	q := stateQuery
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	q += " ORDER BY r.created_at DESC, r.id DESC LIMIT " + arg(limit)
	rows, err := s.Pool.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("postgres: list requests: %w", err)
	}
	defer rows.Close()
	var out []approval.State
	for rows.Next() {
		st, err := scanState(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

func scanState(row pgx.Row) (approval.State, error) {
	var (
		st                                approval.State
		kind                              string
		params                            []byte
		dOutcome, dChecker, dReason       *string
		dAt                               *time.Time
		eID, eOutcome, eDetail, eExecutor *string
		eAt                               *time.Time
	)
	err := row.Scan(&st.ID, &kind, &params, &st.TargetType, &st.TargetID, &st.Reason, &st.Maker, &st.CreatedAt, &st.ExpiresAt,
		&dOutcome, &dChecker, &dReason, &dAt,
		&eID, &eOutcome, &eDetail, &eExecutor, &eAt, &st.Succeeded)
	if err != nil {
		return approval.State{}, err
	}
	st.Kind = approval.Kind(kind)
	if err := json.Unmarshal(params, &st.Params); err != nil {
		return approval.State{}, fmt.Errorf("postgres: decode params: %w", err)
	}
	if dOutcome != nil {
		st.Decision = &approval.Decision{RequestID: st.ID, Outcome: approval.Outcome(*dOutcome), Checker: *dChecker, Reason: *dReason, DecidedAt: *dAt}
	}
	if eID != nil {
		st.LastExecution = &approval.Execution{ID: *eID, RequestID: st.ID, Outcome: approval.ExecutionOutcome(*eOutcome), Detail: *eDetail, ExecutedBy: *eExecutor, ExecutedAt: *eAt}
	}
	return st, nil
}

// Note is a customer case note.
type Note struct {
	ID        string
	UserID    string
	Author    string
	Body      string
	CreatedAt time.Time
}

// AddNote stores a note.
func (s *Store) AddNote(ctx context.Context, n Note, hook Hook) error {
	return s.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO customer_notes (id, user_id, author, body, created_at) VALUES ($1, $2, $3, $4, $5)`,
			n.ID, n.UserID, n.Author, n.Body, n.CreatedAt); err != nil {
			return fmt.Errorf("postgres: insert note: %w", err)
		}
		return hook(ctx)
	})
}

// ListNotes returns a customer's notes, newest first.
func (s *Store) ListNotes(ctx context.Context, userID string, limit int) ([]Note, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT id, user_id, author, body, created_at FROM customer_notes
		WHERE user_id = $1 ORDER BY created_at DESC, id DESC LIMIT $2`, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("postgres: list notes: %w", err)
	}
	defer rows.Close()
	var out []Note
	for rows.Next() {
		var n Note
		if err := rows.Scan(&n.ID, &n.UserID, &n.Author, &n.Body, &n.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (s *Store) inTx(ctx context.Context, fn func(pgx.Tx) error) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
