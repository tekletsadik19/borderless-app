// Package webhook receives the KYC vendor's (Sumsub's) webhooks: the REST
// escape hatch for partners, translated into an internal call at the
// partner-adapters boundary (see ARCHITECTURE.md "API contracts").
//
// A webhook is trusted only after its X-Payload-Digest checks out, and
// then only as a hint: it carries IDs, so the review itself is fetched
// from the vendor's API and handed to the compliance service, which owns
// the user's verification state. Redelivered webhooks (Sumsub may send
// the final one more than once) are acknowledged without being processed
// again, and processing them again would be harmless anyway: compliance
// records each event once and ignores reviews that change nothing.
package webhook

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	compliancev1 "github.com/borderless/backend/gen/go/compliance/v1"
	"github.com/borderless/backend/libs/adapters"
	"github.com/borderless/backend/services/partner-adapters/internal/postgres"
	"github.com/borderless/backend/services/partner-adapters/internal/sumsub"
)

// maxBody bounds a webhook body; Sumsub's are well under 16 KiB.
const maxBody = 256 << 10

// Default replay window: Sumsub retries a failed delivery for up to a few
// days, so anything older than a week, or from the future beyond clock
// skew, is refused.
const (
	DefaultMaxAge    = 7 * 24 * time.Hour
	DefaultMaxFuture = 5 * time.Minute
)

// ErrUnknownApplicant is returned by a ReviewSink that does not know the
// applicant (or knows it under another user).
var ErrUnknownApplicant = errors.New("webhook: unknown applicant")

// Records is the persistence the handler needs; postgres.KycStore
// implements it.
type Records interface {
	Applicant(ctx context.Context, applicantID string) (postgres.KycApplicant, error)
	WebhookProcessed(ctx context.Context, eventKey string) (bool, error)
	RecordWebhook(ctx context.Context, r postgres.WebhookReceipt) error
}

// ReviewFetcher fetches an applicant's current review from the vendor.
type ReviewFetcher func(ctx context.Context, a postgres.KycApplicant) (adapters.Review, error)

// ReviewSink receives a verified review: the compliance service.
type ReviewSink interface {
	RecordReview(ctx context.Context, a postgres.KycApplicant, review adapters.Review, eventKey string) error
}

// Handler serves POST requests carrying Sumsub webhooks.
type Handler struct {
	PartnerID string // the partner whose applicants these are: "sumsub"
	Secret    []byte // the webhook secret configured in the Sumsub dashboard
	// Sandbox is true when the live credentials are Sumsub sandbox ones;
	// a webhook whose sandboxMode disagrees is refused.
	Sandbox   bool
	Records   Records
	Fetch     ReviewFetcher
	Sink      ReviewSink
	Now       func() time.Time
	MaxAge    time.Duration
	MaxFuture time.Duration
	Logger    *slog.Logger
}

type reply struct {
	Status string `json:"status"`
}

func write(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(reply{Status: msg})
}

func (h *Handler) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

// ServeHTTP implements http.Handler.
//
// Responses: 200 processed, duplicate or ignored; 400 malformed, stale or
// for the wrong environment; 401 bad signature; 404 unknown applicant;
// 503 a dependency failed (Sumsub retries).
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		write(w, http.StatusMethodNotAllowed, "use POST")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		write(w, http.StatusBadRequest, "body too large or unreadable")
		return
	}
	if err := sumsub.VerifyDigest(h.Secret, body, r.Header.Get(sumsub.DigestHeader), r.Header.Get(sumsub.DigestAlgHeader)); err != nil {
		h.Logger.Warn("kyc webhook: signature rejected", "error", err)
		write(w, http.StatusUnauthorized, "invalid signature")
		return
	}
	ev, err := sumsub.ParseEvent(body)
	if err != nil {
		write(w, http.StatusBadRequest, "malformed event")
		return
	}
	ctx := r.Context()
	sum := sha256.Sum256(body)
	eventKey := hex.EncodeToString(sum[:])
	log := h.Logger.With("event_type", ev.Type, "applicant_id", ev.ApplicantID, "event_key", eventKey[:16])

	if done, err := h.Records.WebhookProcessed(ctx, eventKey); err != nil {
		log.Error("kyc webhook: receipt lookup failed", "error", err)
		write(w, http.StatusServiceUnavailable, "try again")
		return
	} else if done {
		write(w, http.StatusOK, "duplicate")
		return
	}

	if code, msg := h.checkFreshness(ev); code != 0 {
		log.Warn("kyc webhook: refused", "reason", msg)
		write(w, code, msg)
		return
	}

	a, err := h.Records.Applicant(ctx, ev.ApplicantID)
	switch {
	case errors.Is(err, postgres.ErrNotFound):
		log.Warn("kyc webhook: unknown applicant")
		write(w, http.StatusNotFound, "unknown applicant")
		return
	case err != nil:
		log.Error("kyc webhook: applicant lookup failed", "error", err)
		write(w, http.StatusServiceUnavailable, "try again")
		return
	case a.PartnerID != h.PartnerID || a.Simulated || (ev.ExternalUserID != "" && ev.ExternalUserID != a.UserID):
		log.Warn("kyc webhook: applicant does not match")
		write(w, http.StatusNotFound, "unknown applicant")
		return
	}

	receipt := postgres.WebhookReceipt{EventKey: eventKey, PartnerID: h.PartnerID, ApplicantID: a.ApplicantID, EventType: ev.Type}
	if ev.Actionable() {
		review, err := h.Fetch(ctx, a)
		if err != nil {
			log.Error("kyc webhook: fetching the review failed", "error", err)
			write(w, http.StatusServiceUnavailable, "try again")
			return
		}
		if err := h.Sink.RecordReview(ctx, a, review, eventKey); err != nil {
			if errors.Is(err, ErrUnknownApplicant) {
				log.Warn("kyc webhook: compliance does not know the applicant")
				write(w, http.StatusNotFound, "unknown applicant")
				return
			}
			log.Error("kyc webhook: recording the review failed", "error", err)
			write(w, http.StatusServiceUnavailable, "try again")
			return
		}
		receipt.ReviewStatus = string(review.Status)
	}
	if err := h.Records.RecordWebhook(ctx, receipt); err != nil {
		// The review is recorded; a redelivery would only repeat a no-op.
		log.Error("kyc webhook: recording the receipt failed", "error", err)
	}
	if !ev.Actionable() {
		write(w, http.StatusOK, "ignored")
		return
	}
	log.Info("kyc webhook: processed", "review_status", receipt.ReviewStatus)
	write(w, http.StatusOK, "processed")
}

// checkFreshness refuses replays of old webhooks and webhooks for the
// other environment. Returns 0 when the event may be processed.
func (h *Handler) checkFreshness(ev sumsub.Event) (int, string) {
	if ev.SandboxMode != h.Sandbox {
		return http.StatusBadRequest, "wrong environment"
	}
	if ev.CreatedAt.IsZero() {
		return http.StatusBadRequest, "missing timestamp"
	}
	maxAge, maxFuture := h.MaxAge, h.MaxFuture
	if maxAge <= 0 {
		maxAge = DefaultMaxAge
	}
	if maxFuture <= 0 {
		maxFuture = DefaultMaxFuture
	}
	now := h.now()
	if ev.CreatedAt.Before(now.Add(-maxAge)) || ev.CreatedAt.After(now.Add(maxFuture)) {
		return http.StatusBadRequest, "stale event"
	}
	return 0, ""
}

// ComplianceSink hands reviews to the compliance service.
type ComplianceSink struct {
	Client compliancev1.ComplianceServiceClient
}

var reviewToProto = map[adapters.ReviewStatus]compliancev1.KycReviewStatus{
	adapters.ReviewInit:     compliancev1.KycReviewStatus_KYC_REVIEW_STATUS_INIT,
	adapters.ReviewPending:  compliancev1.KycReviewStatus_KYC_REVIEW_STATUS_PENDING,
	adapters.ReviewApproved: compliancev1.KycReviewStatus_KYC_REVIEW_STATUS_APPROVED,
	adapters.ReviewRetry:    compliancev1.KycReviewStatus_KYC_REVIEW_STATUS_RETRY,
	adapters.ReviewRejected: compliancev1.KycReviewStatus_KYC_REVIEW_STATUS_REJECTED,
	adapters.ReviewOnHold:   compliancev1.KycReviewStatus_KYC_REVIEW_STATUS_ON_HOLD,
}

// RecordReview implements ReviewSink.
func (c ComplianceSink) RecordReview(ctx context.Context, a postgres.KycApplicant, review adapters.Review, eventKey string) error {
	_, err := c.Client.RecordKycReview(ctx, &compliancev1.RecordKycReviewRequest{
		UserId:       a.UserID,
		ApplicantId:  a.ApplicantID,
		ReviewStatus: reviewToProto[review.Status],
		RejectLabels: review.RejectLabels,
		EventKey:     eventKey,
		Simulated:    review.Simulated,
	})
	if status.Code(err) == codes.NotFound {
		return ErrUnknownApplicant
	}
	return err
}
