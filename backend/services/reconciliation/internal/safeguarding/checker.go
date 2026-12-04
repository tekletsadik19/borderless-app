package safeguarding

import (
	"context"
	"errors"
	"log/slog"
	"time"
)

// Log messages alerting matches on.
const (
	ShortfallMessage        = "safeguarding shortfall"
	ExcessMessage           = "safeguarding excess"
	MissingStatementMessage = "safeguarding statement missing"
)

// Required reads what is owed to customers in a currency at the end of a
// value date (before the next midnight).
type Required interface {
	Owed(ctx context.Context, currency string, endOfDay time.Time) (int64, error)
}

// Result is one check, as stored.
type Result struct {
	ID          string
	ValueDate   time.Time
	Currency    string
	Outcome     Outcome
	Required    int64
	Held        *int64
	StatementID string
	CheckedAt   time.Time
}

// Store is the evidence the checker reads and writes.
type Store interface {
	ClosingBalance(ctx context.Context, valueDate time.Time, currency string) (held int64, statementID string, found bool, err error)
	SaveResult(ctx context.Context, r Result) (Result, error)
	LatestOutcome(ctx context.Context, valueDate time.Time, currency string) (Outcome, bool, error)
}

// Checker runs the daily safeguarding check.
type Checker struct {
	Required        Required
	Store           Store
	Logger          *slog.Logger
	ExcessTolerance int64 // minor units the bank may hold above what is owed
	// StatementDueBy is how long after the value date's end the bank's
	// statement may still be missing before it is reported (default 12h).
	StatementDueBy time.Duration
	Now            func() time.Time
}

func (c *Checker) now() time.Time {
	if c.Now != nil {
		return c.Now().UTC()
	}
	return time.Now().UTC()
}

// Check compares what is owed with what the bank held at the end of
// valueDate, stores the result and logs a breach.
func (c *Checker) Check(ctx context.Context, valueDate time.Time, currency string) (Result, error) {
	day := time.Date(valueDate.Year(), valueDate.Month(), valueDate.Day(), 0, 0, 0, 0, time.UTC)
	end := day.Add(24 * time.Hour)
	owed, err := c.Required.Owed(ctx, currency, end)
	if err != nil {
		return Result{}, err
	}
	held, stmt, found, err := c.Store.ClosingBalance(ctx, day, currency)
	if err != nil {
		return Result{}, err
	}
	r := Result{ValueDate: day, Currency: currency, Required: owed, StatementID: stmt, CheckedAt: c.now()}
	if !found {
		r.Outcome = NoStatement
	} else {
		r.Held = &held
		r.Outcome = Decide(owed, held, c.ExcessTolerance)
	}
	if r, err = c.Store.SaveResult(ctx, r); err != nil {
		return Result{}, err
	}

	attrs := []any{"value_date", day.Format(time.DateOnly), "currency", currency, "required_minor", owed}
	switch r.Outcome {
	case Shortfall:
		c.Logger.Error(ShortfallMessage, append(attrs, "held_minor", held, "shortfall_minor", owed-held)...)
	case Excess:
		c.Logger.Warn(ExcessMessage, append(attrs, "held_minor", held, "excess_minor", held-owed)...)
	case NoStatement:
		due := c.StatementDueBy
		if due <= 0 {
			due = 12 * time.Hour
		}
		if c.now().After(end.Add(due)) {
			c.Logger.Error(MissingStatementMessage, attrs...)
		}
	case OK:
		c.Logger.Info("safeguarding check passed", append(attrs, "held_minor", held)...)
	}
	return r, nil
}

// Daily checks yesterday for each currency unless a final result (anything
// but NO_STATEMENT) is already stored. Run it from a scheduler tick.
func (c *Checker) Daily(ctx context.Context, currencies []string) error {
	now := c.now()
	yesterday := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -1)
	var firstErr error
	for _, cur := range currencies {
		outcome, ok, err := c.Store.LatestOutcome(ctx, yesterday, cur)
		if err != nil {
			firstErr = errors.Join(firstErr, err)
			continue
		}
		if ok && outcome != NoStatement {
			continue
		}
		if _, err := c.Check(ctx, yesterday, cur); err != nil {
			firstErr = errors.Join(firstErr, err)
		}
	}
	return firstErr
}
