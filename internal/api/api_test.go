package api

import (
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"agent-context-insights/internal/adapters"
	"agent-context-insights/internal/db"
	"agent-context-insights/internal/model"
	"agent-context-insights/internal/pricing"
	"agent-context-insights/internal/testutil"
	"agent-context-insights/internal/watcher"
)

const apiBase float64 = 1700000000

func seedAPIData(t *testing.T, d *db.DB) {
	t.Helper()
	h1 := model.Session{
		ID: "hermes:h1", Harness: "hermes", ExternalSessionID: "h1", ProjectName: "alpha",
		Title: "Alpha", Model: "test-model", StartedAt: apiBase, UpdatedAt: apiBase + 100,
		InputTokens: 1000, OutputTokens: 200, ReasoningTokens: 10, CacheReadTokens: 500,
		TotalTokens: 1710, EstCostUSD: 0.5, CostSource: "harness", TurnsCount: 2, StepsCount: 3,
	}
	h2 := model.Session{
		ID: "opencode:h2", Harness: "opencode", ExternalSessionID: "h2", ProjectName: "beta",
		Title: "Beta", Model: "oc-model", StartedAt: apiBase + 200, UpdatedAt: apiBase + 400,
		InputTokens: 2000, OutputTokens: 100, CacheReadTokens: 1000, TotalTokens: 3100,
		EstCostUSD: 0.2, CostSource: "estimated", TurnsCount: 1, StepsCount: 1,
	}
	if err := d.UpsertSession(h1); err != nil {
		t.Fatalf("upsert h1: %v", err)
	}
	if err := d.UpsertSession(h2); err != nil {
		t.Fatalf("upsert h2: %v", err)
	}
	events := []model.Event{
		{SessionID: "hermes:h1", Harness: "hermes", EventType: "tool_call", ToolName: "bash", CommandHead: "git", OccurredAt: apiBase + 10},
		{SessionID: "hermes:h1", Harness: "hermes", EventType: "tool_result", ToolName: "bash", CommandHead: "git", DurationMS: 1000, OccurredAt: apiBase + 11},
		{SessionID: "opencode:h2", Harness: "opencode", EventType: "tool_call", ToolName: "bash", CommandHead: "npm", OccurredAt: apiBase + 210},
	}
	if err := d.ReplaceSessionEvents("hermes:h1", events[:2]); err != nil {
		t.Fatalf("replace h1 events: %v", err)
	}
	if err := d.ReplaceSessionEvents("opencode:h2", events[2:]); err != nil {
		t.Fatalf("replace h2 events: %v", err)
	}
}

func do(t *testing.T, h http.Handler, target string) (int, map[string]any) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	if rec.Code != http.StatusOK {
		body, _ := io.ReadAll(rec.Body)
		t.Fatalf("%s: status %d body %s", target, rec.Code, body)
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s: invalid json %v: %s", target, err, rec.Body.String())
	}
	return rec.Code, out
}

func TestAPIOverviewSessionsFilters(t *testing.T) {
	d := testutil.OpenDB(t)
	seedAPIData(t, d)
	cfg := testutil.ConfigWith(filepath.Join(t.TempDir(), "missing.db"), filepath.Join(t.TempDir(), "missing.db"), filepath.Join(t.TempDir(), "missing"))
	reg := adapters.NewRegistry(cfg, pricing.DefaultPricing(), d)
	h := apiNew(t, d, reg)
	f := "?from=2023-11-14T22:00:00Z&to=2023-11-15T00:00:00Z&range=custom"
	_, overview := do(t, h, "/api/overview"+f)
	kpis := overview["kpis"].(map[string]any)
	if got := int(kpis["sessions"].(float64)); got != 2 {
		t.Errorf("sessions = %d, want 2", got)
	}
	if got := int(kpis["input_tokens"].(float64)); got != 3000 {
		t.Errorf("input = %d, want 3000", got)
	}
	if got := int(kpis["total_tokens"].(float64)); got != 4810 {
		t.Errorf("total = %d, want 4810", got)
	}
	if got := int(kpis["tool_calls"].(float64)); got != 2 {
		t.Errorf("tool calls = %d, want 2", got)
	}
	if got := int(kpis["commands"].(float64)); got != 2 {
		t.Errorf("commands = %d, want 2", got)
	}
	if got := kpis["est_cost_usd"].(float64); got < 0.69 || got > 0.71 {
		t.Errorf("cost = %v, want ~0.7", got)
	}
	hit := kpis["cache_hit_pct"].(float64)
	if hit < 0.332 || hit > 0.335 {
		t.Errorf("cache hit = %v, want ~0.3333", hit)
	}
	if got := kpis["active_minutes"].(float64); got < 4.9 || got > 5.1 {
		t.Errorf("active minutes = %v, want ~5", got)
	}
	if got := int(overview["token_stats"].(map[string]any)["total_tokens"].(float64)); got != 4810 {
		t.Errorf("token stats total = %d, want 4810", got)
	}
	if len(overview["daily"].([]any)) == 0 || len(overview["heatmap"].([]any)) != 365 {
		t.Errorf("daily/heatmap missing: daily=%d heatmap=%d", len(overview["daily"].([]any)), len(overview["heatmap"].([]any)))
	}
	if len(overview["top_tools"].([]any)) != 1 {
		t.Errorf("top tools = %v, want one bash entry", overview["top_tools"])
	} else if m := overview["top_tools"].([]any)[0].(map[string]any); int(m["count"].(float64)) != 2 || m["name"] != "bash" {
		t.Errorf("top tool = %v, want bash count 2", m)
	}
	if len(overview["by_harness"].([]any)) != 2 {
		t.Errorf("by_harness = %v, want 2", overview["by_harness"])
	}

	_, filtered := do(t, h, "/api/sessions?range=custom&from=2023-11-14T22:00:00Z&to=2023-11-15T00:00:00Z&harness=hermes&limit=10")
	if got := int(filtered["total"].(float64)); got != 1 {
		t.Errorf("filtered sessions total = %d, want 1", got)
	}
	items := filtered["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("items = %v, want 1", items)
	}
	item := items[0].(map[string]any)
	if item["title"] != "Alpha" || item["harness"] != "hermes" {
		t.Errorf("item = %v", item)
	}

	_, searched := do(t, h, "/api/sessions?range=custom&from=2023-11-14T22:00:00Z&to=2023-11-15T00:00:00Z&q=Beta")
	if got := int(searched["total"].(float64)); got != 1 {
		t.Errorf("search total = %d, want 1", got)
	}
}

func TestAPIHealthAdaptersAndStatic(t *testing.T) {
	d := testutil.OpenDB(t)
	cfg := testutil.ConfigWith(filepath.Join(t.TempDir(), "missing.db"), filepath.Join(t.TempDir(), "missing.db"), filepath.Join(t.TempDir(), "missing"))
	reg := adapters.NewRegistry(cfg, pricing.DefaultPricing(), d)
	h := apiNew(t, d, reg)

	_, health := do(t, h, "/api/health")
	if health["ok"] != true {
		t.Errorf("health.ok = %v, want true", health["ok"])
	}
	if got := int(health["adapters"].(float64)); got != 3 {
		t.Errorf("health.adapters = %d, want 3", got)
	}

	_, status := do(t, h, "/api/adapters/status")
	items := status["adapters"].([]any)
	if len(items) != 3 {
		t.Fatalf("adapters = %d, want 3", len(items))
	}
	names := map[string]bool{}
	for _, it := range items {
		m := it.(map[string]any)
		names[m["name"].(string)] = true
	}
	for _, want := range []string{"hermes", "opencode", "claude-code"} {
		if !names[want] {
			t.Errorf("adapter %q missing from status", want)
		}
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/index.html", nil))
	if rec.Code != http.StatusOK {
		entries, _ := fs.ReadDir(webDist, "static/dist")
		t.Fatalf("static status = %d location=%q body=%s entries=%v", rec.Code, rec.Header().Get("Location"), rec.Body.String(), entries)
	}
	if ct := rec.Header().Get("Content-Type"); len(ct) == 0 || ct[:9] != "text/html" {
		t.Errorf("static content-type = %q", ct)
	}
	if rec.Body.Len() == 0 {
		t.Errorf("static body empty")
	}
}

func apiNew(t *testing.T, d *db.DB, reg *adapters.Registry) http.Handler {
	t.Helper()
	return NewAPI(d, reg, watcher.NewHub(), pricing.DefaultPricing())
}

func TestAPIPricing(t *testing.T) {
	d := testutil.OpenDB(t)
	cfg := testutil.ConfigWith(filepath.Join(t.TempDir(), "missing.db"), filepath.Join(t.TempDir(), "missing.db"), filepath.Join(t.TempDir(), "missing"))
	reg := adapters.NewRegistry(cfg, pricing.DefaultPricing(), d)
	h := apiNew(t, d, reg)

	_, body := do(t, h, "/api/pricing")
	def := body["default"].(map[string]any)
	if got := def["input_per_mtok"].(float64); got != 1 {
		t.Errorf("default input = %v, want 1", got)
	}
	if got := def["output_per_mtok"].(float64); got != 3 {
		t.Errorf("default output = %v, want 3", got)
	}

	models := body["models"].([]any)
	if len(models) == 0 {
		t.Fatal("models empty")
	}
	prev := ""
	for _, it := range models {
		m := it.(map[string]any)
		name := m["model"].(string)
		if name < prev {
			t.Errorf("models not sorted: %q after %q", name, prev)
		}
		prev = name
		if name == "claude-sonnet-4-5" {
			if m["input_per_mtok"].(float64) != 3 || m["output_per_mtok"].(float64) != 15 {
				t.Errorf("sonnet prices = %v/%v, want 3/15", m["input_per_mtok"], m["output_per_mtok"])
			}
		}
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/pricing", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST /api/pricing status = %d, want 405", rec.Code)
	}
}
