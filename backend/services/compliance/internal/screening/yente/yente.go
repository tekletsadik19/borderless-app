// Package yente screens against a self-hosted OpenSanctions yente
// instance (https://www.opensanctions.org/docs/yente/): POST
// /match/{dataset} with FollowTheMoney Person queries, and GET /catalog
// for the version of the data the index holds.
//
// Every failure — transport, timeout, non-200, a malformed or missing
// response — is screening.ErrUnavailable. Nothing here ever turns an
// error into "no match".
package yente

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/borderless/backend/services/compliance/internal/screening"
)

// Client is a yente HTTP client. Zero values get sensible defaults.
type Client struct {
	// BaseURL of the yente API, e.g. http://yente:8000.
	BaseURL string
	// APIKey, if set, is sent as "Authorization: ApiKey <key>" (the
	// hosted OpenSanctions API; a self-hosted yente needs none).
	APIKey string
	// HTTP client; its Timeout bounds each call (default 10s).
	HTTP *http.Client
	// Algorithm is yente's scoring algorithm (default "logic-v2").
	Algorithm string
	// Limit is how many matches per query yente returns (default 5).
	Limit int
	// Cutoff drops results scoring below it (yente's "cutoff"); set it to
	// the review threshold so nothing reviewable is cut.
	Cutoff float64
	// CatalogTTL is how long a catalog answer is reused (default 5m).
	CatalogTTL time.Duration
	// Now is time.Now if nil.
	Now func() time.Time

	mu        sync.Mutex
	catalog   map[string]screening.ListVersion
	catalogAt time.Time
}

var _ screening.Screener = (*Client)(nil)

// Provider implements screening.Screener.
func (*Client) Provider() string { return "yente" }

func (c *Client) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 10 * time.Second}
}

func unavailable(format string, args ...any) error {
	return fmt.Errorf("%w: yente: %s", screening.ErrUnavailable, fmt.Sprintf(format, args...))
}

// matchRequest is yente's POST /match body.
type matchRequest struct {
	Queries map[string]entityQuery `json:"queries"`
}

type entityQuery struct {
	Schema     string              `json:"schema"`
	Properties map[string][]string `json:"properties"`
}

type matchResponse struct {
	Responses map[string]queryResponse `json:"responses"`
}

type queryResponse struct {
	Status  int           `json:"status"`
	Results []matchResult `json:"results"`
}

type matchResult struct {
	ID         string              `json:"id"`
	Caption    string              `json:"caption"`
	Schema     string              `json:"schema"`
	Score      float64             `json:"score"`
	Datasets   []string            `json:"datasets"`
	Properties map[string][]string `json:"properties"`
}

// Screen implements screening.Screener with one batched /match call.
func (c *Client) Screen(ctx context.Context, dataset string, queries []screening.Query) ([]screening.Result, error) {
	list, err := c.ListVersion(ctx, dataset)
	if err != nil {
		return nil, err
	}

	body := matchRequest{Queries: make(map[string]entityQuery, len(queries))}
	for i, q := range queries {
		if len(q.Names) == 0 {
			return nil, fmt.Errorf("%w: query %d has no name", screening.ErrInvalid, i)
		}
		props := map[string][]string{"name": q.Names}
		if q.BirthDate != "" {
			props["birthDate"] = []string{q.BirthDate}
		}
		if q.Nationality != "" {
			props["nationality"] = []string{q.Nationality}
		}
		body.Queries[key(i)] = entityQuery{Schema: "Person", Properties: props}
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}

	params := url.Values{}
	params.Set("algorithm", c.algorithm())
	params.Set("limit", strconv.Itoa(c.limit()))
	if c.Cutoff > 0 {
		params.Set("cutoff", strconv.FormatFloat(c.Cutoff, 'f', -1, 64))
	}
	var resp matchResponse
	if err := c.do(ctx, http.MethodPost, "/match/"+url.PathEscape(dataset)+"?"+params.Encode(), payload, &resp); err != nil {
		return nil, err
	}

	out := make([]screening.Result, len(queries))
	for i := range queries {
		qr, ok := resp.Responses[key(i)]
		if !ok {
			return nil, unavailable("no response for query %d", i)
		}
		if qr.Status != 0 && qr.Status != http.StatusOK {
			return nil, unavailable("query %d: status %d", i, qr.Status)
		}
		out[i].List = list
		for _, r := range qr.Results {
			if r.ID == "" {
				return nil, unavailable("query %d: result without an id", i)
			}
			out[i].Matches = append(out[i].Matches, screening.Match{
				EntityID: r.ID, Caption: r.Caption, Score: r.Score, Datasets: r.Datasets, Topics: r.Properties["topics"],
			})
		}
	}
	return out, nil
}

func key(i int) string { return "q" + strconv.Itoa(i) }

func (c *Client) algorithm() string {
	if c.Algorithm != "" {
		return c.Algorithm
	}
	return "logic-v2"
}

func (c *Client) limit() int {
	if c.Limit > 0 {
		return c.Limit
	}
	return screening.MaxStoredMatches
}

// catalogResponse is the part of GET /catalog this client reads.
type catalogResponse struct {
	Datasets []catalogDataset `json:"datasets"`
}

type catalogDataset struct {
	Name         string `json:"name"`
	Version      string `json:"version"`
	UpdatedAt    string `json:"updated_at"`
	LastExport   string `json:"last_export"`
	IndexVersion string `json:"index_version"`
}

// ListVersion implements screening.Screener from yente's catalog: the
// version the index holds (index_version, else version), dated by the
// timestamp OpenSanctions versions start with (YYYYMMDDhhmmss), else
// last_export, else updated_at. A dataset with no datable version is
// unavailable: freshness that cannot be shown is not assumed.
func (c *Client) ListVersion(ctx context.Context, dataset string) (screening.ListVersion, error) {
	c.mu.Lock()
	ttl := c.CatalogTTL
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	if c.catalog != nil && c.now().Sub(c.catalogAt) < ttl {
		v, ok := c.catalog[dataset]
		c.mu.Unlock()
		if !ok {
			return screening.ListVersion{}, unavailable("dataset %q not in catalog", dataset)
		}
		return v, nil
	}
	c.mu.Unlock()

	var cat catalogResponse
	if err := c.do(ctx, http.MethodGet, "/catalog", nil, &cat); err != nil {
		return screening.ListVersion{}, err
	}
	versions := map[string]screening.ListVersion{}
	for _, d := range cat.Datasets {
		version := d.IndexVersion
		if version == "" {
			version = d.Version
		}
		t, ok := versionTime(version)
		if !ok {
			t, ok = parseTime(d.LastExport)
		}
		if !ok {
			t, ok = parseTime(d.UpdatedAt)
		}
		if !ok || d.Name == "" {
			continue
		}
		versions[d.Name] = screening.ListVersion{Dataset: d.Name, Version: version, UpdatedAt: t, Provider: "yente"}
	}
	c.mu.Lock()
	c.catalog, c.catalogAt = versions, c.now()
	c.mu.Unlock()

	v, ok := versions[dataset]
	if !ok {
		return screening.ListVersion{}, unavailable("dataset %q not in catalog or has no datable version", dataset)
	}
	return v, nil
}

// versionTime reads an OpenSanctions version such as
// "20261203120501-abc".
func versionTime(v string) (time.Time, bool) {
	if len(v) < 14 {
		return time.Time{}, false
	}
	t, err := time.Parse("20060102150405", v[:14])
	if err != nil {
		return time.Time{}, false
	}
	return t.UTC(), true
}

func parseTime(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999", "2006-01-02T15:04:05", time.DateOnly} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

func (c *Client) do(ctx context.Context, method, path string, body []byte, out any) error {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.BaseURL, "/")+path, rd)
	if err != nil {
		return unavailable("build request: %v", err)
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.APIKey != "" {
		req.Header.Set("Authorization", "ApiKey "+c.APIKey)
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return unavailable("%s %s: %v", method, pathOnly(path), err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return unavailable("read %s: %v", pathOnly(path), err)
	}
	if resp.StatusCode != http.StatusOK {
		return unavailable("%s %s: HTTP %d", method, pathOnly(path), resp.StatusCode)
	}
	if err := json.Unmarshal(data, out); err != nil {
		return unavailable("decode %s: %v", pathOnly(path), err)
	}
	return nil
}

func pathOnly(p string) string {
	if i := strings.IndexByte(p, '?'); i >= 0 {
		return p[:i]
	}
	return p
}
