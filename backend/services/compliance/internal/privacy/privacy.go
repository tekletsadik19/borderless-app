// Package privacy is what compliance does with personal data after the fact:
// closing a person's data at the end of the AML retention period (erasure by
// destroying their key), and giving a person a copy of what is held about
// them (the data-subject access request).
//
// Erasure waits for retention. A request is recorded at once and the account
// stops sending money; the key is destroyed only when the retention period
// after the person's last activity has passed (AML record keeping outranks
// erasure until then). The ledger, audit and check rows keep their amounts
// and IDs; only what is sealed becomes unreadable.
package privacy

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/borderless/backend/services/compliance/internal/kyc"
	"github.com/borderless/backend/services/compliance/internal/travel"
)

// RetentionYears is how long after a person's last activity their records are
// kept (AML record keeping; the DPO confirms the figure, see
// docs/compliance/data-retention.md).
const RetentionYears = 5

// Request is a recorded erasure request.
type Request struct {
	UserID      string
	Reason      string
	RequestedAt time.Time
	// RetainUntil is when the key may be destroyed.
	RetainUntil time.Time
	// ShreddedAt is zero until it has been.
	ShreddedAt time.Time
}

// Store is the persistence boundary.
type Store interface {
	// LastActivity is the latest time anything was recorded about the user.
	LastActivity(ctx context.Context, userID string) (time.Time, bool, error)
	// PutRequest records the request unless the user has one, and returns the
	// stored one.
	PutRequest(ctx context.Context, r Request) (Request, error)
	GetRequest(ctx context.Context, userID string) (Request, bool, error)
	// Due lists requests whose RetainUntil has passed and that are not yet shredded.
	Due(ctx context.Context, now time.Time, limit int) ([]Request, error)
	// MarkShredded records that the key was destroyed.
	MarkShredded(ctx context.Context, userID string, at time.Time) error
	// TransferRows lists a user's stored travel records.
	TransferRows(ctx context.Context, userID string) ([]travel.Row, error)
	KycHistory(ctx context.Context, userID string) ([]kyc.Transition, error)
}

// Shredder destroys a subject's key (piivault.Vault).
type Shredder interface {
	Shred(ctx context.Context, subjectID, reason string) error
}

// Service runs requests and exports.
type Service struct {
	Store    Store
	Shredder Shredder
	Travel   *travel.Service
	Identity interface {
		PayerIdentity(ctx context.Context, userID string) (kyc.PayerIdentity, error)
	}
	Now func() time.Time
}

// RequestErasure records that userID asks to be erased, or that their
// account is closed. It is idempotent. With no recorded activity there is
// nothing to retain, so it is due at once.
func (s *Service) RequestErasure(ctx context.Context, userID, reason string) (Request, error) {
	if strings.TrimSpace(userID) == "" || strings.TrimSpace(reason) == "" {
		return Request{}, errors.New("privacy: user and reason are required")
	}
	now := s.Now()
	until := now
	last, found, err := s.Store.LastActivity(ctx, userID)
	if err != nil {
		return Request{}, fmt.Errorf("privacy: last activity: %w", err)
	}
	if found {
		until = last.AddDate(RetentionYears, 0, 0)
	}
	r, err := s.Store.PutRequest(ctx, Request{UserID: userID, Reason: reason, RequestedAt: now, RetainUntil: until})
	if err != nil {
		return Request{}, fmt.Errorf("privacy: record request: %w", err)
	}
	return r, nil
}

// Restricted says whether the account is closed or being erased: it must not
// send money.
func (s *Service) Restricted(ctx context.Context, userID string) (bool, error) {
	_, found, err := s.Store.GetRequest(ctx, userID)
	if err != nil {
		return false, fmt.Errorf("privacy: restricted: %w", err)
	}
	return found, nil
}

// ProcessDue destroys the key of every request whose retention has ended and
// returns how many it did. A failure on one stops the run (the rest wait for
// the next tick); the failed one stays due.
func (s *Service) ProcessDue(ctx context.Context, limit int) (int, error) {
	due, err := s.Store.Due(ctx, s.Now(), limit)
	if err != nil {
		return 0, fmt.Errorf("privacy: due: %w", err)
	}
	n := 0
	for _, r := range due {
		if err := s.Shredder.Shred(ctx, r.UserID, "retention ended: "+r.Reason); err != nil {
			return n, fmt.Errorf("privacy: shred %s: %w", r.UserID, err)
		}
		if err := s.Store.MarkShredded(ctx, r.UserID, s.Now()); err != nil {
			return n, fmt.Errorf("privacy: mark shredded: %w", err)
		}
		n++
	}
	return n, nil
}

// Export is the copy of a person's data this service holds.
type Export struct {
	UserID      string
	GeneratedAt time.Time
	// Erased: the key was destroyed, so the personal data below is gone.
	Erased bool
	// ErasureRequest is set when one is recorded.
	ErasureRequest *Request
	Identity       *kyc.PayerIdentity
	KycHistory     []KycStep
	Transfers      []Transfer
	// Withheld names what is deliberately not included.
	Withheld []string
}

// KycStep is one change of a person's verification state.
type KycStep struct {
	From, To string
	At       time.Time
}

// Transfer is the payer and payee information recorded for one transfer.
type Transfer struct {
	TransferID  string
	At          time.Time
	AmountMinor int64
	Currency    string
	Payer       string
	PayerBorn   string
	PayerFrom   string
	Payee       string
	PayeeAcct   string
	// Unreadable: the sealed part could not be opened (erased).
	Unreadable bool
}

// Export gathers what is held about userID. Sealed data of an erased person
// is reported as erased, never silently dropped. Screening results and
// monitoring cases are withheld: telling a person what they were screened
// for or flagged by is tipping off, and the law exempts them from access.
func (s *Service) Export(ctx context.Context, userID string) (Export, error) {
	out := Export{UserID: userID, GeneratedAt: s.Now(), Withheld: []string{
		"sanctions and PEP screening results", "transaction monitoring cases and risk scores",
	}}
	if req, found, err := s.Store.GetRequest(ctx, userID); err != nil {
		return Export{}, err
	} else if found {
		out.ErasureRequest = &req
		out.Erased = !req.ShreddedAt.IsZero()
	}

	id, err := s.Identity.PayerIdentity(ctx, userID)
	switch {
	case err == nil:
		out.Identity = &id
	case errors.Is(err, kyc.ErrIdentityUnavailable):
		// never recorded, or erased
	default:
		return Export{}, fmt.Errorf("privacy: identity: %w", err)
	}

	hist, err := s.Store.KycHistory(ctx, userID)
	if err != nil {
		return Export{}, fmt.Errorf("privacy: kyc history: %w", err)
	}
	for _, h := range hist {
		out.KycHistory = append(out.KycHistory, KycStep{From: string(h.From), To: string(h.To), At: h.At})
	}

	rows, err := s.Store.TransferRows(ctx, userID)
	if err != nil {
		return Export{}, fmt.Errorf("privacy: transfers: %w", err)
	}
	for _, row := range rows {
		t := Transfer{TransferID: row.TransferID, At: row.CreatedAt, AmountMinor: row.AmountMinor, Currency: row.Currency}
		rec, err := s.Travel.Open(ctx, row)
		switch {
		case err == nil:
			t.Payer, t.PayerBorn, t.PayerFrom = rec.Info.PayerName, rec.Info.PayerDateOfBirth, rec.Info.PayerCountry
			t.Payee, t.PayeeAcct = rec.Info.PayeeName, rec.Info.PayeeAccount
		case errors.Is(err, travel.ErrUnreadable):
			t.Unreadable = true
		default:
			return Export{}, fmt.Errorf("privacy: open transfer %s: %w", row.TransferID, err)
		}
		out.Transfers = append(out.Transfers, t)
	}
	return out, nil
}
