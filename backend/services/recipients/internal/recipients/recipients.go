// Package recipients is the sender's address book: who they pay, on which
// rail, and the name the payout partner has on record for that account.
// It never moves money. Name checks go through partner-adapters, so no
// partner SDK is imported here.
package recipients

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Rail is how the money reaches the recipient. Values match the iOS
// PayoutRail raw values, which are also the partner IDs partner-adapters
// knows.
type Rail string

// Rails at launch.
const (
	RailTelebirr   Rail = "telebirr"
	RailMpesa      Rail = "mpesa"
	RailKacha      Rail = "kacha"
	RailYaya       Rail = "yaya"
	RailBank       Rail = "bank"
	RailCBEBirr    Rail = "cbeBirr"
	RailCashPickup Rail = "cashPickup"
)

// HasAccountLookup reports whether the rail has an account a name check
// can run against. Cash pickup identifies the recipient in person.
func (r Rail) HasAccountLookup() bool { return r != RailCashPickup }

// CashPickupLocations are the agent locations a cash-pickup recipient can
// collect at (#45). Simulated until a pickup network is signed; the IDs
// match the iOS CashPickupLocation raw values.
var CashPickupLocations = map[string]bool{
	"addisAbabaBole": true, "addisAbabaMerkato": true, "adama": true,
	"bahirDar": true, "hawassa": true, "mekelle": true,
}

// MaxPerSender caps how many recipients one sender can save, which limits
// the damage of a compromised account being used to fan out payouts.
const MaxPerSender = 50

// Recipient is one saved recipient.
type Recipient struct {
	ID           string
	UserID       string
	Rail         Rail
	AccountRef   string // normalized: 9-digit wallet number, bank account number, or pickup location ID
	BankCode     string // bank rail only
	DisplayName  string // what the sender calls them, e.g. "Mom"
	ResolvedName string // the partner's name on record (or declared, for cash pickup)
	CreatedAt    time.Time
}

// Errors the server maps to gRPC codes.
var (
	ErrInvalid      = errors.New("invalid")
	ErrNameMismatch = errors.New("name_mismatch")
	ErrDuplicate    = errors.New("already saved")
	ErrNotFound     = errors.New("not found")
	ErrLimit        = errors.New("saved-recipient limit reached")
	// ErrLookupUnavailable: the partner could not be asked right now.
	ErrLookupUnavailable = errors.New("name lookup unavailable")
	// ErrNotAllowed: sanctions screening refused the recipient. The sender
	// is not told why (that would be tipping off).
	ErrNotAllowed = errors.New("recipient_not_allowed")
	// ErrScreeningUnavailable: sanctions screening could not run, so the
	// recipient was not saved.
	ErrScreeningUnavailable = errors.New("screening unavailable")
)

// ScreeningOutcome is compliance's verdict on a new recipient.
type ScreeningOutcome int

// Screening outcomes.
const (
	// ScreeningClear: no match; the recipient is saved.
	ScreeningClear ScreeningOutcome = iota
	// ScreeningReview: a possible match; the recipient is saved, and
	// compliance holds payouts to them until a person reviews the case.
	ScreeningReview
	// ScreeningHit: a sanctions match; the recipient is refused.
	ScreeningHit
)

// Screener asks compliance to screen a recipient's name against
// sanctions lists. It returns ErrScreeningUnavailable when compliance or
// the lists cannot be reached.
type Screener interface {
	ScreenBeneficiary(ctx context.Context, ownerUserID, recipientID, name string) (ScreeningOutcome, error)
}

// Store persists recipients. Implementations scope every call to userID.
type Store interface {
	Insert(ctx context.Context, r Recipient) error                                 // ErrDuplicate on an active duplicate
	List(ctx context.Context, userID string) ([]Recipient, error)                  // oldest first, active only
	Get(ctx context.Context, userID, id string) (Recipient, error)                 // ErrNotFound
	Rename(ctx context.Context, userID, id, displayName string) (Recipient, error) // ErrNotFound
	Remove(ctx context.Context, userID, id string) error                           // ErrNotFound
	CountActive(ctx context.Context, userID string) (int, error)
}

// NameChecker asks the payout partner who holds an account.
type NameChecker interface {
	// ResolveName returns found=false for an unknown account, and
	// ErrLookupUnavailable when the partner cannot be reached.
	ResolveName(ctx context.Context, rail Rail, accountRef, bankCode string) (name string, found bool, err error)
}

// Service is the recipients use cases.
type Service struct {
	Store Store
	Names NameChecker
	NewID func() string
	Now   func() time.Time
	// Screening screens each new recipient (compliance). Optional: nil
	// skips it, and compliance then screens the recipient on first payout.
	Screening Screener
}

// Account is the normalized, validated form of what the sender typed.
type Account struct {
	Rail       Rail
	AccountRef string
	BankCode   string
}

// NormalizeAccount validates an account for its rail and returns its
// canonical form, so "+251 911 22 33 44", "0911223344" and "911223344"
// are the same saved recipient.
func NormalizeAccount(rail Rail, ref, bankCode string) (Account, error) {
	ref = strings.TrimSpace(ref)
	switch rail {
	case RailTelebirr, RailMpesa, RailKacha, RailYaya, RailCBEBirr:
		n, err := normalizeEthiopianMobile(ref)
		if err != nil {
			return Account{}, err
		}
		// telebirr runs on Ethio telecom numbers (9…), M-Pesa on Safaricom (7…).
		if rail == RailTelebirr && n[0] != '9' {
			return Account{}, fmt.Errorf("%w: telebirr numbers start with 9", ErrInvalid)
		}
		if rail == RailMpesa && n[0] != '7' {
			return Account{}, fmt.Errorf("%w: M-Pesa numbers start with 7", ErrInvalid)
		}
		return Account{Rail: rail, AccountRef: n}, nil
	case RailBank:
		digits := stripSeparators(ref)
		if !allDigits(digits) || len(digits) < 8 || len(digits) > 16 {
			return Account{}, fmt.Errorf("%w: a bank account number is 8 to 16 digits", ErrInvalid)
		}
		code := strings.ToUpper(strings.TrimSpace(bankCode))
		if code == "" || len(code) > 11 || !alnum(code) {
			return Account{}, fmt.Errorf("%w: bank_code is required for bank accounts", ErrInvalid)
		}
		return Account{Rail: rail, AccountRef: digits, BankCode: code}, nil
	case RailCashPickup:
		if !CashPickupLocations[ref] {
			return Account{}, fmt.Errorf("%w: unknown cash pickup location", ErrInvalid)
		}
		return Account{Rail: rail, AccountRef: ref}, nil
	default:
		return Account{}, fmt.Errorf("%w: unknown rail %q", ErrInvalid, rail)
	}
}

// normalizeEthiopianMobile accepts +251 / 251 / 0 prefixes and returns
// the 9-digit subscriber number (starting 9 or 7).
func normalizeEthiopianMobile(ref string) (string, error) {
	d := stripSeparators(strings.TrimPrefix(ref, "+"))
	if !allDigits(d) {
		return "", fmt.Errorf("%w: a wallet number has digits only", ErrInvalid)
	}
	switch {
	case len(d) == 12 && strings.HasPrefix(d, "251"):
		d = d[3:]
	case len(d) == 10 && d[0] == '0':
		d = d[1:]
	}
	if len(d) != 9 || (d[0] != '9' && d[0] != '7') {
		return "", fmt.Errorf("%w: an Ethiopian mobile number has 9 digits after +251, starting with 9 or 7", ErrInvalid)
	}
	return d, nil
}

// CheckName returns the partner's name on record for an account.
func (s *Service) CheckName(ctx context.Context, rail Rail, ref, bankCode string) (name string, found bool, err error) {
	acct, err := NormalizeAccount(rail, ref, bankCode)
	if err != nil {
		return "", false, err
	}
	if !rail.HasAccountLookup() {
		return "", false, fmt.Errorf("%w: cash pickup has no account to check", ErrInvalid)
	}
	return s.Names.ResolveName(ctx, acct.Rail, acct.AccountRef, acct.BankCode)
}

// Add saves a recipient. For rails with an account, the name is checked
// again here rather than trusting the client: the sender must have
// confirmed exactly the name the partner has on record.
func (s *Service) Add(ctx context.Context, userID string, rail Rail, ref, bankCode, displayName, confirmedName string) (Recipient, error) {
	acct, err := NormalizeAccount(rail, ref, bankCode)
	if err != nil {
		return Recipient{}, err
	}
	display, err := cleanName(displayName, "display name", 40)
	if err != nil {
		return Recipient{}, err
	}
	confirmed, err := cleanName(confirmedName, "recipient name", 80)
	if err != nil {
		return Recipient{}, err
	}

	if rail.HasAccountLookup() {
		onRecord, found, err := s.Names.ResolveName(ctx, acct.Rail, acct.AccountRef, acct.BankCode)
		if err != nil {
			return Recipient{}, err
		}
		if !found || !sameName(onRecord, confirmed) {
			return Recipient{}, ErrNameMismatch
		}
		confirmed = onRecord // store the partner's spelling, not the client's
	}

	n, err := s.Store.CountActive(ctx, userID)
	if err != nil {
		return Recipient{}, err
	}
	if n >= MaxPerSender {
		return Recipient{}, ErrLimit
	}

	r := Recipient{
		ID: s.NewID(), UserID: userID, Rail: acct.Rail, AccountRef: acct.AccountRef, BankCode: acct.BankCode,
		DisplayName: display, ResolvedName: confirmed, CreatedAt: s.Now().UTC(),
	}
	if err := s.Store.Insert(ctx, r); err != nil {
		return Recipient{}, err
	}
	if err := s.screen(ctx, r); err != nil {
		return Recipient{}, err
	}
	return r, nil
}

// screen runs sanctions screening on a just-saved recipient. It runs
// after the insert so compliance only ever screens real recipients (a
// duplicate never reaches it). A hit, or screening that could not run,
// removes the recipient again: fail closed. A possible match keeps it;
// compliance holds payouts to it until the case is reviewed.
func (s *Service) screen(ctx context.Context, r Recipient) error {
	if s.Screening == nil {
		return nil
	}
	outcome, err := s.Screening.ScreenBeneficiary(ctx, r.UserID, r.ID, r.ResolvedName)
	if err == nil && outcome != ScreeningHit {
		return nil
	}
	if rmErr := s.Store.Remove(context.WithoutCancel(ctx), r.UserID, r.ID); rmErr != nil {
		return fmt.Errorf("recipients: undo unscreened recipient %s: %w", r.ID, rmErr)
	}
	if err != nil {
		return err
	}
	return ErrNotAllowed
}

// List returns the sender's saved recipients, oldest first.
func (s *Service) List(ctx context.Context, userID string) ([]Recipient, error) {
	return s.Store.List(ctx, userID)
}

// Get returns one of the sender's active recipients.
func (s *Service) Get(ctx context.Context, userID, id string) (Recipient, error) {
	return s.Store.Get(ctx, userID, id)
}

// Verify re-checks the partner's current account name against the immutable
// name the sender confirmed when saving the recipient. A changed or unknown
// account fails closed before any transfer workflow starts.
func (s *Service) Verify(ctx context.Context, userID, id string) (Recipient, error) {
	r, err := s.Store.Get(ctx, userID, id)
	if err != nil {
		return Recipient{}, err
	}
	if !r.Rail.HasAccountLookup() {
		return r, nil
	}
	onRecord, found, err := s.Names.ResolveName(ctx, r.Rail, r.AccountRef, r.BankCode)
	if err != nil {
		return Recipient{}, err
	}
	if !found || !sameName(onRecord, r.ResolvedName) {
		return Recipient{}, ErrNameMismatch
	}
	return r, nil
}

// Rename changes only what the sender calls a recipient.
func (s *Service) Rename(ctx context.Context, userID, id, displayName string) (Recipient, error) {
	display, err := cleanName(displayName, "display name", 40)
	if err != nil {
		return Recipient{}, err
	}
	return s.Store.Rename(ctx, userID, id, display)
}

// Remove deletes a saved recipient; transfer history is unaffected.
func (s *Service) Remove(ctx context.Context, userID, id string) error {
	return s.Store.Remove(ctx, userID, id)
}

// cleanName trims and collapses whitespace and rejects empty, overlong or
// control-character names (which would break receipts and partner files).
func cleanName(name, what string, maxRunes int) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" {
		return "", fmt.Errorf("%w: %s is required", ErrInvalid, what)
	}
	if utf8.RuneCountInString(name) > maxRunes {
		return "", fmt.Errorf("%w: %s is longer than %d characters", ErrInvalid, what, maxRunes)
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return "", fmt.Errorf("%w: %s has control characters", ErrInvalid, what)
		}
	}
	return name, nil
}

// sameName compares names ignoring case and spacing, since the sender
// confirms what they were shown, not a byte-exact string.
func sameName(a, b string) bool {
	norm := func(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }
	return norm(a) == norm(b)
}

func stripSeparators(s string) string {
	return strings.Map(func(r rune) rune {
		if r == ' ' || r == '-' || r == '.' || r == '(' || r == ')' {
			return -1
		}
		return r
	}, s)
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func alnum(s string) bool {
	for _, r := range s {
		if (r < '0' || r > '9') && (r < 'A' || r > 'Z') {
			return false
		}
	}
	return true
}
