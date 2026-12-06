package webhook

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/borderless/backend/libs/adapters"
	"github.com/borderless/backend/services/partner-adapters/internal/postgres"
)

var secret = []byte("webhook-secret")

var now = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

type fakeRecords struct {
	applicants map[string]postgres.KycApplicant
	receipts   map[string]postgres.WebhookReceipt
	failLookup bool
}

func (f *fakeRecords) Applicant(_ context.Context, id string) (postgres.KycApplicant, error) {
	if f.failLookup {
		return postgres.KycApplicant{}, errors.New("db down")
	}
	a, ok := f.applicants[id]
	if !ok {
		return postgres.KycApplicant{}, postgres.ErrNotFound
	}
	return a, nil
}

func (f *fakeRecords) WebhookProcessed(_ context.Context, key string) (bool, error) {
	_, ok := f.receipts[key]
	return ok, nil
}

func (f *fakeRecords) RecordWebhook(_ context.Context, r postgres.WebhookReceipt) error {
	f.receipts[r.EventKey] = r
	return nil
}

type sinkCall struct {
	userID, applicantID string
	status              adapters.ReviewStatus
	eventKey            string
}

type fakeSink struct {
	calls []sinkCall
	err   error
}

func (f *fakeSink) RecordReview(_ context.Context, a postgres.KycApplicant, r adapters.Review, key string) error {
	if f.err != nil {
		return f.err
	}
	f.calls = append(f.calls, sinkCall{a.UserID, a.ApplicantID, r.Status, key})
	return nil
}

type harness struct {
	h       *Handler
	records *fakeRecords
	sink    *fakeSink
	review  adapters.Review
	fetches int
	fetchFn func() error
}

func newHarness() *harness {
	hs := &harness{
		records: &fakeRecords{
			applicants: map[string]postgres.KycApplicant{
				"app-1":   {ApplicantID: "app-1", PartnerID: "sumsub", UserID: "user-1"},
				"sim-app": {ApplicantID: "sim-app", PartnerID: "sumsub", UserID: "user-2", Simulated: true},
				"other":   {ApplicantID: "other", PartnerID: "onfido", UserID: "user-3"},
			},
			receipts: map[string]postgres.WebhookReceipt{},
		},
		sink:   &fakeSink{},
		review: adapters.Review{Status: adapters.ReviewApproved},
	}
	hs.h = &Handler{
		PartnerID: "sumsub", Secret: secret, Sandbox: true, Records: hs.records, Sink: hs.sink,
		Now: func() time.Time { return now }, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Fetch: func(context.Context, postgres.KycApplicant) (adapters.Review, error) {
			hs.fetches++
			if hs.fetchFn != nil {
				if err := hs.fetchFn(); err != nil {
					return adapters.Review{}, err
				}
			}
			return hs.review, nil
		},
	}
	return hs
}

func event(typ, applicantID, externalUserID string, created time.Time, sandbox bool) string {
	return fmt.Sprintf(`{"applicantId":%q,"externalUserId":%q,"type":%q,"sandboxMode":%t,"reviewStatus":"completed","createdAtMs":%q}`,
		applicantID, externalUserID, typ, sandbox, created.UTC().Format("2006-01-02 15:04:05.000"))
}

func sign(body string, newHash func() hash.Hash) string {
	mac := hmac.New(newHash, secret)
	mac.Write([]byte(body))
	return hex.EncodeToString(mac.Sum(nil))
}

func (hs *harness) post(body, digest, alg string) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/webhooks/sumsub", strings.NewReader(body))
	if digest != "" {
		req.Header.Set("X-Payload-Digest", digest)
	}
	if alg != "" {
		req.Header.Set("X-Payload-Digest-Alg", alg)
	}
	rec := httptest.NewRecorder()
	hs.h.ServeHTTP(rec, req)
	return rec
}

func TestReviewedWebhook_FetchesTheReviewAndRecordsItOnce(t *testing.T) {
	hs := newHarness()
	body := event("applicantReviewed", "app-1", "user-1", now.Add(-time.Minute), true)

	rec := hs.post(body, sign(body, sha256.New), "HMAC_SHA256_HEX")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "processed") {
		t.Fatalf("first delivery: %d %s", rec.Code, rec.Body)
	}
	if len(hs.sink.calls) != 1 || hs.sink.calls[0] != (sinkCall{"user-1", "app-1", adapters.ReviewApproved, hs.sink.calls[0].eventKey}) || len(hs.sink.calls[0].eventKey) != 64 {
		t.Fatalf("sink calls = %+v", hs.sink.calls)
	}

	// Sumsub delivers the final webhook again: acknowledged, not reprocessed.
	rec = hs.post(body, sign(body, sha256.New), "HMAC_SHA256_HEX")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "duplicate") {
		t.Fatalf("redelivery: %d %s", rec.Code, rec.Body)
	}
	if len(hs.sink.calls) != 1 || hs.fetches != 1 {
		t.Fatalf("redelivery was processed again: %d sink calls, %d fetches", len(hs.sink.calls), hs.fetches)
	}
}

func TestWebhook_SHA512Accepted(t *testing.T) {
	hs := newHarness()
	body := event("applicantOnHold", "app-1", "user-1", now, true)
	hs.review = adapters.Review{Status: adapters.ReviewOnHold}
	if rec := hs.post(body, sign(body, sha512.New), "HMAC_SHA512_HEX"); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if len(hs.sink.calls) != 1 || hs.sink.calls[0].status != adapters.ReviewOnHold {
		t.Fatalf("sink calls = %+v", hs.sink.calls)
	}
}

func TestWebhook_Refusals(t *testing.T) {
	fresh := now.Add(-time.Minute)
	good := event("applicantReviewed", "app-1", "user-1", fresh, true)
	tests := []struct {
		name   string
		body   string
		digest string
		alg    string
		want   int
	}{
		{"no signature", good, "", "", http.StatusUnauthorized},
		{"wrong secret", good, hex.EncodeToString(hmac.New(sha256.New, []byte("other")).Sum(nil)), "", http.StatusUnauthorized},
		{"sha1", good, "00", "HMAC_SHA1_HEX", http.StatusUnauthorized},
		{"malformed", `{"nope":true}`, "", "", http.StatusBadRequest},
		{"replayed: older than a week", event("applicantReviewed", "app-1", "user-1", now.Add(-8*24*time.Hour), true), "", "", http.StatusBadRequest},
		{"from the future", event("applicantReviewed", "app-1", "user-1", now.Add(time.Hour), true), "", "", http.StatusBadRequest},
		{"production event at a sandbox endpoint", event("applicantReviewed", "app-1", "user-1", fresh, false), "", "", http.StatusBadRequest},
		{"no timestamp", `{"applicantId":"app-1","type":"applicantReviewed","sandboxMode":true}`, "", "", http.StatusBadRequest},
		{"unknown applicant", event("applicantReviewed", "nobody", "user-1", fresh, true), "", "", http.StatusNotFound},
		{"applicant of another user", event("applicantReviewed", "app-1", "user-9", fresh, true), "", "", http.StatusNotFound},
		{"simulated applicant", event("applicantReviewed", "sim-app", "user-2", fresh, true), "", "", http.StatusNotFound},
		{"another partner's applicant", event("applicantReviewed", "other", "user-3", fresh, true), "", "", http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hs := newHarness()
			digest := tt.digest
			if digest == "" && tt.name != "no signature" {
				digest = sign(tt.body, sha256.New)
			}
			rec := hs.post(tt.body, digest, tt.alg)
			if rec.Code != tt.want {
				t.Fatalf("status = %d (%s), want %d", rec.Code, rec.Body, tt.want)
			}
			if len(hs.sink.calls) != 0 || hs.fetches != 0 {
				t.Fatalf("refused webhook reached the vendor or compliance")
			}
		})
	}
}

func TestWebhook_IgnoredTypesAreAcknowledged(t *testing.T) {
	hs := newHarness()
	body := event("applicantCreated", "app-1", "user-1", now, true)
	rec := hs.post(body, sign(body, sha256.New), "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "ignored") || hs.fetches != 0 || len(hs.sink.calls) != 0 {
		t.Fatalf("%d %s, fetches %d", rec.Code, rec.Body, hs.fetches)
	}
	if len(hs.records.receipts) != 1 {
		t.Fatalf("receipts = %v", hs.records.receipts)
	}
}

func TestWebhook_FailuresAskForARetry(t *testing.T) {
	body := event("applicantReviewed", "app-1", "user-1", now, true)

	hs := newHarness()
	hs.fetchFn = func() error { return errors.New("sumsub down") }
	if rec := hs.post(body, sign(body, sha256.New), ""); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("vendor down: %d", rec.Code)
	}
	if len(hs.records.receipts) != 0 {
		t.Fatal("a failed webhook must not be marked processed")
	}

	hs = newHarness()
	hs.sink.err = errors.New("compliance down")
	if rec := hs.post(body, sign(body, sha256.New), ""); rec.Code != http.StatusServiceUnavailable || len(hs.records.receipts) != 0 {
		t.Fatalf("compliance down: %d", rec.Code)
	}

	hs = newHarness()
	hs.sink.err = ErrUnknownApplicant
	if rec := hs.post(body, sign(body, sha256.New), ""); rec.Code != http.StatusNotFound {
		t.Fatalf("compliance does not know the applicant: %d", rec.Code)
	}

	hs = newHarness()
	hs.records.failLookup = true
	if rec := hs.post(body, sign(body, sha256.New), ""); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("db down: %d", rec.Code)
	}
}

func TestWebhook_OnlyPOST(t *testing.T) {
	hs := newHarness()
	rec := httptest.NewRecorder()
	hs.h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/webhooks/sumsub", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET: %d", rec.Code)
	}
}
