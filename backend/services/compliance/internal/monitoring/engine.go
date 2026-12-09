package monitoring

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// CaseSLA is how long a case may stay open before it is overdue.
const CaseSLA = 24 * time.Hour

// Disposition is how a case was closed.
type Disposition string

// Dispositions.
const (
	FalsePositive  Disposition = "FALSE_POSITIVE"
	Escalated      Disposition = "ESCALATED"
	ReportFiled    Disposition = "REPORT_FILED"
	CustomerExited Disposition = "CUSTOMER_EXITED"
)

// Valid says whether d is a known disposition.
func (d Disposition) Valid() bool {
	switch d {
	case FalsePositive, Escalated, ReportFiled, CustomerExited:
		return true
	}
	return false
}

// Case is what a hold-worthy assessment opens: the rules that fired with
// their evidence, the score, and when it is due.
type Case struct {
	ID         string
	TransferID string
	UserID     string
	Score      int
	Hits       []Hit
	OpenedAt   time.Time
	DueAt      time.Time
}

// Status of a case, derived from its append-only events.
type Status string

// Statuses.
const (
	StatusOpen     Status = "OPEN"
	StatusAssigned Status = "ASSIGNED"
	StatusClosed   Status = "CLOSED"
)

// CaseEvent is one thing that happened to a case.
type CaseEvent struct {
	CaseID      string
	Kind        string // OPENED, ASSIGNED, NOTE, CLOSED
	Actor       string
	Note        string
	Disposition Disposition // CLOSED only
	At          time.Time
}

// Report is an immutable suspicious-transaction report recorded from a
// monitoring case. Narrative is plaintext only in memory; the Postgres store
// encrypts it with the compliance subject key before persistence.
type Report struct {
	ID             string
	CaseID         string
	UserID         string
	IdempotencyKey string
	Narrative      string
	FiledBy        string
	FiledAt        time.Time
}

// Case event kinds.
const (
	EventOpened   = "OPENED"
	EventAssigned = "ASSIGNED"
	EventNote     = "NOTE"
	EventClosed   = "CLOSED"
)

// Store is the persistence boundary.
type Store interface {
	// Facts gathers what rules need about t, excluding t itself.
	Facts(ctx context.Context, t Transfer, now time.Time) (Facts, error)
	// RecordEvent notes the transfer for later facts; once per transfer.
	RecordEvent(ctx context.Context, t Transfer, now time.Time) error
	// OpenCase stores the case and returns it; a transfer has one case, so a
	// repeat returns the stored one.
	OpenCase(ctx context.Context, c Case) (Case, error)
	AddCaseEvent(ctx context.Context, e CaseEvent) error
	CaseEvents(ctx context.Context, caseID string) ([]CaseEvent, error)
	GetCase(ctx context.Context, id string) (Case, bool, error)
	// FileReport atomically appends the report and the REPORT_FILED close
	// event. Replaying the same idempotency key returns the original report.
	FileReport(ctx context.Context, report Report) (Report, error)
}

// Assessment is the engine's decision on one transfer.
type Assessment struct {
	Hits   []Hit
	Score  int
	Hold   bool
	CaseID string // set when a case was opened
}

// Engine runs the rules.
type Engine struct {
	Store    Store
	Rules    []Rule
	Corridor map[string]Risk // by partner; default LOW
	NewID    func() string
	Now      func() time.Time
}

// Assess records the transfer, evaluates every rule and, if a rule asks for a
// hold or the score reaches ReviewScore, opens a case. Idempotent per
// transfer. An error means it could not decide; callers must not approve.
func (e *Engine) Assess(ctx context.Context, t Transfer) (Assessment, error) {
	now := e.Now()
	f, err := e.Store.Facts(ctx, t, now)
	if err != nil {
		return Assessment{}, fmt.Errorf("monitoring: facts: %w", err)
	}
	partner, _, _ := strings.Cut(t.Payee, ":")
	f.Corridor = e.Corridor[partner]
	if f.Corridor == "" {
		f.Corridor = RiskLow
	}
	if err := e.Store.RecordEvent(ctx, t, now); err != nil {
		return Assessment{}, fmt.Errorf("monitoring: record: %w", err)
	}

	var a Assessment
	for _, r := range e.Rules {
		if h := r.Eval(f); h != nil {
			a.Hits = append(a.Hits, *h)
			a.Hold = a.Hold || h.Hold
		}
	}
	a.Score = Score(a.Hits, f.PriorCases)
	if a.Score >= ReviewScore {
		a.Hold = true
	}
	if !a.Hold {
		return a, nil
	}
	c, err := e.Store.OpenCase(ctx, Case{
		ID: e.NewID(), TransferID: t.ID, UserID: t.UserID, Score: a.Score, Hits: a.Hits, OpenedAt: now, DueAt: now.Add(CaseSLA),
	})
	if err != nil {
		return Assessment{}, fmt.Errorf("monitoring: open case: %w", err)
	}
	a.CaseID = c.ID
	return a, nil
}

// ErrCaseNotFound is returned for an unknown case.
var ErrCaseNotFound = errors.New("monitoring: case not found")

// ErrCaseClosed is returned when a closed case is changed.
var ErrCaseClosed = errors.New("monitoring: case is closed")

// Report errors.
var (
	ErrReportExists      = errors.New("monitoring: case already has a report")
	ErrReportKeyConflict = errors.New("monitoring: report idempotency key conflicts with existing report")
)

// FileReport records an STR and closes its case in one store transaction.
// The report key is supplied by the operator workflow and is safe to retry.
func (e *Engine) FileReport(ctx context.Context, caseID, key, actor, narrative string) (Report, error) {
	if strings.TrimSpace(key) == "" || strings.TrimSpace(actor) == "" || strings.TrimSpace(narrative) == "" {
		return Report{}, errors.New("monitoring: report key, filer and narrative are required")
	}
	if len(narrative) > 32*1024 {
		return Report{}, errors.New("monitoring: report narrative exceeds 32 KiB")
	}
	c, found, err := e.Store.GetCase(ctx, caseID)
	if err != nil {
		return Report{}, err
	}
	if !found {
		return Report{}, ErrCaseNotFound
	}
	return e.Store.FileReport(ctx, Report{ID: e.NewID(), CaseID: caseID, UserID: c.UserID, IdempotencyKey: key, Narrative: narrative, FiledBy: actor, FiledAt: e.Now()})
}

// CaseStatus derives a case's status from its events.
func CaseStatus(events []CaseEvent) Status {
	st := StatusOpen
	for _, ev := range events {
		switch ev.Kind {
		case EventAssigned:
			st = StatusAssigned
		case EventClosed:
			return StatusClosed
		}
	}
	return st
}

// Assign gives a case to a reviewer.
func (e *Engine) Assign(ctx context.Context, caseID, reviewer string) error {
	return e.add(ctx, CaseEvent{CaseID: caseID, Kind: EventAssigned, Actor: reviewer})
}

// AddNote attaches evidence or a comment.
func (e *Engine) AddNote(ctx context.Context, caseID, actor, note string) error {
	if strings.TrimSpace(note) == "" {
		return errors.New("monitoring: a note needs text")
	}
	return e.add(ctx, CaseEvent{CaseID: caseID, Kind: EventNote, Actor: actor, Note: note})
}

// Close ends a case with a disposition and the reason for it.
func (e *Engine) Close(ctx context.Context, caseID, actor string, d Disposition, note string) error {
	if !d.Valid() || strings.TrimSpace(note) == "" {
		return errors.New("monitoring: closing needs a known disposition and a note")
	}
	return e.add(ctx, CaseEvent{CaseID: caseID, Kind: EventClosed, Actor: actor, Note: note, Disposition: d})
}

func (e *Engine) add(ctx context.Context, ev CaseEvent) error {
	if strings.TrimSpace(ev.Actor) == "" {
		return errors.New("monitoring: an actor is required")
	}
	_, found, err := e.Store.GetCase(ctx, ev.CaseID)
	if err != nil {
		return err
	}
	if !found {
		return ErrCaseNotFound
	}
	events, err := e.Store.CaseEvents(ctx, ev.CaseID)
	if err != nil {
		return err
	}
	if CaseStatus(events) == StatusClosed {
		return ErrCaseClosed
	}
	ev.At = e.Now()
	return e.Store.AddCaseEvent(ctx, ev)
}
