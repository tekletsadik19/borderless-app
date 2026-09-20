// Package ops is the simulator ops control panel: a small authenticated
// JSON API plus an embedded single-page UI that lets a non-engineer
// force a named partner scenario for a bounded time. It writes the same
// scenario_overrides table the simulated adapters read.
package ops

import (
	"context"
	"crypto/subtle"
	_ "embed"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/borderless/backend/services/partner-adapters/internal/postgres"
	"github.com/borderless/backend/services/partner-adapters/internal/registry"
	"github.com/borderless/backend/services/partner-adapters/internal/simulated"
)

//go:embed ui.html
var uiHTML []byte

// MaxTTL bounds an override so a forgotten one cannot linger.
const MaxTTL = 24 * time.Hour

// Store is the persistence the panel needs.
type Store interface {
	SetScenario(ctx context.Context, id, capability, partnerID, targetRef, scenario string, expiresAt time.Time) error
	ListActiveScenarios(ctx context.Context) ([]postgres.ScenarioOverride, error)
	ClearScenario(ctx context.Context, id string) (bool, error)
}

// Handler serves the panel. Token must be non-empty.
type Handler struct {
	Store Store
	Token string
	Now   func() time.Time
}

// New returns the panel's http.Handler.
func New(store Store, token string) http.Handler {
	h := &Handler{Store: store, Token: token, Now: time.Now}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", h.ui)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	mux.HandleFunc("GET /api/options", h.auth(h.options))
	mux.HandleFunc("GET /api/scenarios", h.auth(h.list))
	mux.HandleFunc("POST /api/scenarios", h.auth(h.create))
	mux.HandleFunc("DELETE /api/scenarios/{id}", h.auth(h.clear))
	return mux
}

func (h *Handler) ui(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(uiHTML)
}

func (h *Handler) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare([]byte(got), []byte(h.Token)) != 1 {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid admin token"})
			return
		}
		next(w, r)
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

var (
	capabilities = []string{registry.CapabilityPayIn, registry.CapabilityPayout}
	scenarios    = []string{simulated.ScenarioDown, simulated.ScenarioDeclined, simulated.ScenarioDelayed}
)

func (h *Handler) options(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"capabilities":    capabilities,
		"scenarios":       scenarios,
		"max_ttl_minutes": int(MaxTTL / time.Minute),
	})
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	out, err := h.Store.ListActiveScenarios(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type createRequest struct {
	Capability string `json:"capability"`
	PartnerID  string `json:"partner_id"`
	TargetRef  string `json:"target_ref"`
	Scenario   string `json:"scenario"`
	TTLMinutes int    `json:"ttl_minutes"`
}

func contains(set []string, v string) bool {
	for _, s := range set {
		if s == v {
			return true
		}
	}
	return false
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	var in createRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
		return
	}
	in.PartnerID = strings.ToLower(strings.TrimSpace(in.PartnerID))
	in.TargetRef = strings.TrimSpace(in.TargetRef)
	if in.TargetRef == "" {
		in.TargetRef = "*"
	}
	ttl := time.Duration(in.TTLMinutes) * time.Minute
	switch {
	case !contains(capabilities, in.Capability):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "capability must be PAYIN or PAYOUT"})
		return
	case !contains(scenarios, in.Scenario):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unknown scenario"})
		return
	case in.PartnerID == "":
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "partner is required"})
		return
	case ttl <= 0 || ttl > MaxTTL:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "ttl_minutes must be between 1 and 1440"})
		return
	}
	id := uuid.NewString()
	expires := h.Now().Add(ttl)
	if err := h.Store.SetScenario(r.Context(), id, in.Capability, in.PartnerID, in.TargetRef, in.Scenario, expires); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": id, "expires_at": expires})
}

func (h *Handler) clear(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no active scenario with that id"})
		return
	}
	ok, err := h.Store.ClearScenario(r.Context(), id)
	switch {
	case err != nil:
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
	case !ok:
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no active scenario with that id"})
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
