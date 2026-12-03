// Package checks keeps proving the audit log has not been altered, rather
// than trusting the write-once triggers. It runs on a timer inside the
// audit service and:
//
//   - recomputes the whole hash chain and reports the first broken link;
//   - remembers the head it last verified and reports if that record has
//     since vanished or changed (the end of the chain being cut off, which
//     the chain alone cannot show);
//   - once a day, logs the previous UTC day's closing head (position and
//     hash) as an anchor. Copied somewhere the database's operators cannot
//     rewrite (log storage today; a write-once bucket later), anchors let
//     anyone prove the chain up to that point is the one that existed then.
//
// A broken chain is logged at error level as BrokenMessage, which is what
// alerting matches on until metrics land (#52).
package checks

import (
	"bytes"
	"context"
	"encoding/hex"
	"log/slog"
	"time"

	"github.com/borderless/backend/services/audit/internal/audit"
	"github.com/borderless/backend/services/audit/internal/postgres"
)

// BrokenMessage is the log message a broken chain is reported with.
const BrokenMessage = "audit chain broken"

// BrokenHeadRewritten is the reason given when the head a previous run
// verified is gone or different.
const BrokenHeadRewritten = "head_rewritten"

// Checker verifies the chain on a timer. Every replica runs one; an
// advisory lock lets only one of them work per tick.
type Checker struct {
	Store    *postgres.Store
	Logger   *slog.Logger
	Interval time.Duration // default 1h
	Now      func() time.Time

	seenSeq     int64
	seenHash    []byte
	anchoredDay time.Time
}

// Run checks immediately and then every Interval until ctx is cancelled.
func (c *Checker) Run(ctx context.Context) {
	interval := c.Interval
	if interval <= 0 {
		interval = time.Hour
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		if _, err := c.Tick(ctx); err != nil && ctx.Err() == nil {
			c.Logger.Error("audit chain check failed to run", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Tick verifies the chain once, unless another replica is doing it right
// now, and returns the first broken link (nil if the chain holds or the
// tick was skipped).
func (c *Checker) Tick(ctx context.Context) (*audit.BrokenLink, error) {
	conn, err := c.Store.Pool.Acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Release()
	var got bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtext('audit:checks'))`).Scan(&got); err != nil {
		return nil, err
	}
	if !got {
		return nil, nil
	}
	defer func() {
		_, _ = conn.Exec(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock(hashtext('audit:checks'))`)
	}()

	if broken, err := c.checkSeenHead(ctx); err != nil || broken != nil {
		return broken, err
	}
	check, err := c.Store.Verify(ctx, 0, 0)
	if err != nil {
		return nil, err
	}
	if b := check.Broken; b != nil {
		c.Logger.Error(BrokenMessage, "seq", b.Seq, "record_id", b.RecordID, "reason", b.Reason, "verified_before", check.Checked)
		return b, nil
	}
	if check.LastSeq > 0 {
		c.seenSeq, c.seenHash = check.LastSeq, check.LastHash
	}
	c.Logger.Info("audit chain verified", "records", check.Checked, "head_seq", check.LastSeq, "head_hash", hex.EncodeToString(check.LastHash))
	return nil, c.anchor(ctx)
}

// checkSeenHead reports the head a previous run verified if it is no
// longer there unchanged.
func (c *Checker) checkSeenHead(ctx context.Context) (*audit.BrokenLink, error) {
	if c.seenSeq == 0 {
		return nil, nil
	}
	hash, ok, err := c.Store.HashAt(ctx, c.seenSeq)
	if err != nil {
		return nil, err
	}
	if ok && bytes.Equal(hash, c.seenHash) {
		return nil, nil
	}
	b := &audit.BrokenLink{Seq: c.seenSeq, Reason: BrokenHeadRewritten}
	c.Logger.Error(BrokenMessage, "seq", b.Seq, "reason", b.Reason, "present", ok,
		"verified_hash", hex.EncodeToString(c.seenHash), "stored_hash", hex.EncodeToString(hash))
	return b, nil
}

// anchor logs yesterday's closing head, once per day per process.
func (c *Checker) anchor(ctx context.Context) error {
	now := time.Now
	if c.Now != nil {
		now = c.Now
	}
	n := now().UTC()
	today := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
	if c.anchoredDay.Equal(today) {
		return nil
	}
	seq, hash, err := c.Store.Head(ctx, today)
	if err != nil {
		return err
	}
	c.Logger.Info("audit chain anchor", "day", today.AddDate(0, 0, -1).Format(time.DateOnly), "head_seq", seq, "head_hash", hex.EncodeToString(hash))
	c.anchoredDay = today
	return nil
}
