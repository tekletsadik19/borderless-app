package kyc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// identityField names the sealed field in piivault (the AAD binds the
// ciphertext to the user and this name).
const identityField = "kyc.identity"

// Sealer encrypts and decrypts one user's personal fields. piivault.Vault
// is the production implementation.
type Sealer interface {
	Seal(ctx context.Context, subjectID, field string, plaintext []byte) ([]byte, error)
	Open(ctx context.Context, subjectID, field string, sealed []byte) ([]byte, error)
}

// SealedIdentity is the stored form of a declared identity.
type SealedIdentity struct {
	SessionID string
	UserID    string
	Sealed    []byte
	CreatedAt time.Time
}

// PayerIdentity is what the Transfer of Funds Regulation needs about a
// sender: who they are, as declared and as verified by the KYC vendor.
type PayerIdentity struct {
	Name        string
	DateOfBirth string // YYYY-MM-DD
	CountryCode string // ISO 3166-1 alpha-2
	// Verified: the user's KYC state is VERIFIED, so the vendor has
	// confirmed these details against a document.
	Verified bool
}

// ErrIdentityUnavailable means the user's declared identity cannot be read
// (never recorded, or the user was erased).
var ErrIdentityUnavailable = errors.New("kyc: identity unavailable")

type sealedIdentity struct {
	FirstName   string `json:"first_name"`
	LastName    string `json:"last_name"`
	DateOfBirth string `json:"date_of_birth"`
	CountryCode string `json:"country_code"`
}

func (s *Service) saveIdentity(ctx context.Context, sessionID, userID string, d Details) error {
	if s.Sealer == nil {
		return nil
	}
	plain, err := json.Marshal(sealedIdentity{
		FirstName:   strings.TrimSpace(d.FirstName),
		LastName:    strings.TrimSpace(d.LastName),
		DateOfBirth: fmt.Sprintf("%04d-%02d-%02d", d.BirthYear, d.BirthMonth, d.BirthDay),
		CountryCode: strings.ToUpper(d.CountryCode),
	})
	if err != nil {
		return err
	}
	sealed, err := s.Sealer.Seal(ctx, userID, identityField, plain)
	if err != nil {
		return fmt.Errorf("kyc: seal identity: %w", err)
	}
	return s.Store.SaveIdentity(ctx, SealedIdentity{SessionID: sessionID, UserID: userID, Sealed: sealed})
}

// PayerIdentity returns the sender's identity for a transfer's travel
// information. ErrIdentityUnavailable when it was never recorded or the
// user was erased.
func (s *Service) PayerIdentity(ctx context.Context, userID string) (PayerIdentity, error) {
	if s.Sealer == nil {
		return PayerIdentity{}, ErrIdentityUnavailable
	}
	cur, err := s.current(ctx, userID)
	if err != nil {
		return PayerIdentity{}, err
	}
	stored, err := s.Store.FirstIdentity(ctx, userID)
	if errors.Is(err, ErrNotFound) {
		return PayerIdentity{}, ErrIdentityUnavailable
	}
	if err != nil {
		return PayerIdentity{}, err
	}
	plain, err := s.Sealer.Open(ctx, userID, identityField, stored.Sealed)
	if err != nil {
		// Erased or tampered: either way it cannot be used.
		return PayerIdentity{}, fmt.Errorf("%w: %v", ErrIdentityUnavailable, err)
	}
	var id sealedIdentity
	if err := json.Unmarshal(plain, &id); err != nil {
		return PayerIdentity{}, fmt.Errorf("%w: %v", ErrIdentityUnavailable, err)
	}
	return PayerIdentity{
		Name:        strings.TrimSpace(id.FirstName + " " + id.LastName),
		DateOfBirth: id.DateOfBirth,
		CountryCode: id.CountryCode,
		Verified:    cur.To == Verified,
	}, nil
}
