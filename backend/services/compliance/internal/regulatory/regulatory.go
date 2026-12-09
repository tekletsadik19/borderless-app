// Package regulatory stores the engineering side of the regulatory register.
// It records obligations and append-only review events; legal owners still
// decide applicability, interpretation and sign-off.
package regulatory

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"
)

// Status describes the current review state of a regulatory obligation.
type Status string

const (
	// StatusOpen means the obligation is active and has not been assessed as at risk.
	StatusOpen Status = "OPEN"
	// StatusAtRisk means the obligation needs remediation or owner attention.
	StatusAtRisk Status = "AT_RISK"
	// StatusSatisfied means the obligation's current controls are satisfied.
	StatusSatisfied Status = "SATISFIED"
	// StatusRetired means the obligation is no longer active.
	StatusRetired Status = "RETIRED"
)

// Valid reports whether s is a supported obligation status.
func (s Status) Valid() bool {
	switch s {
	case StatusOpen, StatusAtRisk, StatusSatisfied, StatusRetired:
		return true
	}
	return false
}

// Obligation is a versioned entry in the regulatory register.
type Obligation struct {
	ID           string
	Version      int
	Jurisdiction string
	Authority    string
	Title        string
	Summary      string
	SourceURL    string
	EffectiveAt  time.Time
	ReviewDueAt  time.Time
	Owner        string
	Status       Status
	CreatedAt    time.Time
}

// Event records an append-only review or status change for an obligation.
type Event struct {
	ID           string
	ObligationID string
	Version      int
	Status       Status
	Note         string
	Actor        string
	At           time.Time
}

var (
	// ErrInvalid indicates that an obligation or event failed validation.
	ErrInvalid = errors.New("regulatory: invalid obligation")
	// ErrExists indicates that the obligation version already exists.
	ErrExists = errors.New("regulatory: obligation already exists")
)

// Store persists versioned obligations and their append-only events.
type Store interface {
	Put(ctx context.Context, obligation Obligation) error
	AddEvent(ctx context.Context, event Event) error
	Get(ctx context.Context, id string, version int) (Obligation, bool, error)
	Due(ctx context.Context, now time.Time, limit int) ([]Obligation, error)
}

// Validate checks the fields required for a durable regulatory obligation.
func Validate(o Obligation) error {
	if strings.TrimSpace(o.ID) == "" || o.Version < 1 || strings.TrimSpace(o.Jurisdiction) == "" ||
		strings.TrimSpace(o.Authority) == "" || strings.TrimSpace(o.Title) == "" || strings.TrimSpace(o.Summary) == "" ||
		strings.TrimSpace(o.Owner) == "" || !o.Status.Valid() || o.EffectiveAt.IsZero() || o.ReviewDueAt.IsZero() || o.CreatedAt.IsZero() ||
		o.ReviewDueAt.Before(o.EffectiveAt) {
		return ErrInvalid
	}
	u, err := url.Parse(o.SourceURL)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return ErrInvalid
	}
	return nil
}

// ValidateEvent checks the fields required for a durable review event.
func ValidateEvent(e Event) error {
	if strings.TrimSpace(e.ObligationID) == "" || e.Version < 1 || !e.Status.Valid() || strings.TrimSpace(e.Note) == "" || strings.TrimSpace(e.Actor) == "" || e.At.IsZero() {
		return ErrInvalid
	}
	return nil
}
