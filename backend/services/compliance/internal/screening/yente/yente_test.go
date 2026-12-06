package yente

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/borderless/backend/services/compliance/internal/screening"
)

const catalogJSON = `{"datasets": [
	{"name": "sanctions", "version": "20261203120501-abc", "updated_at": "2026-12-03T12:05:01"},
	{"name": "default", "version": "", "last_export": "2026-12-03T06:00:00Z"},
	{"name": "undated", "version": "latest"}
]}`

// fakeYente is a minimal yente: /catalog and /match/{dataset}.
type fakeYente struct {
	t          *testing.T
	matchCode  int
	catalogHit atomic.Int32
	lastBody   matchRequest
	lastQuery  string
	lastAuth   string
	results    map[string]any // per query key
}

func (f *fakeYente) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.lastAuth = r.Header.Get("Authorization")
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/catalog":
		f.catalogHit.Add(1)
		_, _ = w.Write([]byte(catalogJSON))
	case r.Method == http.MethodPost && r.URL.Path == "/match/sanctions":
		if f.matchCode != 0 {
			w.WriteHeader(f.matchCode)
			return
		}
		f.lastQuery = r.URL.RawQuery
		if err := json.NewDecoder(r.Body).Decode(&f.lastBody); err != nil {
			f.t.Errorf("decode body: %v", err)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"responses": f.results, "limit": 5})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func newClient(t *testing.T, f *fakeYente) *Client {
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return &Client{BaseURL: srv.URL + "/", APIKey: "k1", Cutoff: 0.7, HTTP: &http.Client{Timeout: 2 * time.Second}}
}

func TestScreen_SendsPersonQueriesAndParsesMatches(t *testing.T) {
	f := &fakeYente{t: t, results: map[string]any{
		"q0": map[string]any{"status": 200, "results": []any{
			map[string]any{"id": "NK-1", "caption": "Ivan Sanctionov", "schema": "Person", "score": 0.93,
				"datasets": []string{"eu_fsf"}, "properties": map[string]any{"topics": []string{"sanction"}}},
		}},
		"q1": map[string]any{"status": 200, "results": []any{}},
	}}
	c := newClient(t, f)
	res, err := c.Screen(context.Background(), "sanctions", []screening.Query{
		{Names: []string{"ግርማ ወልደ", "Girma Welde"}, BirthDate: "1980-02-03", Nationality: "et"},
		{Names: []string{"Almaz Bekele"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 2 || len(res[0].Matches) != 1 || len(res[1].Matches) != 0 {
		t.Fatalf("results = %+v", res)
	}
	m := res[0].Matches[0]
	if m.EntityID != "NK-1" || m.Score != 0.93 || m.Topics[0] != "sanction" || m.Datasets[0] != "eu_fsf" {
		t.Fatalf("match = %+v", m)
	}
	if v := res[0].List; v.Version != "20261203120501-abc" || !v.UpdatedAt.Equal(time.Date(2026, 12, 3, 12, 5, 1, 0, time.UTC)) || v.Provider != "yente" {
		t.Fatalf("list version = %+v", v)
	}
	q := f.lastBody.Queries["q0"]
	if q.Schema != "Person" || len(q.Properties["name"]) != 2 || q.Properties["birthDate"][0] != "1980-02-03" || q.Properties["nationality"][0] != "et" {
		t.Fatalf("query sent = %+v", q)
	}
	if _, ok := f.lastBody.Queries["q1"].Properties["birthDate"]; ok {
		t.Fatal("an empty birth date must not be sent")
	}
	if f.lastQuery != "algorithm=logic-v2&cutoff=0.7&limit=5" {
		t.Fatalf("params = %q", f.lastQuery)
	}
	if f.lastAuth != "ApiKey k1" {
		t.Fatalf("auth = %q", f.lastAuth)
	}
}

func TestListVersion_DatesAndCaches(t *testing.T) {
	f := &fakeYente{t: t}
	c := newClient(t, f)
	v, err := c.ListVersion(context.Background(), "default")
	if err != nil || !v.UpdatedAt.Equal(time.Date(2026, 12, 3, 6, 0, 0, 0, time.UTC)) {
		t.Fatalf("default = %+v, %v (dated from last_export)", v, err)
	}
	if _, err := c.ListVersion(context.Background(), "sanctions"); err != nil {
		t.Fatal(err)
	}
	if f.catalogHit.Load() != 1 {
		t.Fatalf("catalog fetched %d times, want 1 (cached)", f.catalogHit.Load())
	}
	// Freshness that cannot be shown is not assumed.
	for _, d := range []string{"undated", "missing"} {
		if _, err := c.ListVersion(context.Background(), d); !errors.Is(err, screening.ErrUnavailable) {
			t.Fatalf("%s: err = %v, want ErrUnavailable", d, err)
		}
	}
}

// Fail closed: every kind of failure is ErrUnavailable, never "no match".
func TestScreen_FailuresAreUnavailable(t *testing.T) {
	q := []screening.Query{{Names: []string{"Almaz Bekele"}}}

	t.Run("http error", func(t *testing.T) {
		c := newClient(t, &fakeYente{t: t, matchCode: http.StatusInternalServerError})
		if _, err := c.Screen(context.Background(), "sanctions", q); !errors.Is(err, screening.ErrUnavailable) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("missing response", func(t *testing.T) {
		c := newClient(t, &fakeYente{t: t, results: map[string]any{}})
		if _, err := c.Screen(context.Background(), "sanctions", q); !errors.Is(err, screening.ErrUnavailable) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("per-query error status", func(t *testing.T) {
		c := newClient(t, &fakeYente{t: t, results: map[string]any{"q0": map[string]any{"status": 500}}})
		if _, err := c.Screen(context.Background(), "sanctions", q); !errors.Is(err, screening.ErrUnavailable) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("timeout", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(300 * time.Millisecond)
		}))
		t.Cleanup(srv.Close)
		c := &Client{BaseURL: srv.URL, HTTP: &http.Client{Timeout: 50 * time.Millisecond}}
		if _, err := c.Screen(context.Background(), "sanctions", q); !errors.Is(err, screening.ErrUnavailable) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("unreachable", func(t *testing.T) {
		c := &Client{BaseURL: "http://127.0.0.1:1", HTTP: &http.Client{Timeout: time.Second}}
		if _, err := c.Screen(context.Background(), "sanctions", q); !errors.Is(err, screening.ErrUnavailable) {
			t.Fatalf("err = %v", err)
		}
	})
}
