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

type Status string

const (
	StatusOpen      Status = "OPEN"
	StatusAtRisk    Status = "AT_RISK"
	StatusSatisfied Status = "SATISFIED"
	StatusRetired   Status = "RETIRED"
)

func (s Status) Valid() bool {
	switch s {
	case StatusOpen, StatusAtRisk, StatusSatisfied, StatusRetired:
		return true
	}
	return false
}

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
	ErrInvalid = errors.New("regulatory: invalid obligation")
	ErrExists  = errors.New("regulatory: obligation already exists")
)

type Store interface {
	Put(ctx context.Context, obligation Obligation) error
	AddEvent(ctx context.Context, event Event) error
	Get(ctx context.Context, id string, version int) (Obligation, bool, error)
	Due(ctx context.Context, now time.Time, limit int) ([]Obligation, error)
}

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

func ValidateEvent(e Event) error {
	if strings.TrimSpace(e.ObligationID) == "" || e.Version < 1 || !e.Status.Valid() || strings.TrimSpace(e.Note) == "" || strings.TrimSpace(e.Actor) == "" || e.At.IsZero() {
		return ErrInvalid
	}
	return nil
}
