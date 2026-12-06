// Package referral is the referral programme: a verified sender shares a code,
// a new user redeems it, and once the new user is verified and has sent real
// money, both are paid, once, through the ledger.
package referral

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Programme rules. Amounts are EUR minor units.
const (
	RewardEach         int64 = 500  // EUR 5.00 to each side
	QualifyingAmount   int64 = 2000 // the new user must complete a transfer of at least EUR 20.00
	MaxRewardedPerUser       = 20   // referrals paid per referrer, lifetime
	ExpiryAfter              = 60 * 24 * time.Hour
	Currency                 = "EUR"
)

// Status of a referral.
type Status string

// The statuses.
const (
	Pending  Status = "PENDING"
	Rewarded Status = "REWARDED"
	Rejected Status = "REJECTED"
)

// Reasons a referral is rejected.
const (
	ReasonExpired             = "EXPIRED"
	ReasonCapReached          = "CAP_REACHED"
	ReasonReferrerNotVerified = "REFERRER_NOT_VERIFIED"
)

// Referral links a referee to a referrer.
type Referral struct {
	ID, ReferrerID, RefereeID, Code string
	Status                          Status
	Reason                          string
	CreatedAt                       time.Time
}

// Errors.
var (
	ErrNotVerified     = errors.New("referral: only a verified sender can refer")
	ErrUnknownCode     = errors.New("referral: unknown code")
	ErrOwnCode         = errors.New("referral: you cannot use your own code")
	ErrAlreadyReferred = errors.New("referral: this account was already referred")
	ErrCodeTaken       = errors.New("referral: code taken")
)

// Store persists codes, referrals and rewards.
type Store interface {
	CodeOf(ctx context.Context, user string) (string, bool, error)
	// CreateCode stores a code for the user; ErrCodeTaken if another user has it.
	CreateCode(ctx context.Context, user, code string) error
	OwnerOf(ctx context.Context, code string) (string, bool, error)
	// CreateReferral returns the stored referral and whether it was new.
	CreateReferral(ctx context.Context, r Referral) (Referral, bool, error)
	ReferralOf(ctx context.Context, referee string) (Referral, bool, error)
	ListByReferrer(ctx context.Context, referrer string) ([]Referral, error)
	Pending(ctx context.Context, limit int) ([]Referral, error)
	// Settle moves a PENDING referral to a final status, once.
	Settle(ctx context.Context, id string, to Status, reason string) (bool, error)
	CountRewarded(ctx context.Context, referrer string) (int, error)
	// RecordRewards stores both rewards; a repeat is a no-op.
	RecordRewards(ctx context.Context, r Referral, amount int64) error
	Earned(ctx context.Context, user string) (int64, error)
}

// Verifier says whether a person passed KYC.
type Verifier interface {
	Verified(ctx context.Context, user string) (bool, error)
}

// Sends says whether a person has completed a transfer of at least min EUR.
type Sends interface {
	HasCompletedTransfer(ctx context.Context, user string, minEUR int64) (bool, error)
}

// Entry is a ledger line.
type Entry struct {
	AccountID   string
	AmountMinor int64
	Debit       bool
	Key         string
}

// Ledger books the rewards.
type Ledger interface {
	EnsureAccount(ctx context.Context, ownerType, ownerID, currency, accountType string) (string, error)
	Post(ctx context.Context, txID string, entries []Entry) error
}

// Service is the referral programme.
type Service struct {
	Store   Store
	KYC     Verifier
	Sends   Sends
	Ledger  Ledger
	Now     func() time.Time
	Logger  *slog.Logger
	NewCode func() string // for tests; default random
}

const alphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ" // no 0/O/1/I

func randomCode() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	var s strings.Builder
	for _, x := range b {
		s.WriteByte(alphabet[int(x)%len(alphabet)])
	}
	return s.String()
}

// Code returns the user's code, creating it on first use. Only a verified
// sender gets one.
func (s *Service) Code(ctx context.Context, user string) (string, error) {
	if c, ok, err := s.Store.CodeOf(ctx, user); err != nil || ok {
		return c, err
	}
	ok, err := s.KYC.Verified(ctx, user)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", ErrNotVerified
	}
	gen := s.NewCode
	if gen == nil {
		gen = randomCode
	}
	for i := 0; i < 5; i++ {
		c := gen()
		switch err := s.Store.CreateCode(ctx, user, c); {
		case err == nil:
			return c, nil
		case errors.Is(err, ErrCodeTaken):
			if got, ok, _ := s.Store.CodeOf(ctx, user); ok {
				return got, nil // a retry of ours won the race
			}
		default:
			return "", err
		}
	}
	return "", errors.New("referral: could not find a free code")
}

// Redeem links the new user to the code's owner. Nothing is paid yet.
func (s *Service) Redeem(ctx context.Context, referee, code string) (Referral, error) {
	code = strings.ToUpper(strings.TrimSpace(code))
	owner, ok, err := s.Store.OwnerOf(ctx, code)
	if err != nil {
		return Referral{}, err
	}
	if !ok {
		return Referral{}, ErrUnknownCode
	}
	if owner == referee {
		return Referral{}, ErrOwnCode
	}
	// A circular pair (A referred B, now B's code used by A) is refused too.
	if r, ok, _ := s.Store.ReferralOf(ctx, owner); ok && r.ReferrerID == referee {
		return Referral{}, ErrOwnCode
	}
	r, created, err := s.Store.CreateReferral(ctx, Referral{ID: uuid.NewString(), ReferrerID: owner, RefereeID: referee, Code: code, Status: Pending})
	if err != nil {
		return Referral{}, err
	}
	if !created && r.Code != code {
		return Referral{}, ErrAlreadyReferred
	}
	return r, nil
}

// Process looks at every pending referral and pays the ones that qualify.
// It returns how many reached a final status.
func (s *Service) Process(ctx context.Context) (int, error) {
	pending, err := s.Store.Pending(ctx, 200)
	if err != nil {
		return 0, err
	}
	done := 0
	for _, r := range pending {
		final, err := s.processOne(ctx, r)
		if err != nil {
			s.Logger.Warn("referral not processed", "referral", r.ID, "error", err)
			continue
		}
		if final {
			done++
		}
	}
	return done, nil
}

func (s *Service) reject(ctx context.Context, r Referral, reason string) (bool, error) {
	_, err := s.Store.Settle(ctx, r.ID, Rejected, reason)
	return err == nil, err
}

func (s *Service) processOne(ctx context.Context, r Referral) (bool, error) {
	if s.Now().Sub(r.CreatedAt) > ExpiryAfter {
		return s.reject(ctx, r, ReasonExpired)
	}
	referee, err := s.KYC.Verified(ctx, r.RefereeID)
	if err != nil || !referee {
		return false, err
	}
	sent, err := s.Sends.HasCompletedTransfer(ctx, r.RefereeID, QualifyingAmount)
	if err != nil || !sent {
		return false, err
	}
	referrer, err := s.KYC.Verified(ctx, r.ReferrerID)
	if err != nil {
		return false, err
	}
	if !referrer {
		return s.reject(ctx, r, ReasonReferrerNotVerified)
	}
	if n, err := s.Store.CountRewarded(ctx, r.ReferrerID); err != nil {
		return false, err
	} else if n >= MaxRewardedPerUser {
		return s.reject(ctx, r, ReasonCapReached)
	}
	// Pay. The ledger is idempotent on the entry keys, which come from the
	// referral id, so a crash between here and Settle re-posts nothing.
	if err := s.pay(ctx, r); err != nil {
		return false, err
	}
	if err := s.Store.RecordRewards(ctx, r, RewardEach); err != nil {
		return false, err
	}
	_, err = s.Store.Settle(ctx, r.ID, Rewarded, "")
	return err == nil, err
}

var ledgerNamespace = uuid.MustParse("6ba7b811-9dad-11d1-80b4-00c04fd430c8") // as wallet and transfers use

func ownerUUID(name string) string {
	return uuid.NewSHA1(ledgerNamespace, []byte("borderless:"+name)).String()
}

func (s *Service) pay(ctx context.Context, r Referral) error {
	pool, err := s.Ledger.EnsureAccount(ctx, "internal", ownerUUID("internal:rewards-pool"), Currency, "settlement")
	if err != nil {
		return err
	}
	referrer, err := s.Ledger.EnsureAccount(ctx, "user", ownerUUID("user:"+r.ReferrerID), Currency, "wallet")
	if err != nil {
		return err
	}
	referee, err := s.Ledger.EnsureAccount(ctx, "user", ownerUUID("user:"+r.RefereeID), Currency, "wallet")
	if err != nil {
		return err
	}
	return s.Ledger.Post(ctx, ownerUUID("tx:referral:"+r.ID), []Entry{
		{AccountID: pool, AmountMinor: 2 * RewardEach, Debit: true, Key: r.ID + ":pool"},
		{AccountID: referrer, AmountMinor: RewardEach, Key: r.ID + ":referrer"},
		{AccountID: referee, AmountMinor: RewardEach, Key: r.ID + ":referee"},
	})
}
