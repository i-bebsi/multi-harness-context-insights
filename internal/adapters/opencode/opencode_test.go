package opencode

import (
	"context"
	"path/filepath"
	"testing"

	"agent-context-insights/internal/pricing"
	"agent-context-insights/internal/testutil"
)

func TestOpenCodeAdapterSchemas(t *testing.T) {
	for _, mode := range []string{"v2", "mixed", "legacy"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			src := filepath.Join(dir, "opencode.db")
			testutil.OpenCodeFixture(t, src, mode)

			d := testutil.OpenDB(t)
			res, err := New().Sync(context.Background(), d, pricing.DefaultPricing(), src)
			if err != nil {
				t.Fatalf("sync: %v", err)
			}
			if res.Sessions != 1 {
				t.Fatalf("sessions = %d, want 1 (%s)", res.Sessions, res.Detail)
			}
			s, found, err := d.GetSession("opencode:oc-sess-1")
			if err != nil {
				t.Fatalf("get session: %v", err)
			}
			if !found {
				rows, qerr := d.Query(`SELECT id, harness, external_session_id, title FROM unified_sessions`)
				if qerr != nil {
					t.Logf("query sessions failed: %v", qerr)
				} else {
					for rows.Next() {
						var id, h, ext, title string
						_ = rows.Scan(&id, &h, &ext, &title)
						t.Logf("stored session: id=%q harness=%q ext=%q title=%q", id, h, ext, title)
					}
					rows.Close()
				}
				t.Fatalf("session not found")
			}
			if s.Title != "OpenCode fixture" {
				t.Errorf("title = %q", s.Title)
			}
			if s.ProjectName != "oc-project" {
				t.Errorf("project = %q", s.ProjectName)
			}
			if s.Model != "deepseek-v4.1-flash-free" {
				t.Errorf("model = %q", s.Model)
			}
			if s.InputTokens != 5000 || s.OutputTokens != 300 || s.ReasoningTokens != 10 ||
				s.CacheReadTokens != 4000 || s.CacheWriteTokens != 0 {
				t.Errorf("tokens = %+v", s)
			}
			if s.TotalTokens != 9310 {
				t.Errorf("total = %d, want 9310", s.TotalTokens)
			}
			if s.TurnsCount != 1 || s.StepsCount != 1 {
				t.Errorf("turns/steps = %d/%d, want 1/1", s.TurnsCount, s.StepsCount)
			}

			var toolName, cmd string
			var dur int
			err = d.QueryRow(`SELECT tool_name, command_head, duration_ms FROM unified_events
				WHERE session_id='opencode:oc-sess-1' AND event_type='tool_call'`).Scan(&toolName, &cmd, &dur)
			if err != nil {
				t.Fatalf("tool event: %v", err)
			}
			if toolName != "bash" || cmd != "npm" || dur != 250 {
				t.Errorf("tool event = %s/%s/%d, want bash/npm/250", toolName, cmd, dur)
			}
			if s.LastMessagePreview == "" {
				t.Errorf("expected preview from text part")
			}
		})
	}
}

func TestOpenCodeNotFound(t *testing.T) {
	d := testutil.OpenDB(t)
	_, err := New().Sync(context.Background(), d, pricing.DefaultPricing(), filepath.Join(t.TempDir(), "missing.db"))
	if err == nil {
		t.Fatalf("expected not-found error")
	}
}
