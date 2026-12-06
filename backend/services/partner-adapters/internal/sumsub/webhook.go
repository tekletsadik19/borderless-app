package sumsub

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"strings"
	"time"
)

// Webhook header names. Sumsub signs the raw request body with the
// webhook secret and sends the hex digest in DigestHeader, naming the
// algorithm in DigestAlgHeader.
const (
	DigestHeader    = "X-Payload-Digest"
	DigestAlgHeader = "X-Payload-Digest-Alg"
)

// ErrBadSignature is returned when a webhook's digest is missing, malformed,
// uses an unsupported algorithm, or does not match the body.
var ErrBadSignature = errors.New("sumsub: webhook signature invalid")

// VerifyDigest checks a webhook's X-Payload-Digest over the raw body.
// Supported algorithms: HMAC_SHA256_HEX (also assumed when the algorithm
// header is absent) and HMAC_SHA512_HEX. HMAC_SHA1_HEX is refused:
// configure the webhook in the Sumsub dashboard with SHA-256 or SHA-512.
func VerifyDigest(secret, body []byte, digestHex, alg string) error {
	if len(secret) == 0 {
		return fmt.Errorf("%w: no webhook secret configured", ErrBadSignature)
	}
	var newHash func() hash.Hash
	switch strings.ToUpper(strings.TrimSpace(alg)) {
	case "", "HMAC_SHA256_HEX":
		newHash = sha256.New
	case "HMAC_SHA512_HEX":
		newHash = sha512.New
	default:
		return fmt.Errorf("%w: unsupported algorithm %q", ErrBadSignature, alg)
	}
	got, err := hex.DecodeString(strings.TrimSpace(digestHex))
	if err != nil || len(got) == 0 {
		return fmt.Errorf("%w: digest is not hex", ErrBadSignature)
	}
	mac := hmac.New(newHash, secret)
	mac.Write(body)
	if !hmac.Equal(got, mac.Sum(nil)) {
		return ErrBadSignature
	}
	return nil
}

// Event is the part of a Sumsub webhook we act on. Webhooks carry IDs
// only; the review itself is fetched from the API.
type Event struct {
	Type           string
	ApplicantID    string
	ExternalUserID string
	CorrelationID  string
	SandboxMode    bool
	CreatedAt      time.Time // zero when absent or unparseable
}

// Webhook event types that can change a user's verification state.
const (
	EventApplicantPending  = "applicantPending"
	EventApplicantReviewed = "applicantReviewed"
	EventApplicantOnHold   = "applicantOnHold"
	EventApplicantReset    = "applicantReset"
)

// Actionable reports whether this event type can change a user's
// verification state. Others (applicantCreated, personal-info changes, …)
// are acknowledged and ignored.
func (e Event) Actionable() bool {
	switch e.Type {
	case EventApplicantPending, EventApplicantReviewed, EventApplicantOnHold, EventApplicantReset:
		return true
	}
	return false
}

// ParseEvent decodes a webhook body.
func ParseEvent(body []byte) (Event, error) {
	var raw struct {
		Type           string `json:"type"`
		ApplicantID    string `json:"applicantId"`
		ExternalUserID string `json:"externalUserId"`
		CorrelationID  string `json:"correlationId"`
		SandboxMode    bool   `json:"sandboxMode"`
		CreatedAtMs    string `json:"createdAtMs"`
		CreatedAt      string `json:"createdAt"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return Event{}, fmt.Errorf("sumsub: webhook body: %w", err)
	}
	if raw.Type == "" || raw.ApplicantID == "" {
		return Event{}, errors.New("sumsub: webhook without type or applicantId")
	}
	ev := Event{Type: raw.Type, ApplicantID: raw.ApplicantID, ExternalUserID: raw.ExternalUserID, CorrelationID: raw.CorrelationID, SandboxMode: raw.SandboxMode}
	for _, v := range []string{raw.CreatedAtMs, raw.CreatedAt} {
		if t, ok := parseTime(v); ok {
			ev.CreatedAt = t
			break
		}
	}
	return ev, nil
}

// parseTime reads Sumsub's "2006-01-02 15:04:05.000" (UTC) timestamps, and
// RFC 3339 for good measure.
func parseTime(v string) (time.Time, bool) {
	for _, layout := range []string{"2006-01-02 15:04:05.000", "2006-01-02 15:04:05", time.RFC3339Nano} {
		if t, err := time.ParseInLocation(layout, v, time.UTC); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}
