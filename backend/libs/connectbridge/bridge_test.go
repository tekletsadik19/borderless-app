package connectbridge_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	identityv1 "github.com/borderless/backend/gen/go/identity/v1"
	"github.com/borderless/backend/libs/connectbridge"
)

type fake struct {
	identityv1.UnimplementedIdentityServiceServer
	sawAuth string
}

func (f *fake) RequestOtp(ctx context.Context, r *identityv1.RequestOtpRequest) (*identityv1.RequestOtpResponse, error) {
	md, _ := metadata.FromIncomingContext(ctx)
	if v := md.Get("authorization"); len(v) > 0 {
		f.sawAuth = v[0]
	}
	if r.GetIdentifier() == "limited" {
		return nil, status.Error(codes.ResourceExhausted, "slow down")
	}
	return &identityv1.RequestOtpResponse{OtpRequestId: "id-" + r.GetIdentifier(), ResendAfterSeconds: 60}, nil
}

func newServer(t *testing.T, f *fake) *httptest.Server {
	t.Helper()
	h := connectbridge.Handler(&identityv1.IdentityService_ServiceDesc, f, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv
}

// reply is a fully-read HTTP response, so no test has a body left to close.
type reply struct {
	StatusCode int
	Header     http.Header
	Body       []byte
}

func do(t *testing.T, method, url, ct string, body []byte, hdr map[string]string) reply {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, url, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if ct != "" {
		req.Header.Set("Content-Type", ct)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return reply{StatusCode: resp.StatusCode, Header: resp.Header, Body: raw}
}

func post(t *testing.T, url, ct string, body []byte, hdr map[string]string) reply {
	t.Helper()
	return do(t, http.MethodPost, url, ct, body, hdr)
}

const otpPath = "/borderless.identity.v1.IdentityService/RequestOtp"

func TestUnaryRoundTripCarriesHeadersAsMetadata(t *testing.T) {
	f := &fake{}
	srv := newServer(t, f)
	body, _ := proto.Marshal(&identityv1.RequestOtpRequest{Identifier: "a"})
	resp := post(t, srv.URL+otpPath, "application/proto", body, map[string]string{"Authorization": "Bearer xyz"})
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "application/proto" {
		t.Fatalf("status %d ct %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	var out identityv1.RequestOtpResponse
	if err := proto.Unmarshal(resp.Body, &out); err != nil || out.GetOtpRequestId() != "id-a" || out.GetResendAfterSeconds() != 60 {
		t.Fatalf("bad response %v %v", &out, err)
	}
	if f.sawAuth != "Bearer xyz" {
		t.Fatalf("authorization not forwarded: %q", f.sawAuth)
	}
}

func TestGRPCErrorsBecomeConnectErrors(t *testing.T) {
	srv := newServer(t, &fake{})
	body, _ := proto.Marshal(&identityv1.RequestOtpRequest{Identifier: "limited"})
	resp := post(t, srv.URL+otpPath, "application/proto", body, nil)
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("status %d", resp.StatusCode)
	}
	var e struct{ Code, Message string }
	if err := json.Unmarshal(resp.Body, &e); err != nil || e.Code != "resource_exhausted" || e.Message != "slow down" {
		t.Fatalf("bad error body %+v %v", e, err)
	}
}

func TestRefusesWhatItDoesNotSupport(t *testing.T) {
	srv := newServer(t, &fake{})
	cases := []struct {
		name   string
		path   string
		ct     string
		hdr    map[string]string
		body   []byte
		status int
	}{
		{"unknown method", "/borderless.identity.v1.IdentityService/Nope", "application/proto", nil, nil, 404},
		{"json content type", otpPath, "application/json", nil, []byte("{}"), 400},
		{"compressed", otpPath, "application/proto", map[string]string{"Content-Encoding": "gzip"}, nil, 404},
		{"garbage body", otpPath, "application/proto", nil, []byte{0xff, 0xff, 0xff}, 400},
		{"oversized body", otpPath, "application/proto", nil, make([]byte, (1<<20)+1), 400},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if resp := post(t, srv.URL+c.path, c.ct, c.body, c.hdr); resp.StatusCode != c.status {
				t.Fatalf("got %d want %d", resp.StatusCode, c.status)
			}
		})
	}
	resp := do(t, http.MethodGet, srv.URL+otpPath, "", nil, nil)
	if resp.StatusCode != 404 || resp.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("GET: %d %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
}

func TestMaxBodyBytesRaisesTheLimit(t *testing.T) {
	h := connectbridge.Handler(&identityv1.IdentityService_ServiceDesc, &fake{}, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), connectbridge.MaxBodyBytes(4<<20))
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	// A 2 MiB identifier: over the default limit, within the raised one.
	body, _ := proto.Marshal(&identityv1.RequestOtpRequest{Identifier: string(bytes.Repeat([]byte("a"), 2<<20))})
	if resp := post(t, srv.URL+otpPath, "application/proto", body, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("2 MiB request: status %d", resp.StatusCode)
	}
	if resp := post(t, srv.URL+otpPath, "application/proto", make([]byte, (4<<20)+1), nil); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("over the raised limit: status %d", resp.StatusCode)
	}
}
