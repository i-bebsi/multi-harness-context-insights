package pricing

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestCostAndLookup(t *testing.T) {
	p := DefaultPricing()
	got, ok := p.Cost("claude-sonnet-4-5", 1_000_000, 1_000_000, 0, 1_000_000, 1_000_000)
	if !ok {
		t.Fatalf("cost for claude-sonnet-4-5 not found")
	}
	want := 3.0 + 15.0 + 0.3 + 3.75
	if got < want-1e-9 || got > want+1e-9 {
		t.Fatalf("cost = %v, want %v", got, want)
	}

	// Unknown models use the conservative default table (1 / 3 / 0.1 / 1.25).
	got, ok = p.Cost("mystery-model", 1_000_000, 0, 0, 0, 0)
	if !ok {
		t.Fatalf("expected default fallback, got ok=false")
	}
	if got < 0.999 || got > 1.001 {
		t.Fatalf("default cost = %v, want ~1", got)
	}
}

func TestCacheHit(t *testing.T) {
	got, ok := CacheHit(1000, 500)
	if !ok {
		t.Fatalf("expected cache hit to be available")
	}
	if got < 0.3333 || got > 0.3334 {
		t.Fatalf("cache hit = %v, want ~0.3333", got)
	}
	if _, ok := CacheHit(0, 0); ok {
		t.Fatalf("expected unavailable when there are no prompt tokens")
	}
}

func TestLoadOverridesAndMerges(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "pricing.json")
	payload := map[string]any{
		"default": map[string]float64{"input_per_mtok": 2, "output_per_mtok": 8, "cache_read_per_mtok": 0.2, "cache_write_per_mtok": 2},
		"models": map[string]map[string]float64{
			"custom-model": {"input_per_mtok": 7, "output_per_mtok": 9, "cache_read_per_mtok": 0.7, "cache_write_per_mtok": 1.4},
		},
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	got, ok := p.Cost("custom-model", 1_000_000, 1_000_000, 0, 1_000_000, 1_000_000)
	if !ok {
		t.Fatalf("custom model missing")
	}
	want := 7 + 9 + 0.7 + 1.4
	if got < want-1e-9 || got > want+1e-9 {
		t.Fatalf("custom cost = %v, want %v", got, want)
	}
	// Built-in models not overridden should still exist.
	if _, ok := p.Lookup("claude-haiku-4-5"); !ok {
		t.Fatalf("built-in model missing after merge")
	}
	// Unknown models should still get the (possibly overridden) default price.
	if got, ok := p.Cost("nonexistent-model", 1_000_000, 0, 0, 0, 0); !ok || got < 1.999 || got > 2.001 {
		t.Fatalf("default fallback cost = %v (ok=%v), want ~2", got, ok)
	}
}

func TestLoadMissingUsesDefaults(t *testing.T) {
	p, err := Load(filepath.Join(t.TempDir(), "missing.json"))
	if err != nil {
		t.Fatalf("load missing: %v", err)
	}
	if p.Default.Input != 1 {
		t.Fatalf("default input = %v, want 1", p.Default.Input)
	}
}

// TestDefaultPricingMatchesDocsCSV keeps the default pricing table in sync with
// docs/pricing - pricing.csv, which is the source of truth: the embedded copy
// must match the docs file row-for-row, and every docs row must exist in
// DefaultPricing with exactly the CSV rates.
func TestDefaultPricingMatchesDocsCSV(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "docs", "pricing - pricing.csv"))
	if err != nil {
		t.Fatalf("read docs csv: %v", err)
	}
	docsRows, err := ParseCSV(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("parse docs csv: %v", err)
	}
	embeddedRows, err := DefaultCSVRows()
	if err != nil {
		t.Fatalf("parse embedded csv: %v", err)
	}
	if len(docsRows) != len(embeddedRows) {
		t.Fatalf("docs csv has %d rows, embedded copy has %d — copy docs/pricing - pricing.csv into internal/pricing/default_pricing.csv", len(docsRows), len(embeddedRows))
	}
	for i := range docsRows {
		if docsRows[i].Model != embeddedRows[i].Model || docsRows[i].Price != embeddedRows[i].Price {
			t.Errorf("row %d: docs %q %+v, embedded %q %+v", i, docsRows[i].Model, docsRows[i].Price, embeddedRows[i].Model, embeddedRows[i].Price)
		}
	}
	p := DefaultPricing()
	for _, r := range docsRows {
		got, ok := p.Models[r.Model]
		if !ok {
			t.Errorf("docs csv model %q missing from DefaultPricing", r.Model)
			continue
		}
		if got != r.Price {
			t.Errorf("docs csv model %q has rates %+v, DefaultPricing has %+v", r.Model, r.Price, got)
		}
	}
}
