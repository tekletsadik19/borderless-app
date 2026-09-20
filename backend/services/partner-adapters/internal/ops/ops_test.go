package ops

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/borderless/backend/services/partner-adapters/internal/postgres"
)

type fakeStore struct {
	set     []string
	cleared string
}

func (f *fakeStore) SetScenario(_ context.Context, _, capability, partner, target, scenario string, exp time.Time) error {
	f.set = append(f.set, capability+"|"+partner+"|"+target+"|"+scenario+"|"+exp.UTC().Format(time.RFC3339))
	return nil
}
func (f *fakeStore) ListActiveScenarios(context.Context) ([]postgres.ScenarioOverride, error) {
	return []postgres.ScenarioOverride{}, nil
}
func (f *fakeStore) ClearScenario(_ context.Context, id string) (bool, error) {
	f.cleared = id
	return true, nil
}

func do(h http.Handler, method, path, token, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(context.Background(), method, path, strings.NewReader(body))
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestAPIRequiresToken(t *testing.T) {
	h := New(&fakeStore{}, "secret")
	for _, tok := range []string{"", "wrong"} {
		if w := do(h, "GET", "/api/scenarios", tok, ""); w.Code != http.StatusUnauthorized {
			t.Fatalf("token %q: got %d", tok, w.Code)
		}
	}
	if w := do(h, "GET", "/api/scenarios", "secret", ""); w.Code != http.StatusOK {
		t.Fatalf("valid token: got %d", w.Code)
	}
	if w := do(h, "GET", "/", "", ""); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Simulator control panel") {
		t.Fatal("UI must be served without a token")
	}
}

func TestCreateValidationAndDefaults(t *testing.T) {
	f := &fakeStore{}
	h := New(f, "s")
	bad := []string{
		`{"capability":"NOPE","partner_id":"telebirr","scenario":"DOWN","ttl_minutes":5}`,
		`{"capability":"PAYOUT","partner_id":"telebirr","scenario":"BOGUS","ttl_minutes":5}`,
		`{"capability":"PAYOUT","partner_id":"","scenario":"DOWN","ttl_minutes":5}`,
		`{"capability":"PAYOUT","partner_id":"telebirr","scenario":"DOWN","ttl_minutes":0}`,
		`{"capability":"PAYOUT","partner_id":"telebirr","scenario":"DOWN","ttl_minutes":100000}`,
		`not json`,
	}
	for _, b := range bad {
		if w := do(h, "POST", "/api/scenarios", "s", b); w.Code != http.StatusBadRequest {
			t.Fatalf("%s: got %d", b, w.Code)
		}
	}
	if len(f.set) != 0 {
		t.Fatal("invalid requests must not write")
	}
	w := do(h, "POST", "/api/scenarios", "s", `{"capability":"PAYOUT","partner_id":" TeleBirr ","scenario":"DOWN","ttl_minutes":10}`)
	if w.Code != http.StatusCreated || len(f.set) != 1 || !strings.HasPrefix(f.set[0], "PAYOUT|telebirr|*|DOWN|") {
		t.Fatalf("got %d %v", w.Code, f.set)
	}
}

func TestClear(t *testing.T) {
	f := &fakeStore{}
	h := New(f, "s")
	if w := do(h, "DELETE", "/api/scenarios/not-a-uuid", "s", ""); w.Code != http.StatusNotFound {
		t.Fatalf("bad id: %d", w.Code)
	}
	id := "6f1b1c0e-5c56-4c9e-9a3b-1d2e3f405060"
	if w := do(h, "DELETE", "/api/scenarios/"+id, "s", ""); w.Code != http.StatusNoContent || f.cleared != id {
		t.Fatalf("clear: %d %q", w.Code, f.cleared)
	}
}
