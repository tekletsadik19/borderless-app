// Package sumsub is the Sumsub implementation of
// adapters.IdentityVerificationPort (LIVE_SANDBOX and LIVE_PROD), plus
// verification of Sumsub's webhooks.
//
// API reference: https://docs.sumsub.com/reference. Every request is
// signed: X-App-Token, X-App-Access-Ts (unix seconds) and X-App-Access-Sig,
// the hex HMAC-SHA256 of ts + METHOD + path-with-query + body under the
// app's secret key. Credentials come from the environment and are never
// logged.
package sumsub

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/borderless/backend/libs/adapters"
)

// DefaultBaseURL is Sumsub's API host, for sandbox and production alike:
// the app token decides which.
const DefaultBaseURL = "https://api.sumsub.com"

// ErrUnavailable is returned when Sumsub could not be reached or answered
// with a server error or rate limit: worth retrying later.
var ErrUnavailable = errors.New("sumsub: unavailable")

// APIError is a request Sumsub refused (4xx): retrying it unchanged will
// not help.
type APIError struct {
	Status      int
	Code        int    `json:"code"`
	ErrorCode   int    `json:"errorCode"`
	Description string `json:"description"`
}

func (e *APIError) Error() string {
	return fmt.Sprintf("sumsub: HTTP %d (code %d): %s", e.Status, e.ErrorCode, e.Description)
}

// Config holds a Sumsub app's credentials and settings.
type Config struct {
	BaseURL   string // default DefaultBaseURL
	AppToken  string // "sbx:…" for the sandbox, "prd:…" for production
	SecretKey string
	// LevelName is the verification level configured in the Sumsub
	// dashboard (which documents and checks apply).
	LevelName string
	// TokenTTL is how long an SDK access token lasts (default 10 minutes).
	TokenTTL time.Duration
}

// Client is the Sumsub adapter. Safe for concurrent use.
type Client struct {
	cfg  Config
	http *http.Client
	now  func() time.Time
}

var _ adapters.IdentityVerificationPort = (*Client)(nil)

// New returns a Client. httpClient may be nil (a 20-second timeout client
// is used); now may be nil (time.Now).
func New(cfg Config, httpClient *http.Client, now func() time.Time) (*Client, error) {
	if cfg.AppToken == "" || cfg.SecretKey == "" || cfg.LevelName == "" {
		return nil, errors.New("sumsub: app token, secret key and level name are required")
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = DefaultBaseURL
	}
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	if cfg.TokenTTL <= 0 {
		cfg.TokenTTL = 10 * time.Minute
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 20 * time.Second}
	}
	if now == nil {
		now = time.Now
	}
	return &Client{cfg: cfg, http: httpClient, now: now}, nil
}

// Mode is the adapter mode these credentials belong to: Sumsub sandbox
// app tokens start with "sbx:". Anything else is treated as production.
func (c *Client) Mode() adapters.Mode {
	if strings.HasPrefix(c.cfg.AppToken, "sbx:") {
		return adapters.ModeLiveSandbox
	}
	return adapters.ModeLiveProd
}

// Signature is X-App-Access-Sig: hex HMAC-SHA256 over
// ts + METHOD + pathWithQuery + body.
func Signature(secret, ts, method, pathWithQuery string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts))
	mac.Write([]byte(strings.ToUpper(method)))
	mac.Write([]byte(pathWithQuery))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

// do sends a signed request and decodes a JSON reply into out (if not nil).
func (c *Client) do(ctx context.Context, method, pathWithQuery, contentType string, body []byte, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, c.cfg.BaseURL+pathWithQuery, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("sumsub: build request: %w", err)
	}
	ts := strconv.FormatInt(c.now().Unix(), 10)
	req.Header.Set("Accept", "application/json")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("X-App-Token", c.cfg.AppToken)
	req.Header.Set("X-App-Access-Ts", ts)
	req.Header.Set("X-App-Access-Sig", Signature(c.cfg.SecretKey, ts, method, pathWithQuery, body))

	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("%w: read response: %v", ErrUnavailable, err)
	}
	switch {
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500:
		return fmt.Errorf("%w: HTTP %d", ErrUnavailable, resp.StatusCode)
	case resp.StatusCode >= 400:
		apiErr := &APIError{}
		_ = json.Unmarshal(raw, apiErr)
		apiErr.Status = resp.StatusCode
		return apiErr
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("sumsub: decode %s %s: %w", method, pathWithQuery, err)
	}
	return nil
}

func (c *Client) doJSON(ctx context.Context, method, pathWithQuery string, in, out any) error {
	var body []byte
	contentType := ""
	if in != nil {
		var err error
		if body, err = json.Marshal(in); err != nil {
			return fmt.Errorf("sumsub: encode request: %w", err)
		}
		contentType = "application/json"
	}
	return c.do(ctx, method, pathWithQuery, contentType, body, out)
}

type applicantJSON struct {
	ID string `json:"id"`
}

// CreateApplicant implements adapters.IdentityVerificationPort. If
// Sumsub already has an applicant for this user (a retry after a crash),
// that applicant is returned.
func (c *Client) CreateApplicant(ctx context.Context, req adapters.ApplicantRequest) (adapters.Applicant, error) {
	type fixedInfo struct {
		FirstName string `json:"firstName,omitempty"`
		LastName  string `json:"lastName,omitempty"`
		DOB       string `json:"dob,omitempty"`
		Country   string `json:"country,omitempty"`
	}
	country := ""
	if req.CountryCode != "" {
		var ok bool
		if country, ok = Alpha3(req.CountryCode); !ok {
			return adapters.Applicant{}, &APIError{Status: http.StatusBadRequest, Description: "unsupported country " + req.CountryCode}
		}
	}
	body := struct {
		ExternalUserID string    `json:"externalUserId"`
		FixedInfo      fixedInfo `json:"fixedInfo"`
	}{req.UserID, fixedInfo{req.FirstName, req.LastName, req.DateOfBirth, country}}

	var out applicantJSON
	err := c.doJSON(ctx, http.MethodPost, "/resources/applicants?levelName="+url.QueryEscape(c.cfg.LevelName), body, &out)
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.Status == http.StatusConflict {
		err = c.doJSON(ctx, http.MethodGet, "/resources/applicants/-;externalUserId="+url.PathEscape(req.UserID)+"/one", nil, &out)
	}
	if err != nil {
		return adapters.Applicant{}, err
	}
	if out.ID == "" {
		return adapters.Applicant{}, errors.New("sumsub: applicant response without an id")
	}
	return adapters.Applicant{ApplicantID: out.ID}, nil
}

// IssueSDKToken implements adapters.IdentityVerificationPort.
func (c *Client) IssueSDKToken(ctx context.Context, userID string) (adapters.SDKToken, error) {
	body := struct {
		UserID    string `json:"userId"`
		LevelName string `json:"levelName"`
		TTLInSecs int64  `json:"ttlInSecs"`
	}{userID, c.cfg.LevelName, int64(c.cfg.TokenTTL / time.Second)}
	issuedAt := c.now()
	var out struct {
		Token string `json:"token"`
	}
	if err := c.doJSON(ctx, http.MethodPost, "/resources/accessTokens/sdk", body, &out); err != nil {
		return adapters.SDKToken{}, err
	}
	if out.Token == "" {
		return adapters.SDKToken{}, errors.New("sumsub: access token response without a token")
	}
	return adapters.SDKToken{Token: out.Token, ExpiresAt: issuedAt.Add(c.cfg.TokenTTL)}, nil
}

// AddDocument implements adapters.IdentityVerificationPort: a
// multipart upload of the image plus its metadata.
func (c *Client) AddDocument(ctx context.Context, doc adapters.DocumentUpload) error {
	country, ok := Alpha3(doc.CountryCode)
	if !ok {
		return &APIError{Status: http.StatusBadRequest, Description: "unsupported country " + doc.CountryCode}
	}
	meta, err := json.Marshal(struct {
		IDDocType string `json:"idDocType"`
		Country   string `json:"country"`
	}{string(doc.Type), country})
	if err != nil {
		return fmt.Errorf("sumsub: encode metadata: %w", err)
	}

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if err := mw.WriteField("metadata", string(meta)); err != nil {
		return fmt.Errorf("sumsub: multipart: %w", err)
	}
	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", `form-data; name="content"; filename="`+strings.ToLower(string(doc.Type))+`.jpg"`)
	h.Set("Content-Type", "image/jpeg")
	part, err := mw.CreatePart(h)
	if err != nil {
		return fmt.Errorf("sumsub: multipart: %w", err)
	}
	if _, err := part.Write(doc.Content); err != nil {
		return fmt.Errorf("sumsub: multipart: %w", err)
	}
	if err := mw.Close(); err != nil {
		return fmt.Errorf("sumsub: multipart: %w", err)
	}
	return c.do(ctx, http.MethodPost, "/resources/applicants/"+url.PathEscape(doc.ApplicantID)+"/info/idDoc", mw.FormDataContentType(), buf.Bytes(), nil)
}

// SubmitForReview implements adapters.IdentityVerificationPort.
func (c *Client) SubmitForReview(ctx context.Context, applicantID string) error {
	return c.doJSON(ctx, http.MethodPost, "/resources/applicants/"+url.PathEscape(applicantID)+"/status/pending", nil, nil)
}

type reviewResultJSON struct {
	ReviewAnswer     string   `json:"reviewAnswer"`
	ReviewRejectType string   `json:"reviewRejectType"`
	RejectLabels     []string `json:"rejectLabels"`
}

type statusJSON struct {
	ReviewStatus string           `json:"reviewStatus"`
	ReviewResult reviewResultJSON `json:"reviewResult"`
}

// GetReview implements adapters.IdentityVerificationPort.
func (c *Client) GetReview(ctx context.Context, applicantID string) (adapters.Review, error) {
	var out statusJSON
	if err := c.doJSON(ctx, http.MethodGet, "/resources/applicants/"+url.PathEscape(applicantID)+"/status", nil, &out); err != nil {
		return adapters.Review{}, err
	}
	return adapters.Review{Status: MapReview(out.ReviewStatus, out.ReviewResult.ReviewAnswer, out.ReviewResult.ReviewRejectType), RejectLabels: out.ReviewResult.RejectLabels}, nil
}

// SimulateReview forces a review result in the Sumsub sandbox
// ("testCompleted"). Refused for production credentials.
func (c *Client) SimulateReview(ctx context.Context, applicantID string, status adapters.ReviewStatus, rejectLabels []string) error {
	if c.Mode() != adapters.ModeLiveSandbox {
		return errors.New("sumsub: review simulation is sandbox-only")
	}
	body := reviewResultJSON{RejectLabels: rejectLabels}
	switch status {
	case adapters.ReviewApproved:
		body.ReviewAnswer = "GREEN"
		body.RejectLabels = nil
	case adapters.ReviewRetry:
		body.ReviewAnswer, body.ReviewRejectType = "RED", "RETRY"
	case adapters.ReviewRejected:
		body.ReviewAnswer, body.ReviewRejectType = "RED", "FINAL"
	default:
		return fmt.Errorf("sumsub: cannot simulate a %s review", status)
	}
	if body.ReviewAnswer == "RED" && len(body.RejectLabels) == 0 {
		body.RejectLabels = []string{"UNSATISFACTORY_PHOTOS"}
	}
	return c.doJSON(ctx, http.MethodPost, "/resources/applicants/"+url.PathEscape(applicantID)+"/status/testCompleted", body, nil)
}

// MapReview turns Sumsub's reviewStatus / reviewAnswer / reviewRejectType
// into a normalized review status:
//
//	completed + GREEN          -> APPROVED
//	completed + RED + RETRY    -> RETRY (the user may resubmit)
//	completed + RED + FINAL    -> REJECTED
//	completed + RED + other    -> ON_HOLD (a person decides)
//	onHold                     -> ON_HOLD
//	init                       -> INIT
//	pending, queued, … (other) -> PENDING
func MapReview(reviewStatus, answer, rejectType string) adapters.ReviewStatus {
	switch reviewStatus {
	case "init":
		return adapters.ReviewInit
	case "onHold":
		return adapters.ReviewOnHold
	case "completed":
		switch {
		case answer == "GREEN":
			return adapters.ReviewApproved
		case answer == "RED" && rejectType == "RETRY":
			return adapters.ReviewRetry
		case answer == "RED" && rejectType == "FINAL":
			return adapters.ReviewRejected
		default:
			return adapters.ReviewOnHold
		}
	default:
		return adapters.ReviewPending
	}
}
