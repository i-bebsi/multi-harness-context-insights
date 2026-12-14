package adapters

import (
	"context"
	"path/filepath"
	"testing"

	"agent-context-insights/internal/pricing"
	"agent-context-insights/internal/testutil"
)

func TestRegistrySyncAllThreeHarnesses(t *testing.T) {
	root := t.TempDir()
	hermes := filepath.Join(root, "state.db")
	testutil.HermesFixture(t, hermes)

	opencode := filepath.Join(root, "opencode.db")
	testutil.OpenCodeFixture(t, opencode, "mixed")

	claude := filepath.Join(root, "claude")
	testutil.WriteClaudeLines(t, filepath.Join(claude, "projects", "-work-claude-project", "sess-1.jsonl"), testutil.ClaudeInitialFixture()...)

	cfg := testutil.ConfigWith(hermes, opencode, claude)
	d := testutil.OpenDB(t)
	reg := NewRegistry(cfg, pricing.DefaultPricing(), d)

	res := reg.SyncAll(context.Background())
	for _, harness := range []string{"hermes", "opencode", "claude-code"} {
		r, ok := res[harness]
		if !ok {
			one, err := reg.SyncOne(context.Background(), harness)
			t.Errorf("%s: missing result (syncone=%+v err=%v)", harness, one, err)
			continue
		}
		if r.Sessions == 0 {
			t.Errorf("%s: no sessions synced (%s)", harness, r.Detail)
		}
	}

	var total int
	if err := d.QueryRow(`SELECT COUNT(*) FROM unified_sessions`).Scan(&total); err != nil {
		t.Fatal(err)
	}
	if total != 4 {
		t.Fatalf("unified sessions = %d, want 4", total)
	}
	var events int
	if err := d.QueryRow(`SELECT COUNT(*) FROM unified_events`).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if events < 5 {
		t.Fatalf("unified events = %d, want >= 5", events)
	}

	// Second full sync must be idempotent: same totals, no duplicates.
	reg.SyncAll(context.Background())
	var total2, events2 int
	_ = d.QueryRow(`SELECT COUNT(*) FROM unified_sessions`).Scan(&total2)
	_ = d.QueryRow(`SELECT COUNT(*) FROM unified_events`).Scan(&events2)
	if total2 != total || events2 != events {
		t.Fatalf("resync changed counts: %d/%d -> %d/%d", total, events, total2, events2)
	}
}
