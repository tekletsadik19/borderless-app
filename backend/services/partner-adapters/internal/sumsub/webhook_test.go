package sumsub

import (
	"errors"
	"testing"
	"time"
)

// Vectors computed independently with
//
//	printf '%s' '<body>' | openssl dgst -sha256 -hmac 'webhook-secret'
//	printf '%s' '<body>' | openssl dgst -sha512 -hmac 'webhook-secret'
const (
	vectorBody   = `{"applicantId":"5f1a","type":"applicantReviewed"}`
	vectorSHA256 = "6cdc454cbabd74ebbc86239fdd6a37000590b882aaf61a8e7096a8d55e44e058"
	vectorSHA512 = "6da0e084a9dd54a143443aa4a7e1cd7af504d6a0b588989cff26e288914511a05ca877dea04a24b62481fb38608a515b763075dd357a173c7ac0459992ab645e"
	vectorSHA1   = "24b6b95cbb538b6c7368e1effe575d660b3aa82a"
)

func TestVerifyDigest(t *testing.T) {
	secret := []byte("webhook-secret")
	tests := []struct {
		name, body, digest, alg string
		ok                      bool
	}{
		{"sha256", vectorBody, vectorSHA256, "HMAC_SHA256_HEX", true},
		{"sha256 is the default", vectorBody, vectorSHA256, "", true},
		{"upper-case hex", vectorBody, "6CDC454CBABD74EBBC86239FDD6A37000590B882AAF61A8E7096A8D55E44E058", "HMAC_SHA256_HEX", true},
		{"sha512", vectorBody, vectorSHA512, "HMAC_SHA512_HEX", true},
		{"sha1 is refused even when correct", vectorBody, vectorSHA1, "HMAC_SHA1_HEX", false},
		{"unknown algorithm", vectorBody, vectorSHA256, "MD5", false},
		{"algorithm mismatch", vectorBody, vectorSHA256, "HMAC_SHA512_HEX", false},
		{"tampered body", `{"applicantId":"5f1b","type":"applicantReviewed"}`, vectorSHA256, "HMAC_SHA256_HEX", false},
		{"missing digest", vectorBody, "", "HMAC_SHA256_HEX", false},
		{"not hex", vectorBody, "zz", "HMAC_SHA256_HEX", false},
		{"truncated digest", vectorBody, vectorSHA256[:32], "HMAC_SHA256_HEX", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := VerifyDigest(secret, []byte(tt.body), tt.digest, tt.alg)
			if tt.ok && err != nil {
				t.Fatalf("err = %v, want nil", err)
			}
			if !tt.ok && !errors.Is(err, ErrBadSignature) {
				t.Fatalf("err = %v, want ErrBadSignature", err)
			}
		})
	}
	if err := VerifyDigest(nil, []byte(vectorBody), vectorSHA256, ""); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("no secret: err = %v", err)
	}
}

func TestParseEvent(t *testing.T) {
	body := `{"applicantId":"5f1a","inspectionId":"i1","correlationId":"req-1","levelName":"basic-kyc-level",
		"externalUserId":"user-1","type":"applicantReviewed","sandboxMode":true,"reviewStatus":"completed",
		"createdAtMs":"2026-12-01 10:00:00.123","reviewResult":{"reviewAnswer":"GREEN"}}`
	ev, err := ParseEvent([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	want := Event{Type: "applicantReviewed", ApplicantID: "5f1a", ExternalUserID: "user-1", CorrelationID: "req-1", SandboxMode: true,
		CreatedAt: time.Date(2026, 12, 1, 10, 0, 0, 123_000_000, time.UTC)}
	if ev != want {
		t.Fatalf("event = %+v, want %+v", ev, want)
	}
	if !ev.Actionable() {
		t.Fatal("applicantReviewed should be actionable")
	}

	for _, bad := range []string{`not json`, `{"type":"applicantReviewed"}`, `{"applicantId":"x"}`} {
		if _, err := ParseEvent([]byte(bad)); err == nil {
			t.Errorf("ParseEvent(%s): want error", bad)
		}
	}

	ev, _ = ParseEvent([]byte(`{"applicantId":"x","type":"applicantCreated","createdAt":"garbage"}`))
	if ev.Actionable() || !ev.CreatedAt.IsZero() {
		t.Fatalf("applicantCreated: %+v", ev)
	}
}
