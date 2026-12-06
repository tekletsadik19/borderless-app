// Package travel records the payer and payee information that accompanies
// a transfer to a third country (EU Transfer of Funds Regulation
// 2023/1113) and hands it back to the payout step.
//
// The record is made once, when the transfer is checked, and never
// changes: the transfer is paid with what was recorded, whatever the
// sender or recipient later edit. The band, amount and IDs are stored in
// the clear; the personal data is sealed under the payer's key, so erasing
// the payer (crypto-shredding) leaves an auditable skeleton and nothing
// readable. The rules (threshold, required fields) are libs/tfr.
package travel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/borderless/backend/libs/tfr"
	"github.com/borderless/backend/services/compliance/internal/kyc"
)

// Errors.
var (
	// ErrNotFound: no record for the transfer.
	ErrNotFound = errors.New("travel: no record for this transfer")
	// ErrUnreadable: the record exists but its personal data cannot be
	// opened (the payer was erased).
	ErrUnreadable = errors.New("travel: personal data unavailable")
)

// Refusal codes. They are stable: the transfer saga and the apps branch
// on them.
const (
	CodePayerNotVerified = "TFR_PAYER_NOT_VERIFIED"
	CodePayerInfoMissing = "TFR_PAYER_INFO_MISSING"
	CodePayeeInfoMissing = "TFR_PAYEE_INFO_MISSING"
)

// Refusal is returned (as an error) when a transfer may not go ahead
// because the information its band needs is not there. It is a decision,
// not a failure: retrying does not change it.
type Refusal struct {
	Code string
	// Reason is plain language for the sender. It never contains personal
	// data.
	Reason string
}

func (r *Refusal) Error() string { return "travel: refused: " + r.Code }

// Payee is who the transfer pays: the name the payout partner has on
// record and the payout account, "<partner>:<account_ref>".
type Payee struct {
	Name    string
	Account string
}

// Row is a stored record.
type Row struct {
	TransferID      string
	UserID          string
	Band            tfr.Band
	AmountMinor     int64
	Currency        string
	PayerCustomerID string
	PayerAccount    string
	PayerVerified   bool
	Sealed          []byte
	CreatedAt       time.Time
}

// Store persists records. It is append-only.
type Store interface {
	// Put records the row unless the transfer already has one, and returns
	// the row that is stored (the existing one if there was one).
	Put(ctx context.Context, r Row) (Row, error)
	// Get returns a transfer's row, or ErrNotFound.
	Get(ctx context.Context, transferID string) (Row, error)
}

// Identities provides the sender's identity; kyc.Service implements it.
type Identities interface {
	PayerIdentity(ctx context.Context, userID string) (kyc.PayerIdentity, error)
}

// Record is a transfer's travel information.
type Record struct {
	TransferID  string
	Band        tfr.Band
	AmountMinor int64
	Currency    string
	Info        tfr.Info
	CreatedAt   time.Time
}

// Service makes and reads records.
type Service struct {
	Store      Store
	Identities Identities
	Sealer     kyc.Sealer
}

const sealedField = "tfr.party"

type party struct {
	PayerName    string `json:"payer_name"`
	PayerDOB     string `json:"payer_date_of_birth"`
	PayerCountry string `json:"payer_country"`
	PayeeName    string `json:"payee_name"`
	PayeeAccount string `json:"payee_account"`
}

// PayerAccountFor is the payer's payment account identifier: the wallet
// ID, until a bank issues an IBAN (Art. 4(3) allows an identifier when the
// transfer is not from a payment account).
func PayerAccountFor(userID string) string { return "wallet:" + userID }

// Make records the travel information of a transfer, or returns a
// *Refusal when the band's required information is not complete. It is
// idempotent: a transfer that has a record keeps it, unchanged.
func (s *Service) Make(ctx context.Context, transferID, userID string, amountMinor int64, currency string, payee Payee) (Record, error) {
	if existing, err := s.Store.Get(ctx, transferID); err == nil {
		return s.Open(ctx, existing)
	} else if !errors.Is(err, ErrNotFound) {
		return Record{}, err
	}

	band := tfr.BandOf(amountMinor, currency)
	if strings.TrimSpace(payee.Name) == "" || strings.TrimSpace(payee.Account) == "" {
		return Record{}, &Refusal{Code: CodePayeeInfoMissing, Reason: "We need the recipient's name and account details before we can send this. Please check the recipient and try again."}
	}

	payer, err := s.Identities.PayerIdentity(ctx, userID)
	switch {
	case errors.Is(err, kyc.ErrIdentityUnavailable):
		return Record{}, &Refusal{Code: CodePayerInfoMissing, Reason: "We need to finish verifying your identity before you can send money."}
	case err != nil:
		return Record{}, fmt.Errorf("travel: payer identity: %w", err)
	}

	info := tfr.Info{
		PayerName: payer.Name, PayerCustomerID: userID, PayerAccount: PayerAccountFor(userID),
		PayerDateOfBirth: payer.DateOfBirth, PayerCountry: payer.CountryCode, PayerIdentityVerified: payer.Verified,
		PayeeName: strings.TrimSpace(payee.Name), PayeeAccount: strings.TrimSpace(payee.Account),
	}
	switch err := tfr.Validate(band, info); {
	case errors.Is(err, tfr.ErrPayerNotVerified):
		return Record{}, &Refusal{Code: CodePayerNotVerified, Reason: "Please finish verifying your identity before you send money."}
	case err != nil:
		return Record{}, &Refusal{Code: CodePayerInfoMissing, Reason: "Some of the details we need about you are missing. Please check your identity details and try again."}
	}

	plain, err := json.Marshal(party{
		PayerName: info.PayerName, PayerDOB: info.PayerDateOfBirth, PayerCountry: info.PayerCountry,
		PayeeName: info.PayeeName, PayeeAccount: info.PayeeAccount,
	})
	if err != nil {
		return Record{}, err
	}
	sealed, err := s.Sealer.Seal(ctx, userID, sealedField, plain)
	if err != nil {
		return Record{}, fmt.Errorf("travel: seal: %w", err)
	}
	stored, err := s.Store.Put(ctx, Row{
		TransferID: transferID, UserID: userID, Band: band, AmountMinor: amountMinor, Currency: currency,
		PayerCustomerID: info.PayerCustomerID, PayerAccount: info.PayerAccount, PayerVerified: true, Sealed: sealed,
	})
	if err != nil {
		return Record{}, err
	}
	return s.Open(ctx, stored)
}

// Get returns a transfer's record, opening its personal data. ErrNotFound
// when none; ErrUnreadable when the payer was erased.
func (s *Service) Get(ctx context.Context, transferID string) (Record, error) {
	row, err := s.Store.Get(ctx, transferID)
	if err != nil {
		return Record{}, err
	}
	return s.Open(ctx, row)
}

// Open reads a stored row: the personal data is decrypted with the payer's
// key, so it fails with ErrUnreadable once the payer was erased.
func (s *Service) Open(ctx context.Context, r Row) (Record, error) {
	plain, err := s.Sealer.Open(ctx, r.UserID, sealedField, r.Sealed)
	if err != nil {
		return Record{}, fmt.Errorf("%w: %v", ErrUnreadable, err)
	}
	var p party
	if err := json.Unmarshal(plain, &p); err != nil {
		return Record{}, fmt.Errorf("%w: %v", ErrUnreadable, err)
	}
	return Record{
		TransferID: r.TransferID, Band: r.Band, AmountMinor: r.AmountMinor, Currency: r.Currency, CreatedAt: r.CreatedAt,
		Info: tfr.Info{
			PayerName: p.PayerName, PayerCustomerID: r.PayerCustomerID, PayerAccount: r.PayerAccount,
			PayerDateOfBirth: p.PayerDOB, PayerCountry: p.PayerCountry, PayerIdentityVerified: r.PayerVerified,
			PayeeName: p.PayeeName, PayeeAccount: p.PayeeAccount,
		},
	}, nil
}
