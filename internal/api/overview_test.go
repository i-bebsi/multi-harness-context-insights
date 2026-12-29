package api

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"agent-context-insights/internal/adapters"
	"agent-context-insights/internal/model"
	"agent-context-insights/internal/pricing"
	"agent-context-insights/internal/testutil"
	"agent-context-insights/internal/watcher"
)

func overviewHandler(t *testing.T) http.Handler {
	t.Helper()
	d := testutil.OpenDB(t)
	seedAPIData(t, d)
	cfg := testutil.ConfigWith(filepath.Join(t.TempDir(), "missing.db"), filepath.Join(t.TempDir(), "missing.db"), filepath.Join(t.TempDir(), "missing"))
	reg := adapters.NewRegistry(cfg, pricing.DefaultPricing(), d)
	return NewAPI(d, reg, watcher.NewHub(), pricing.DefaultPricing(), filepath.Join(t.TempDir(), "pricing.json"), filepath.Join(t.TempDir(), "public"))
}

const overviewRange = "?range=custom&from=2023-11-14T22:00:00Z&to=2023-11-15T00:00:00Z"

func getOverview(t *testing.T, h http.Handler) map[string]any {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/overview"+overviewRange, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/overview = %d: %s", rec.Code, rec.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return out
}

func approx(got, want float64) bool { return math.Abs(got-want) < 1e-3 }

func TestOverviewKPIs(t *testing.T) {
	out := getOverview(t, overviewHandler(t))
	if out["version"] != "1.0.0" {
		t.Errorf("version = %v, want 1.0.0", out["version"])
	}
	k := out["kpis"].(map[string]any)
	checks := []struct {
		name string
		got  any
		want any
	}{
		{"sessions", k["sessions"], float64(2)},
		{"archived_sessions", k["archived_sessions"], float64(0)},
		{"turns", k["turns"], float64(3)},
		{"model_calls", k["model_calls"], float64(4)},
		{"total_tokens", k["total_tokens"], float64(4810)},
		{"priced_sessions", k["priced_sessions"], float64(1)},
		{"sessions_with_cache", k["sessions_with_cache"], float64(2)},
		{"tool_calls", k["tool_calls"], float64(2)},
		{"commands", k["commands"], float64(2)},
		{"tool_run_seconds", k["tool_run_seconds"], float64(1)},
		{"active_seconds", k["active_seconds"], float64(300)},
		{"throughput_available", k["throughput_available"], true},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("kpis.%s = %v, want %v", c.name, c.got, c.want)
		}
	}
	floats := []struct {
		name string
		got  float64
		want float64
	}{
		{"est_cost_usd", k["est_cost_usd"].(float64), 0.7},
		{"cache_hit_pct", k["cache_hit_pct"].(float64), 1500.0 / 4500.0},
		{"throughput_tps", k["throughput_tps"].(float64), 3310.0 / 300.0},
	}
	for _, c := range floats {
		if !approx(c.got, c.want) {
			t.Errorf("kpis.%s = %v, want ~%v", c.name, c.got, c.want)
		}
	}
	ts := out["token_stats"].(map[string]any)
	if ts["input_tokens"].(float64) != 3000 || ts["output_tokens"].(float64) != 300 ||
		ts["reasoning_tokens"].(float64) != 10 || ts["cache_read_tokens"].(float64) != 1500 ||
		ts["cache_write_tokens"].(float64) != 0 || ts["total_tokens"].(float64) != 4810 {
		t.Errorf("token_stats = %v", ts)
	}
	tmg := out["timing_stats"].(map[string]any)
	if !approx(tmg["lifetime_seconds"].(float64), 300) ||
		!approx(tmg["tool_run_seconds"].(float64), 1) ||
		!approx(tmg["model_seconds"].(float64), 299) ||
		tmg["available"] != true {
		t.Errorf("timing_stats = %v", tmg)
	}
	// Tool-run seconds broken down by normalized tool category (per-tool).
	cat := tmg["tool_run_by_category"].([]any)
	if len(cat) != 1 {
		t.Fatalf("tool_run_by_category = %d rows, want 1 (%v)", len(cat), cat)
	}
	if c := cat[0].(map[string]any); c["tool"] != "bash" || !approx(c["seconds"].(float64), 1) {
		t.Errorf("tool_run_by_category[0] = %v, want bash/1s", c)
	}
}

func TestOverviewSkillsAndRecentSessions(t *testing.T) {
	d := testutil.OpenDB(t)
	cfg := testutil.ConfigWith(filepath.Join(t.TempDir(), "missing.db"), filepath.Join(t.TempDir(), "missing.db"), filepath.Join(t.TempDir(), "missing"))
	reg := adapters.NewRegistry(cfg, pricing.DefaultPricing(), d)
	h := NewAPI(d, reg, watcher.NewHub(), pricing.DefaultPricing(), filepath.Join(t.TempDir(), "pricing.json"), filepath.Join(t.TempDir(), "public"))

	// Two sessions; skill events grouped by skill name across both.
	if err := d.UpsertSession(model.Session{
		ID: "hermes:h1", Harness: "hermes", ExternalSessionID: "h1", ProjectName: "alpha",
		Title: "Alpha", Model: "test-model", StartedAt: apiBase, UpdatedAt: apiBase + 100,
		TotalTokens: 100, TurnsCount: 1, StepsCount: 1,
	}); err != nil {
		t.Fatalf("upsert h1: %v", err)
	}
	if err := d.UpsertSession(model.Session{
		ID: "claude-code:h2", Harness: "claude-code", ExternalSessionID: "h2", ProjectName: "beta",
		Title: "Beta", Model: "test-model", StartedAt: apiBase + 200, UpdatedAt: apiBase + 400,
		TotalTokens: 200, TurnsCount: 1, StepsCount: 1,
	}); err != nil {
		t.Fatalf("upsert h2: %v", err)
	}
	if err := d.ReplaceSessionEvents("hermes:h1", []model.Event{
		{SessionID: "hermes:h1", Harness: "hermes", EventType: "tool_call", ToolName: "skill", CommandHead: "hermes-agent", OccurredAt: apiBase + 1},
		{SessionID: "hermes:h1", Harness: "hermes", EventType: "tool_call", ToolName: "skill", CommandHead: "hermes-agent", OccurredAt: apiBase + 2},
		{SessionID: "hermes:h1", Harness: "hermes", EventType: "tool_call", ToolName: "skill", CommandHead: "ego-browser", OccurredAt: apiBase + 3},
	}); err != nil {
		t.Fatalf("h1 events: %v", err)
	}
	if err := d.ReplaceSessionEvents("claude-code:h2", []model.Event{
		{SessionID: "claude-code:h2", Harness: "claude-code", EventType: "tool_call", ToolName: "skill", CommandHead: "nl2sql", OccurredAt: apiBase + 201},
	}); err != nil {
		t.Fatalf("h2 events: %v", err)
	}

	out := getOverview(t, h)
	skills := out["skills"].([]any)
	if len(skills) != 3 {
		t.Fatalf("skills = %d rows, want 3", len(skills))
	}
	first := skills[0].(map[string]any)
	if first["name"] != "hermes-agent" || first["count"].(float64) != 2 || first["sessions"].(float64) != 1 {
		t.Errorf("skills[0] = %v, want hermes-agent x2 in 1 session", first)
	}
	sum := out["skills_summary"].(map[string]any)
	if sum["distinct"].(float64) != 3 || sum["total"].(float64) != 4 {
		t.Errorf("skills_summary = %v, want distinct 3 total 4", sum)
	}
	// Skill loads are not shell commands: they must stay out of the
	// command-execution list and summary.
	cmds := out["top_commands"].([]any)
	for _, c := range cmds {
		if name := c.(map[string]any)["name"]; name == "hermes-agent" || name == "ego-browser" || name == "nl2sql" {
			t.Errorf("top_commands contains skill %q: %v", name, cmds)
		}
	}
	cmdSum := out["commands_summary"].(map[string]any)
	if cmdSum["total"].(float64) != 0 {
		t.Errorf("commands_summary = %v, want 0 (skills are not commands)", cmdSum)
	}
	recent := out["recent_sessions"].([]any)
	if len(recent) != 2 {
		t.Fatalf("recent_sessions = %d, want 2", len(recent))
	}
	r0 := recent[0].(map[string]any)
	if r0["id"] != "claude-code:h2" || r0["title"] != "Beta" {
		t.Errorf("recent_sessions[0] = %v, want latest-updated session (claude-code:h2 Beta)", r0)
	}
	if _, ok := r0["last_message_preview"]; !ok {
		t.Errorf("recent_sessions[0] missing last_message_preview: %v", r0)
	}
}

// queryGroups must return an empty, non-nil slice (JSON []) when the filter
// matches no rows. A nil slice would marshal to "null" and crash the
// frontend (e.g. Overview).length access (blank page on harness=opencode).
func TestQueryGroupsEmptyNonNull(t *testing.T) {
	d := testutil.OpenDB(t)
	seedAPIData(t, d)
	f := filt{harness: "opencode-that-does-not-exist", from: 0, to: 1700000000}
	got, err := queryGroups(d, f, true, 20)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil {
		t.Fatal("queryGroups returned nil slice; want empty non-nil [] so JSON stays []")
	}
	if len(got) != 0 {
		t.Fatalf("queryGroups = %d rows, want 0", len(got))
	}
}

func TestOverviewSections(t *testing.T) {
	out := getOverview(t, overviewHandler(t))
	daily := out["daily"].([]any)
	if len(daily) != 1 {
		t.Fatalf("daily = %d hari, want 1 (2023-11-14)", len(daily))
	}
	d0 := daily[0].(map[string]any)
	if d0["date"] != "2023-11-14" || d0["tokens"].(float64) != 4810 {
		t.Errorf("daily[0] = %v", d0)
	}
	if len(out["heatmap"].([]any)) == 0 {
		t.Error("heatmap kosong")
	}
	if len(out["by_project"].([]any)) != 2 || len(out["by_harness"].([]any)) != 2 {
		t.Errorf("groups = %v / %v", out["by_project"], out["by_harness"])
	}
	tt := out["top_tools"].([]any)
	if len(tt) != 1 || tt[0].(map[string]any)["name"] != "bash" {
		t.Errorf("top_tools = %v", tt)
	}
	tc := out["top_commands"].([]any)
	if len(tc) != 2 || tc[0].(map[string]any)["name"] != "git" {
		t.Errorf("top_commands = %v", tc)
	}
	ts := out["tools_summary"].(map[string]any)
	if ts["distinct"].(float64) != 1 || ts["total"].(float64) != 2 {
		t.Errorf("tools_summary = %v, want distinct 1 total 2", ts)
	}
	cs := out["commands_summary"].(map[string]any)
	if cs["distinct"].(float64) != 2 || cs["total"].(float64) != 2 {
		t.Errorf("commands_summary = %v, want distinct 2 total 2", cs)
	}
}
