package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/services/reconciliation/internal/recon"
)

// Errors.
var (
	ErrNotFound   = errors.New("not found")
	ErrNotABreak  = errors.New("only a break can be resolved")
	ErrNotCurrent = errors.New("a newer run has superseded this item")
)

// Run is a stored reconciliation run.
type Run struct {
	ID              string
	PartnerID       string
	ValueDate       time.Time
	StartedAt       time.Time
	Summary         recon.Summary
	MatchRate       float64
	Simulated       bool
	StatementSHA256 string
}

// StoredItem is an item with its identity and resolution state.
type StoredItem struct {
	ID        string
	RunID     string
	PartnerID string
	ValueDate time.Time
	Resolved  bool
	recon.Item
}

// Statement is the raw statement as received.
type Statement struct {
	ContentType string
	Raw         []byte
	SHA256      string
}

// Store persists reconciliation evidence.
type Store struct{ Pool *pgxpool.Pool }

// SaveRun writes a run, its raw statement and its items in one
// transaction, and returns the run.
func (s *Store) SaveRun(ctx context.Context, run Run, st Statement, items []recon.Item) (Run, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return Run{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if run.ID == "" {
		run.ID = uuid.NewString()
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO recon_runs (id, partner_id, value_date, started_at, matched, pending, breaks, match_rate, simulated, statement_sha256)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		run.ID, run.PartnerID, run.ValueDate, run.StartedAt, run.Summary.Matched, run.Summary.Pending, run.Summary.Breaks,
		run.MatchRate, run.Simulated, st.SHA256); err != nil {
		return Run{}, fmt.Errorf("postgres: insert run: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO recon_statements (run_id, content_type, raw, sha256) VALUES ($1, $2, $3, $4)`,
		run.ID, st.ContentType, st.Raw, st.SHA256); err != nil {
		return Run{}, fmt.Errorf("postgres: insert statement: %w", err)
	}
	batch := &pgx.Batch{}
	for _, it := range items {
		sm, sc := money(it.Statement)
		im, ic := money(it.Instructed)
		bm, bc := money(it.Booked)
		batch.Queue(`
			INSERT INTO recon_items (id, run_id, transfer_id, status, break_reason, matched_by,
				statement_minor, statement_currency, instructed_minor, instructed_currency, booked_minor, booked_currency, detail)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
			uuid.NewString(), run.ID, it.TransferID, string(it.Status), string(it.Reason), it.MatchedBy, sm, sc, im, ic, bm, bc, it.Detail)
	}
	if err := tx.SendBatch(ctx, batch).Close(); err != nil {
		return Run{}, fmt.Errorf("postgres: insert items: %w", err)
	}
	run.StatementSHA256 = st.SHA256
	return run, tx.Commit(ctx)
}

func money(m *recon.Money) (*int64, *string) {
	if m == nil {
		return nil, nil
	}
	return &m.Minor, &m.Currency
}

func toMoney(minor *int64, cur *string) *recon.Money {
	if minor == nil || cur == nil {
		return nil
	}
	return &recon.Money{Minor: *minor, Currency: *cur}
}

const runCols = `id::text, partner_id, value_date, started_at, matched, pending, breaks, match_rate, simulated, statement_sha256`

func scanRun(row pgx.Row) (Run, error) {
	var r Run
	err := row.Scan(&r.ID, &r.PartnerID, &r.ValueDate, &r.StartedAt, &r.Summary.Matched, &r.Summary.Pending, &r.Summary.Breaks, &r.MatchRate, &r.Simulated, &r.StatementSHA256)
	if errors.Is(err, pgx.ErrNoRows) {
		return Run{}, ErrNotFound
	}
	return r, err
}

// LatestRun returns the most recent run for a partner and value date.
func (s *Store) LatestRun(ctx context.Context, partnerID string, valueDate time.Time) (Run, error) {
	return scanRun(s.Pool.QueryRow(ctx, `SELECT `+runCols+` FROM recon_runs WHERE partner_id = $1 AND value_date = $2 ORDER BY started_at DESC LIMIT 1`,
		partnerID, valueDate))
}

// GetRun returns a run and its items.
func (s *Store) GetRun(ctx context.Context, id string) (Run, []StoredItem, error) {
	if _, err := uuid.Parse(id); err != nil {
		return Run{}, nil, ErrNotFound
	}
	run, err := scanRun(s.Pool.QueryRow(ctx, `SELECT `+runCols+` FROM recon_runs WHERE id = $1`, id))
	if err != nil {
		return Run{}, nil, err
	}
	items, err := s.items(ctx, `WHERE i.run_id = $1`, id)
	return run, items, err
}

// OpenExceptions returns unresolved breaks from the latest run of each
// (partner, value date), oldest value date first. partnerID "" means all.
func (s *Store) OpenExceptions(ctx context.Context, partnerID string) ([]StoredItem, error) {
	return s.items(ctx, `
		WHERE i.status = 'BREAK'
		  AND NOT EXISTS (SELECT 1 FROM recon_resolutions x WHERE x.item_id = i.id)
		  AND r.id = (SELECT id FROM recon_runs l WHERE l.partner_id = r.partner_id AND l.value_date = r.value_date ORDER BY started_at DESC LIMIT 1)
		  AND ($1 = '' OR r.partner_id = $1)`, partnerID)
}

func (s *Store) items(ctx context.Context, where string, arg any) ([]StoredItem, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT i.id::text, i.run_id::text, r.partner_id, r.value_date, i.transfer_id, i.status, i.break_reason, i.matched_by,
		       i.statement_minor, i.statement_currency, i.instructed_minor, i.instructed_currency, i.booked_minor, i.booked_currency, i.detail,
		       EXISTS (SELECT 1 FROM recon_resolutions x WHERE x.item_id = i.id)
		FROM recon_items i JOIN recon_runs r ON r.id = i.run_id
		`+where+`
		ORDER BY r.value_date, i.transfer_id, i.id`, arg)
	if err != nil {
		return nil, fmt.Errorf("postgres: list items: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (StoredItem, error) {
		var it StoredItem
		var status, reason string
		var sm, im, bm *int64
		var sc, ic, bc *string
		err := row.Scan(&it.ID, &it.RunID, &it.PartnerID, &it.ValueDate, &it.TransferID, &status, &reason, &it.MatchedBy,
			&sm, &sc, &im, &ic, &bm, &bc, &it.Detail, &it.Resolved)
		it.Status, it.Reason = recon.Status(status), recon.Reason(reason)
		it.Statement, it.Instructed, it.Booked = toMoney(sm, sc), toMoney(im, ic), toMoney(bm, bc)
		return it, err
	})
}

// Resolution is a break being resolved, as Resolve hands it to its
// beforeCommit hook.
type Resolution struct {
	ID         string
	ItemID     string
	RunID      string
	PartnerID  string
	TransferID string
	Actor      string
	Note       string
	Simulated  bool
}

// Resolve records how a person resolved a break in the current run. The
// resolution is written in a transaction that commits only if
// beforeCommit (the audit write) succeeds, so a resolution never exists
// without its audit record.
func (s *Store) Resolve(ctx context.Context, itemID, actor, note string, beforeCommit func(context.Context, Resolution) error) error {
	if _, err := uuid.Parse(itemID); err != nil {
		return ErrNotFound
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	res := Resolution{ID: uuid.NewString(), ItemID: itemID, Actor: actor, Note: note}
	var status string
	var current bool
	err = tx.QueryRow(ctx, `
		SELECT i.status, r.id::text, r.partner_id, i.transfer_id, r.simulated,
		       r.id = (SELECT id FROM recon_runs l WHERE l.partner_id = r.partner_id AND l.value_date = r.value_date ORDER BY started_at DESC LIMIT 1)
		FROM recon_items i JOIN recon_runs r ON r.id = i.run_id WHERE i.id = $1`, itemID).
		Scan(&status, &res.RunID, &res.PartnerID, &res.TransferID, &res.Simulated, &current)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return ErrNotFound
	case err != nil:
		return err
	case status != string(recon.Break):
		return ErrNotABreak
	case !current:
		return ErrNotCurrent
	}
	if _, err := tx.Exec(ctx, `INSERT INTO recon_resolutions (id, item_id, actor, note) VALUES ($1, $2, $3, $4)`,
		res.ID, itemID, actor, note); err != nil {
		return err
	}
	if err := beforeCommit(ctx, res); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
