package adapters

import (
	"context"
	"path/filepath"
	"testing"

	"agent-context-insights/internal/adapters/common"
	"agent-context-insights/internal/pricing"
	"agent-context-insights/internal/testutil"
)

// TestRegistryRegistersDeepSeek proves the deepseek harness is wired into the
// registry: ordered, enabled, present in Status, and reaching SyncOne.
func TestRegistryRegistersDeepSeek(t *testing.T) {
	cfg := testutil.ConfigWith(
		filepath.Join(t.TempDir(), "missing.db"),
		filepath.Join(t.TempDir(), "missing.db"),
		filepath.Join(t.TempDir(), "missing"),
	)
	d := testutil.OpenDB(t)
	reg := NewRegistry(cfg, pricing.DefaultPricing(), d)

	order := reg.Order()
	found := false
	for _, n := range order {
		if n == "deepseek" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("deepseek not in Order(): %v", order)
	}
	if len(order) != 4 {
		t.Fatalf("Order() length = %d, want 4: %v", len(order), order)
	}
	if !reg.Enabled("deepseek") {
		t.Fatal("deepseek should be enabled by default")
	}

	var ds *AdapterStatus
	for _, st := range reg.Status(context.Background()) {
		if st.Name == "deepseek" {
			ds = &st
			break
		}
	}
	if ds == nil {
		t.Fatal("deepseek missing from Status()")
	}
	if ds.Label != "DeepSeek" {
		t.Errorf("label = %q, want DeepSeek", ds.Label)
	}

	// SyncOne through the registry on a non-existent path must surface
	// ErrNotFound (the normal "not installed" path), not crash.
	_, err := reg.SyncOne(context.Background(), "deepseek")
	if err != common.ErrNotFound {
		t.Fatalf("SyncOne(deepseek) err = %v, want ErrNotFound", err)
	}
}
