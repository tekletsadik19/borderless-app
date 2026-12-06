package sumsub

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/borderless/backend/libs/adapters"
)

// Vectors computed independently with
//
//	printf '%s' "<ts><METHOD><path><body>" | openssl dgst -sha256 -hmac '<secret>'
func TestSignature_KnownVectors(t *testing.T) {
	tests := []struct {
		name, secret, ts, method, path, body, want string
	}{
		{"post with body", "test-secret-key", "1700000000", "POST", "/resources/applicants?levelName=basic-kyc-level", `{"externalUserId":"user-1"}`,
			"45b5714798bf2525ae4b6ca23d9ed61a2fcb4f2b427763dd8810777eea93b316"},
		{"get without body", "test-secret-key", "1700000000", "GET", "/resources/applicants/5f1a/status", "",
			"bb72db840b9d3f6da14fb4121f487189a572e9977c75b27889dd77e32ed9998d"},
		{"method is upper-cased", "test-secret-key", "1700000000", "get", "/resources/applicants/5f1a/status", "",
			"bb72db840b9d3f6da14fb4121f487189a572e9977c75b27889dd77e32ed9998d"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Signature(tt.secret, tt.ts, tt.method, tt.path, []byte(tt.body)); got != tt.want {
				t.Fatalf("Signature = %s, want %s", got, tt.want)
			}
		})
	}
}

// fakeSumsub is a minimal Sumsub API that checks every request's signature.
type fakeSumsub struct {
	t      *testing.T
	secret string
	mu     sync.Mutex
	seen   []string // "METHOD path?query"
	reply  map[string]func(w http.ResponseWriter, _ *http.Request, body []byte)
}

func (f *fakeSumsub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	pathQuery := r.URL.RequestURI()
	ts := r.Header.Get("X-App-Access-Ts")
	if r.Header.Get("X-App-Token") != "sbx:app-token" || ts == "" ||
		r.Header.Get("X-App-Access-Sig") != Signature(f.secret, ts, r.Method, pathQuery, body) {
		f.t.Errorf("%s %s: bad signature headers", r.Method, pathQuery)
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	key := r.Method + " " + pathQuery
	f.mu.Lock()
	f.seen = append(f.seen, key)

	h := f.reply[key]
	f.mu.Unlock()
	if h == nil {
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"code":404,"description":"not found"}`)
		return
	}
	h(w, r, body)
}

func newTestClient(t *testing.T, replies map[string]func(http.ResponseWriter, *http.Request, []byte)) (*Client, *fakeSumsub) {
	t.Helper()
	fake := &fakeSumsub{t: t, secret: "secret", reply: replies}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	now := time.Unix(1_700_000_000, 0)
	c, err := New(Config{BaseURL: srv.URL, AppToken: "sbx:app-token", SecretKey: "secret", LevelName: "basic-kyc-level"}, srv.Client(), func() time.Time { return now }) // #nosec G101 -- test credentials
	if err != nil {
		t.Fatal(err)
	}
	return c, fake
}

func jsonReply(status int, v string) func(http.ResponseWriter, *http.Request, []byte) {
	return func(w http.ResponseWriter, _ *http.Request, _ []byte) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, v)
	}
}

func TestNew_RequiresCredentials(t *testing.T) {
	if _, err := New(Config{AppToken: "sbx:x", SecretKey: "y"}, nil, nil); err == nil {
		t.Fatal("New without a level name: want error")
	}
}

func TestMode_FromTokenPrefix(t *testing.T) {
	sbx, _ := New(Config{AppToken: "sbx:abc", SecretKey: "s", LevelName: "l"}, nil, nil)
	prd, _ := New(Config{AppToken: "prd:abc", SecretKey: "s", LevelName: "l"}, nil, nil)
	if sbx.Mode() != adapters.ModeLiveSandbox || prd.Mode() != adapters.ModeLiveProd {
		t.Fatalf("modes = %s, %s", sbx.Mode(), prd.Mode())
	}
}

func TestCreateApplicant(t *testing.T) {
	var sent map[string]any
	c, _ := newTestClient(t, map[string]func(http.ResponseWriter, *http.Request, []byte){
		"POST /resources/applicants?levelName=basic-kyc-level": func(w http.ResponseWriter, _ *http.Request, body []byte) {
			_ = json.Unmarshal(body, &sent)
			_, _ = io.WriteString(w, `{"id":"5f1a","externalUserId":"user-1"}`)
		},
	})
	app, err := c.CreateApplicant(context.Background(), adapters.ApplicantRequest{UserID: "user-1", FirstName: "Selam", LastName: "Tesfaye", DateOfBirth: "1990-04-02", CountryCode: "nl"})
	if err != nil || app.ApplicantID != "5f1a" || app.Simulated {
		t.Fatalf("CreateApplicant = %+v, %v", app, err)
	}
	info, _ := sent["fixedInfo"].(map[string]any)
	if sent["externalUserId"] != "user-1" || info["country"] != "NLD" || info["dob"] != "1990-04-02" || info["lastName"] != "Tesfaye" {
		t.Fatalf("sent %v", sent)
	}
}

func TestCreateApplicant_ConflictReturnsTheExistingApplicant(t *testing.T) {
	c, _ := newTestClient(t, map[string]func(http.ResponseWriter, *http.Request, []byte){
		"POST /resources/applicants?levelName=basic-kyc-level":  jsonReply(http.StatusConflict, `{"code":409,"description":"already exists"}`),
		"GET /resources/applicants/-;externalUserId=user-1/one": jsonReply(http.StatusOK, `{"id":"existing"}`),
	})
	app, err := c.CreateApplicant(context.Background(), adapters.ApplicantRequest{UserID: "user-1", CountryCode: "DE"})
	if err != nil || app.ApplicantID != "existing" {
		t.Fatalf("CreateApplicant = %+v, %v", app, err)
	}
}

func TestCreateApplicant_UnsupportedCountry(t *testing.T) {
	c, fake := newTestClient(t, nil)
	_, err := c.CreateApplicant(context.Background(), adapters.ApplicantRequest{UserID: "u", CountryCode: "XX"})
	var apiErr *APIError
	if !errors.As(err, &apiErr) || len(fake.seen) != 0 {
		t.Fatalf("err = %v, calls = %v", err, fake.seen)
	}
}

func TestIssueSDKToken(t *testing.T) {
	var sent map[string]any
	c, _ := newTestClient(t, map[string]func(http.ResponseWriter, *http.Request, []byte){
		"POST /resources/accessTokens/sdk": func(w http.ResponseWriter, _ *http.Request, body []byte) {
			_ = json.Unmarshal(body, &sent)
			_, _ = io.WriteString(w, `{"token":"_act-sbx-abc","userId":"user-1"}`)
		},
	})
	tok, err := c.IssueSDKToken(context.Background(), "user-1")
	if err != nil || tok.Token != "_act-sbx-abc" || !tok.ExpiresAt.Equal(time.Unix(1_700_000_000, 0).Add(10*time.Minute)) {
		t.Fatalf("token = %+v, %v", tok, err)
	}
	if sent["userId"] != "user-1" || sent["levelName"] != "basic-kyc-level" || sent["ttlInSecs"] != float64(600) {
		t.Fatalf("sent %v", sent)
	}
}

func TestAddDocument_SignedMultipart(t *testing.T) {
	var meta, content string
	c, _ := newTestClient(t, map[string]func(http.ResponseWriter, *http.Request, []byte){
		"POST /resources/applicants/5f1a/info/idDoc": func(w http.ResponseWriter, r *http.Request, body []byte) {
			_, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
			mr := multipart.NewReader(strings.NewReader(string(body)), params["boundary"])
			for {
				p, err := mr.NextPart()
				if err != nil {
					break
				}
				b, _ := io.ReadAll(p)
				switch p.FormName() {
				case "metadata":
					meta = string(b)
				case "content":
					content = string(b)
				}
			}
			_, _ = io.WriteString(w, `{"idDocType":"PASSPORT"}`)
		},
	})

	err := c.AddDocument(context.Background(), adapters.DocumentUpload{ApplicantID: "5f1a", Type: adapters.DocumentPassport, CountryCode: "NL", Content: []byte{0xff, 0xd8, 0xff, 1}})
	if err != nil {
		t.Fatal(err)
	}
	if meta != `{"idDocType":"PASSPORT","country":"NLD"}` || content != string([]byte{0xff, 0xd8, 0xff, 1}) {
		t.Fatalf("metadata %q, content %q", meta, content)
	}
}

func TestGetReview_MapsStatus(t *testing.T) {
	c, _ := newTestClient(t, map[string]func(http.ResponseWriter, *http.Request, []byte){
		"GET /resources/applicants/red/status": jsonReply(http.StatusOK,
			`{"reviewStatus":"completed","reviewResult":{"reviewAnswer":"RED","reviewRejectType":"RETRY","rejectLabels":["UNSATISFACTORY_PHOTOS"]}}`),
	})
	review, err := c.GetReview(context.Background(), "red")
	if err != nil || review.Status != adapters.ReviewRetry || len(review.RejectLabels) != 1 {
		t.Fatalf("review = %+v, %v", review, err)
	}
}

func TestErrors_ServerErrorsAreUnavailableClientErrorsAreAPIErrors(t *testing.T) {
	c, _ := newTestClient(t, map[string]func(http.ResponseWriter, *http.Request, []byte){
		"GET /resources/applicants/busy/status": jsonReply(http.StatusTooManyRequests, `{}`),
		"GET /resources/applicants/down/status": jsonReply(http.StatusBadGateway, `{}`),
		"GET /resources/applicants/bad/status":  jsonReply(http.StatusBadRequest, `{"code":400,"errorCode":1001,"description":"bad id"}`),
	})
	for _, id := range []string{"busy", "down"} {
		if _, err := c.GetReview(context.Background(), id); !errors.Is(err, ErrUnavailable) {
			t.Errorf("%s: err = %v, want ErrUnavailable", id, err)
		}
	}
	_, err := c.GetReview(context.Background(), "bad")
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != 400 || apiErr.Description != "bad id" {
		t.Fatalf("bad: err = %v", err)
	}
}

func TestSubmitAndSimulate(t *testing.T) {
	var simulated map[string]any
	c, fake := newTestClient(t, map[string]func(http.ResponseWriter, *http.Request, []byte){
		"POST /resources/applicants/5f1a/status/pending": jsonReply(http.StatusOK, `{"ok":1}`),
		"POST /resources/applicants/5f1a/status/testCompleted": func(w http.ResponseWriter, _ *http.Request, body []byte) {
			_ = json.Unmarshal(body, &simulated)
			_, _ = io.WriteString(w, `{"ok":1}`)
		},
	})
	if err := c.SubmitForReview(context.Background(), "5f1a"); err != nil {
		t.Fatal(err)
	}
	if err := c.SimulateReview(context.Background(), "5f1a", adapters.ReviewRejected, nil); err != nil {
		t.Fatal(err)
	}
	if simulated["reviewAnswer"] != "RED" || simulated["reviewRejectType"] != "FINAL" {
		t.Fatalf("simulated %v", simulated)
	}
	if len(fake.seen) != 2 {
		t.Fatalf("calls %v", fake.seen)
	}
	if err := c.SimulateReview(context.Background(), "5f1a", adapters.ReviewOnHold, nil); err == nil {
		t.Fatal("simulating ON_HOLD: want error")
	}
}

func TestSimulateReview_RefusedInProduction(t *testing.T) {
	c, _ := New(Config{AppToken: "prd:x", SecretKey: "s", LevelName: "l", BaseURL: "http://127.0.0.1:1"}, nil, nil)
	if err := c.SimulateReview(context.Background(), "a", adapters.ReviewApproved, nil); err == nil {
		t.Fatal("want error with production credentials")
	}
}

func TestMapReview(t *testing.T) {
	tests := []struct {
		status, answer, rejectType string
		want                       adapters.ReviewStatus
	}{
		{"completed", "GREEN", "", adapters.ReviewApproved},
		{"completed", "RED", "RETRY", adapters.ReviewRetry},
		{"completed", "RED", "FINAL", adapters.ReviewRejected},
		{"completed", "RED", "EXTERNAL", adapters.ReviewOnHold},
		{"onHold", "", "", adapters.ReviewOnHold},
		{"init", "", "", adapters.ReviewInit},
		{"pending", "", "", adapters.ReviewPending},
		{"queued", "", "", adapters.ReviewPending},
		{"prechecked", "", "", adapters.ReviewPending},
	}
	for _, tt := range tests {
		if got := MapReview(tt.status, tt.answer, tt.rejectType); got != tt.want {
			t.Errorf("MapReview(%s, %s, %s) = %s, want %s", tt.status, tt.answer, tt.rejectType, got, tt.want)
		}
	}
}

func TestAlpha3(t *testing.T) {
	for in, want := range map[string]string{"NL": "NLD", "de": "DEU", "gb": "GBR", "ET": "ETH", "CH": "CHE"} {
		if got, ok := Alpha3(in); !ok || got != want {
			t.Errorf("Alpha3(%q) = %q, %v", in, got, ok)
		}
	}
	if got, ok := Alpha3(" gb "); !ok || got != "GBR" {
		t.Errorf("surrounding whitespace is not ignored: %q, %v", got, ok)
	}
	if _, ok := Alpha3("XX"); ok {
		t.Error("Alpha3(XX) found")
	}
}
