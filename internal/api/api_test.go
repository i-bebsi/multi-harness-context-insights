package api

import (
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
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
	if got := kpis["active_seconds"].(float64); got < 299.5 || got > 300.5 {
		t.Errorf("active seconds = %v, want 300", got)
	}
	// The enhanced overview payload carries the token breakdown under
	// token_stats (the old flat kpis.input_tokens fields are gone).
	ts := overview["token_stats"].(map[string]any)
	if got := int(ts["input_tokens"].(float64)); got != 3000 {
		t.Errorf("token stats input = %d, want 3000", got)
	}
	if got := int(ts["total_tokens"].(float64)); got != 4810 {
		t.Errorf("token stats total = %d, want 4810", got)
	}
	for _, key := range []string{"timing_stats", "skills", "skills_summary", "tools_summary", "commands_summary"} {
		if _, ok := overview[key]; !ok {
			t.Errorf("overview payload missing %q (consolidated endpoint must serve the full payload)", key)
		}
	}
	// The separate v2 route was removed: /api/overview is the only overview
	// endpoint, so /api/overview-v2 must not answer with JSON data anymore.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/overview-v2"+f, nil))
	if strings.Contains(rec.Body.String(), `"kpis"`) {
		t.Errorf("/api/overview-v2 still serves overview JSON: %s", rec.Body.String())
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
	if got := int(health["adapters"].(float64)); got != 4 {
		t.Errorf("health.adapters = %d, want 4", got)
	}

	_, status := do(t, h, "/api/adapters/status")
	items := status["adapters"].([]any)
	if len(items) != 4 {
		t.Fatalf("adapters = %d, want 4", len(items))
	}
	names := map[string]bool{}
	for _, it := range items {
		m := it.(map[string]any)
		names[m["name"].(string)] = true
	}
	for _, want := range []string{"hermes", "opencode", "claude-code", "deepseek"} {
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
	return NewAPI(d, reg, watcher.NewHub(), pricing.DefaultPricing(), filepath.Join(t.TempDir(), "pricing.json"), filepath.Join(t.TempDir(), "public"))
}

func TestAPIPublicServesFile(t *testing.T) {
	d := testutil.OpenDB(t)
	cfg := testutil.ConfigWith(filepath.Join(t.TempDir(), "missing.db"), filepath.Join(t.TempDir(), "missing.db"), filepath.Join(t.TempDir(), "missing"))
	reg := adapters.NewRegistry(cfg, pricing.DefaultPricing(), d)
	pubDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(pubDir, "test.dmg"), []byte("dmg"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := NewAPI(d, reg, watcher.NewHub(), pricing.DefaultPricing(), filepath.Join(t.TempDir(), "pricing.json"), pubDir)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/public/test.dmg", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /public/test.dmg = %d, want 200", rec.Code)
	}
	if got := rec.Body.String(); got != "dmg" {
		t.Errorf("body = %q, want dmg", got)
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, "attachment") {
		t.Errorf("Content-Disposition = %q, want attachment", cd)
	}
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/public/nope.dmg", nil))
	if rec2.Code != http.StatusNotFound {
		t.Errorf("GET /public/nope.dmg = %d, want 404", rec2.Code)
	}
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
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/api/pricing", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("PUT /api/pricing status = %d, want 405", rec.Code)
	}
}

func TestAPIPricingCSVUpload(t *testing.T) {
	d := testutil.OpenDB(t)
	seedAPIData(t, d)
	cfg := testutil.ConfigWith(filepath.Join(t.TempDir(), "missing.db"), filepath.Join(t.TempDir(), "missing.db"), filepath.Join(t.TempDir(), "missing"))
	reg := adapters.NewRegistry(cfg, pricing.DefaultPricing(), d)
	pricingPath := filepath.Join(t.TempDir(), "pricing.json")
	h := NewAPI(d, reg, watcher.NewHub(), pricing.DefaultPricing(), pricingPath, filepath.Join(t.TempDir(), "public"))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/pricing.csv", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/pricing.csv = %d, want 200", rec.Code)
	}
	csvBody := rec.Body.String()
	if !strings.Contains(csvBody, "model,input_per_mtok,output_per_mtok,cache_read_per_mtok,cache_write_per_mtok,source") {
		t.Errorf("CSV header missing:\n%s", csvBody)
	}
	if !strings.Contains(csvBody, "oc-model,1,3,0.1,1.25,fallback") {
		t.Errorf("CSV should include used model oc-model on fallback:\n%s", csvBody)
	}

	upload := "model,input_per_mtok,output_per_mtok,cache_read_per_mtok,cache_write_per_mtok,source\n" +
		"claude-sonnet-4-5,4,20,0.4,5,pricing\n" +
		"oc-model,2,8,0.2,2,fallback\n" +
		"brand-new-model,1,2,0.1,1,pricing\n"
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/pricing", strings.NewReader(upload))
	req.Header.Set("Content-Type", "text/csv")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/pricing = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode upload response: %v", err)
	}
	if resp["added"].(float64) != 2 || resp["updated"].(float64) != 1 {
		t.Errorf("added/updated = %v/%v, want 2/1", resp["added"], resp["updated"])
	}
	if resp["default_changed"].(bool) {
		t.Error("default should not change")
	}
	if resp["recalculated"].(float64) < 1 {
		t.Errorf("recalculated = %v, want >= 1", resp["recalculated"])
	}
	if resp["recalc_error"] != "" {
		t.Errorf("recalc_error = %v", resp["recalc_error"])
	}

	raw, err := os.ReadFile(pricingPath)
	if err != nil {
		t.Fatalf("read pricing.json: %v", err)
	}
	var file struct {
		Default pricing.ModelPrice            `json:"default"`
		Models  map[string]pricing.ModelPrice `json:"models"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatalf("decode pricing.json: %v", err)
	}
	if got := file.Models["oc-model"]; got.Input != 2 || got.Output != 8 || got.CacheRead != 0.2 || got.CacheWrite != 2 {
		t.Errorf("oc-model price = %+v, want 2/8/0.2/2", got)
	}
	if got := file.Models["brand-new-model"]; got.Input != 1 || got.Output != 2 {
		t.Errorf("brand-new-model price = %+v, want 1/2", got)
	}

	h2, ok, err := d.GetSession("opencode:h2")
	if err != nil || !ok {
		t.Fatalf("get opencode:h2: ok=%v err=%v", ok, err)
	}
	want := 2000*2/1e6 + 100*8/1e6 + 1000*0.2/1e6
	if h2.EstCostUSD < want-1e-12 || h2.EstCostUSD > want+1e-12 {
		t.Errorf("oc-model cost = %v, want ~%v", h2.EstCostUSD, want)
	}
	if h2.CostSource != "estimated" {
		t.Errorf("cost source = %q, want estimated", h2.CostSource)
	}
	h1, ok, err := d.GetSession("hermes:h1")
	if err != nil || !ok {
		t.Fatalf("get hermes:h1: ok=%v err=%v", ok, err)
	}
	if h1.EstCostUSD != 0.5 || h1.CostSource != "harness" {
		t.Errorf("harness session changed: cost=%v source=%q", h1.EstCostUSD, h1.CostSource)
	}

	_, body := do(t, h, "/api/pricing")
	models := body["models"].([]any)
	found := map[string]bool{}
	for _, it := range models {
		found[it.(map[string]any)["model"].(string)] = true
	}
	if !found["oc-model"] || !found["brand-new-model"] {
		t.Error("uploaded models missing from /api/pricing")
	}
	ocPriced := false
	for _, it := range body["used"].([]any) {
		m := it.(map[string]any)
		if m["model"].(string) == "oc-model" {
			ocPriced = m["priced"].(bool)
		}
	}
	if !ocPriced {
		t.Error("oc-model should be marked priced after upload")
	}
}

func TestAPIPricingDisplayTable(t *testing.T) {
	d := testutil.OpenDB(t)
	seedAPIData(t, d)
	cfg := testutil.ConfigWith(filepath.Join(t.TempDir(), "missing.db"), filepath.Join(t.TempDir(), "missing.db"), filepath.Join(t.TempDir(), "missing"))
	reg := adapters.NewRegistry(cfg, pricing.DefaultPricing(), d)
	h := apiNew(t, d, reg)

	_, body := do(t, h, "/api/pricing")
	tableRows := body["table"].([]any)

	csvRows, err := pricing.DefaultCSVRows()
	if err != nil {
		t.Fatalf("default csv rows: %v", err)
	}
	// Seeded sessions use oc-model and test-model; neither is in the default
	// CSV table, so both are appended after the default rows in usage order.
	if len(tableRows) != len(csvRows)+2 {
		t.Fatalf("table rows = %d, want %d (default CSV + 2 used)", len(tableRows), len(csvRows)+2)
	}
	for i, cr := range csvRows {
		row := tableRows[i].(map[string]any)
		if row["model"].(string) != cr.Model {
			t.Errorf("table row %d = %q, want default CSV order %q", i, row["model"], cr.Model)
		}
		if row["input_per_mtok"].(float64) != cr.Price.Input {
			t.Errorf("model %q input = %v, want %v", cr.Model, row["input_per_mtok"], cr.Price.Input)
		}
	}
	extras := map[string]map[string]any{}
	for _, it := range tableRows[len(csvRows):] {
		m := it.(map[string]any)
		extras[m["model"].(string)] = m
	}
	oc, ok := extras["oc-model"]
	if !ok {
		t.Fatalf("oc-model missing from table extras: %v", extras)
	}
	if oc["priced"].(bool) {
		t.Error("oc-model should be on the default fallback before any upload")
	}
	if oc["sessions"].(float64) != 1 {
		t.Errorf("oc-model sessions = %v, want 1", oc["sessions"])
	}
	if _, ok := extras["test-model"]; !ok {
		t.Error("test-model missing from table extras")
	}
}

func TestAPIPricingCSVInvalid(t *testing.T) {
	d := testutil.OpenDB(t)
	cfg := testutil.ConfigWith(filepath.Join(t.TempDir(), "missing.db"), filepath.Join(t.TempDir(), "missing.db"), filepath.Join(t.TempDir(), "missing"))
	reg := adapters.NewRegistry(cfg, pricing.DefaultPricing(), d)
	pricingPath := filepath.Join(t.TempDir(), "pricing.json")
	h := NewAPI(d, reg, watcher.NewHub(), pricing.DefaultPricing(), pricingPath, filepath.Join(t.TempDir(), "public"))

	body := "model,input_per_mtok,output_per_mtok,cache_read_per_mtok,cache_write_per_mtok,source\noc-model,-1,0,0,0,pricing\n"
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/pricing", strings.NewReader(body))
	req.Header.Set("Content-Type", "text/csv")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("POST /api/pricing = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(pricingPath); !os.IsNotExist(err) {
		t.Errorf("pricing.json should not be written, err=%v", err)
	}
	_, body2 := do(t, h, "/api/pricing")
	for _, it := range body2["models"].([]any) {
		if it.(map[string]any)["model"].(string) == "oc-model" {
			t.Error("oc-model appeared after an invalid upload")
		}
	}
}

func TestAPIHealthIncludesVersion(t *testing.T) {
	d := testutil.OpenDB(t)
	cfg := testutil.ConfigWith(filepath.Join(t.TempDir(), "missing.db"), filepath.Join(t.TempDir(), "missing.db"), filepath.Join(t.TempDir(), "missing"))
	reg := adapters.NewRegistry(cfg, pricing.DefaultPricing(), d)
	h := NewAPI(d, reg, watcher.NewHub(), pricing.DefaultPricing(), filepath.Join(t.TempDir(), "pricing.json"), filepath.Join(t.TempDir(), "public"))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/health", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/health = %d", rec.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body["version"] != Version {
		t.Errorf("health version = %v, want %q", body["version"], Version)
	}
}
