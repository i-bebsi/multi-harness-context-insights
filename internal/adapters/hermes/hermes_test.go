package hermes

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"agent-context-insights/internal/adapters/common"
	"agent-context-insights/internal/model"
	"agent-context-insights/internal/pricing"
	"agent-context-insights/internal/testutil"
)

func TestHermesSkillEventCarriesSkillName(t *testing.T) {
	msgs := []message{
		{ID: "1", SessionID: "sess-a", Role: "assistant", Timestamp: 100,
			ToolCalls: []common.ToolCall{
				{ID: "c1", Name: "skill_view", Arguments: map[string]any{"name": "hermes-agent"}},
			}},
		{ID: "2", SessionID: "sess-a", Role: "tool", ToolName: "skill_view", ToolCallID: "c1", Timestamp: 101},
	}
	events := buildHermesEvents("sess-a", msgs, 0, 110)
	var call *model.Event
	for i := range events {
		if events[i].EventType == "tool_call" && events[i].ExternalID == "msg:1:call:c1" {
			call = &events[i]
		}
	}
	if call == nil {
		t.Fatalf("skill tool_call event not found in %+v", events)
	}
	if call.ToolName != "skill" {
		t.Errorf("ToolName = %q, want skill", call.ToolName)
	}
	if call.CommandHead != "hermes-agent" {
		t.Errorf("CommandHead = %q, want hermes-agent", call.CommandHead)
	}
}

func TestHermesAdapterReadWriteAndIncremental(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "state.db")
	testutil.HermesFixture(t, src)

	before := fileHash(t, src)
	d := testutil.OpenDB(t)
	a := New()
	ctx := context.Background()

	res, err := a.Sync(ctx, d, pricing.DefaultPricing(), src)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if res.Sessions != 2 {
		t.Fatalf("sessions = %d, want 2 (%s)", res.Sessions, res.Detail)
	}
	if res.Events < 2 {
		t.Fatalf("events = %d, want 2", res.Events)
	}
	if after := fileHash(t, src); after != before {
		t.Fatalf("source database was modified:\nbefore %s\nafter  %s", before, after)
	}

	s, found, err := d.GetSession("hermes:sess-a")
	var cnt int
	_ = d.QueryRow(`SELECT COUNT(*) FROM unified_sessions`).Scan(&cnt)
	t.Logf("res=%+v unified_count=%d", res, cnt)
	if err != nil {
		t.Fatalf("get sess-a: %v", err)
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
		t.Fatalf("sess-a not found")
	}
	if s.Title != "Fixture bash session" {
		t.Errorf("title = %q", s.Title)
	}
	if s.ProjectName != "project-alpha" {
		t.Errorf("project = %q", s.ProjectName)
	}
	if s.InputTokens != 1000 || s.OutputTokens != 200 || s.ReasoningTokens != 50 || s.CacheReadTokens != 8000 {
		t.Errorf("tokens = %+v", s)
	}
	if s.TotalTokens != 9250 {
		t.Errorf("total = %d, want 9250", s.TotalTokens)
	}
	if s.EstCostUSD != 0.42 || s.CostSource != "harness" {
		t.Errorf("cost = %v/%s, want harness 0.42", s.EstCostUSD, s.CostSource)
	}
	if s.TurnsCount != 1 || s.StepsCount != 2 {
		t.Errorf("turns/steps = %d/%d, want 1/2", s.TurnsCount, s.StepsCount)
	}
	if s.LastMessagePreview != "done" {
		t.Errorf("preview = %q, want done", s.LastMessagePreview)
	}

	sb, foundB, err := d.GetSession("hermes:sess-b")
	if err != nil {
		t.Fatalf("get sess-b: %v", err)
	}
	if !foundB {
		t.Fatalf("sess-b not found")
	}
	if sb.Title != "Simple chat" || sb.TotalTokens != 150 || sb.ProjectName != "project-beta" {
		t.Errorf("sess-b = %+v", sb)
	}

	// Tool calls and results must be normalized and command heads extracted.
	events, err := d.Query(`SELECT event_type, tool_name, command_head, duration_ms FROM unified_events
		WHERE session_id='hermes:sess-a' ORDER BY occurred_at`)
	if err != nil {
		t.Fatalf("query events: %v", err)
	}
	defer events.Close()
	type ev struct {
		typ, tool, cmd string
		dur            int
	}
	var got []ev
	for events.Next() {
		var e ev
		if err := events.Scan(&e.typ, &e.tool, &e.cmd, &e.dur); err != nil {
			t.Fatalf("scan event: %v", err)
		}
		got = append(got, e)
	}
	if len(got) != 2 {
		t.Fatalf("events = %+v, want 2", got)
	}
	if got[0].typ != "tool_call" || got[0].tool != "bash" || got[0].cmd != "git" {
		t.Errorf("first event = %+v, want bash/git tool_call", got[0])
	}
	if got[1].typ != "tool_result" || got[1].tool != "bash" || got[1].dur != 1000 {
		t.Errorf("second event = %+v, want bash result with 1000ms duration", got[1])
	}

	// Re-syncing must be idempotent (same counts, no duplicate events).
	res2, err := a.Sync(ctx, d, pricing.DefaultPricing(), src)
	if err != nil {
		t.Fatalf("resync: %v", err)
	}
	if res2.Sessions != 2 || res2.Events != res.Events {
		t.Errorf("resync = %+v, want %+v", res2, res)
	}
	var eventCount int
	if err := d.QueryRow(`SELECT COUNT(*) FROM unified_events WHERE session_id='hermes:sess-a'`).Scan(&eventCount); err != nil {
		t.Fatal(err)
	}
	if eventCount != 2 {
		t.Fatalf("duplicate events after resync: %d", eventCount)
	}

	// Stale sessions are removed when the source no longer reports them.
	srcDB, err := sql.Open("sqlite", src)
	if err != nil {
		t.Fatalf("open source: %v", err)
	}
	defer srcDB.Close()
	if _, err := srcDB.Exec(`DELETE FROM sessions WHERE id='sess-b'`); err != nil {
		t.Fatalf("delete source session: %v", err)
	}
	if _, err := srcDB.Exec(`DELETE FROM messages WHERE session_id='sess-b'`); err != nil {
		t.Fatalf("delete source messages: %v", err)
	}
	if _, err := a.Sync(ctx, d, pricing.DefaultPricing(), src); err != nil {
		t.Fatalf("sync after prune: %v", err)
	}
	if _, found, err := d.GetSession("hermes:sess-b"); err != nil {
		t.Fatalf("get stale sess-b: %v", err)
	} else if found {
		t.Fatalf("stale session still present")
	}
}

func TestHermesNotFound(t *testing.T) {
	d := testutil.OpenDB(t)
	_, err := New().Sync(context.Background(), d, pricing.DefaultPricing(), filepath.Join(t.TempDir(), "missing.db"))
	if err != common.ErrNotFound {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func fileHash(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
