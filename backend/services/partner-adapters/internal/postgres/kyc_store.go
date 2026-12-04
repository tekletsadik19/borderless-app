package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/libs/adapters"
)

// KycApplicant is partner-adapters' record of a vendor applicant.
type KycApplicant struct {
	ApplicantID string
	PartnerID   string
	UserID      string
	Simulated   bool
	CreatedAt   time.Time
}

// WebhookReceipt records one processed vendor webhook.
type WebhookReceipt struct {
	EventKey     string
	PartnerID    string
	ApplicantID  string
	EventType    string
	ReviewStatus string
}

// KycStore persists KYC vendor records (see migration 0002). Every table
// is append-only.
type KycStore struct {
	pool *pgxpool.Pool
}

// NewKycStore returns a KycStore backed by the given pool.
func NewKycStore(pool *pgxpool.Pool) *KycStore {
	return &KycStore{pool: pool}
}

const applicantColumns = `applicant_id, partner_id, user_id, simulated, created_at`

func scanApplicant(row pgx.Row) (KycApplicant, error) {
	var a KycApplicant
	err := row.Scan(&a.ApplicantID, &a.PartnerID, &a.UserID, &a.Simulated, &a.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return KycApplicant{}, ErrNotFound
	}
	if err != nil {
		return KycApplicant{}, fmt.Errorf("postgres: scan kyc applicant: %w", err)
	}
	return a, nil
}

// InsertApplicant records a vendor applicant. If the user already has one
// with this vendor, that one is returned instead (the first writer wins).
func (s *KycStore) InsertApplicant(ctx context.Context, a KycApplicant) (KycApplicant, error) {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO kyc_applicants (applicant_id, partner_id, user_id, simulated)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT DO NOTHING
	`, a.ApplicantID, a.PartnerID, a.UserID, a.Simulated)
	if err != nil {
		return KycApplicant{}, fmt.Errorf("postgres: insert kyc applicant: %w", err)
	}
	return s.ApplicantForUser(ctx, a.PartnerID, a.UserID)
}

// ApplicantForUser returns the user's applicant with a vendor, or
// ErrNotFound.
func (s *KycStore) ApplicantForUser(ctx context.Context, partnerID, userID string) (KycApplicant, error) {
	return scanApplicant(s.pool.QueryRow(ctx,
		`SELECT `+applicantColumns+` FROM kyc_applicants WHERE partner_id = $1 AND user_id = $2`, partnerID, userID))
}

// Applicant returns an applicant by its vendor ID, or ErrNotFound.
func (s *KycStore) Applicant(ctx context.Context, applicantID string) (KycApplicant, error) {
	return scanApplicant(s.pool.QueryRow(ctx,
		`SELECT `+applicantColumns+` FROM kyc_applicants WHERE applicant_id = $1`, applicantID))
}

// RecordDocument notes that an image was sent to the vendor: its type,
// digest and size, never its content.
func (s *KycStore) RecordDocument(ctx context.Context, applicantID string, docType adapters.DocumentType, content []byte) error {
	sum := sha256.Sum256(content)
	_, err := s.pool.Exec(ctx, `
		INSERT INTO kyc_documents (id, applicant_id, document_type, content_sha256, size_bytes)
		VALUES ($1, $2, $3, $4, $5)
	`, uuid.NewString(), applicantID, string(docType), hex.EncodeToString(sum[:]), len(content))
	if err != nil {
		return fmt.Errorf("postgres: record kyc document: %w", err)
	}
	return nil
}

// UploadedDocumentTypes lists the types of image sent for an applicant.
func (s *KycStore) UploadedDocumentTypes(ctx context.Context, applicantID string) ([]adapters.DocumentType, error) {
	rows, err := s.pool.Query(ctx, `SELECT DISTINCT document_type FROM kyc_documents WHERE applicant_id = $1 ORDER BY 1`, applicantID)
	if err != nil {
		return nil, fmt.Errorf("postgres: list kyc documents: %w", err)
	}
	types, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (adapters.DocumentType, error) {
		var t string
		err := row.Scan(&t)
		return adapters.DocumentType(t), err
	})
	if err != nil {
		return nil, fmt.Errorf("postgres: list kyc documents: %w", err)
	}
	return types, nil
}

// RecordSubmission notes that an applicant was submitted for review.
func (s *KycStore) RecordSubmission(ctx context.Context, applicantID string) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO kyc_submissions (id, applicant_id) VALUES ($1, $2)`, uuid.NewString(), applicantID)
	if err != nil {
		return fmt.Errorf("postgres: record kyc submission: %w", err)
	}
	return nil
}

// Submitted reports whether an applicant was ever submitted for review.
func (s *KycStore) Submitted(ctx context.Context, applicantID string) (bool, error) {
	var ok bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM kyc_submissions WHERE applicant_id = $1)`, applicantID).Scan(&ok)
	if err != nil {
		return false, fmt.Errorf("postgres: kyc submitted: %w", err)
	}
	return ok, nil
}

// WebhookProcessed reports whether a webhook with this key was already
// processed.
func (s *KycStore) WebhookProcessed(ctx context.Context, eventKey string) (bool, error) {
	var ok bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM kyc_webhook_receipts WHERE event_key = $1)`, eventKey).Scan(&ok)
	if err != nil {
		return false, fmt.Errorf("postgres: webhook receipt: %w", err)
	}
	return ok, nil
}

// RecordWebhook records a processed webhook. Recording the same key twice
// (two deliveries processed concurrently) is not an error.
func (s *KycStore) RecordWebhook(ctx context.Context, r WebhookReceipt) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO kyc_webhook_receipts (event_key, partner_id, applicant_id, event_type, review_status)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (event_key) DO NOTHING
	`, r.EventKey, r.PartnerID, r.ApplicantID, r.EventType, r.ReviewStatus)
	if err != nil {
		return fmt.Errorf("postgres: record webhook: %w", err)
	}
	return nil
}
