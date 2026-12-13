package api

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"agent-context-insights/internal/adapters"
	"agent-context-insights/internal/pricing"
	"agent-context-insights/internal/testutil"
	"agent-context-insights/internal/watcher"
)

func v2Handler(t *testing.T) http.Handler {
	t.Helper()
	d := testutil.OpenDB(t)
	seedAPIData(t, d)
	cfg := testutil.ConfigWith(filepath.Join(t.TempDir(), "missing.db"), filepath.Join(t.TempDir(), "missing.db"), filepath.Join(t.TempDir(), "missing"))
	reg := adapters.NewRegistry(cfg, pricing.DefaultPricing(), d)
	return NewAPI(d, reg, watcher.NewHub(), pricing.DefaultPricing(), filepath.Join(t.TempDir(), "pricing.json"))
}

const v2Range = "?range=custom&from=2023-11-14T22:00:00Z&to=2023-11-15T00:00:00Z"

func getV2(t *testing.T, h http.Handler) map[string]any {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/overview-v2"+v2Range, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/overview-v2 = %d: %s", rec.Code, rec.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return out
}

func approx(got, want float64) bool { return math.Abs(got-want) < 1e-3 }

func TestOverviewV2KPIs(t *testing.T) {
	out := getV2(t, v2Handler(t))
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
}
