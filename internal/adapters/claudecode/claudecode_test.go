package claudecode

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"agent-context-insights/internal/db"
	"agent-context-insights/internal/adapters/normalize"
	"agent-context-insights/internal/pricing"
	"agent-context-insights/internal/testutil"
)

var t0 = "2026-01-01T00:00:00Z"
var t1 = "2026-01-01T00:00:10Z"
var t2 = "2026-01-01T00:00:11Z"
var t3 = "2026-01-01T00:00:20Z"

func initialLines() []testutil.ClaudeLine {
	return testutil.ClaudeInitialFixture()
}

func appendLines() []testutil.ClaudeLine {
	base := initialLines()
	return append(base,
		testutil.ClaudeLine{Type: "user", SessionID: "sess-1", CWD: "/work/claude-project", Timestamp: "2026-01-01T00:01:00Z",
			Message: testutil.ClaudeText("run the tests")},
		testutil.ClaudeLine{Type: "assistant", SessionID: "sess-1", CWD: "/work/claude-project", Timestamp: "2026-01-01T00:01:10Z",
			Message: testutil.ClaudeAssistant([]any{
				testutil.ClaudeToolUse("tool_2", "Bash", map[string]any{"command": "pytest -q"}),
			}, map[string]any{
				"input_tokens": 1300, "output_tokens": 100,
				"cache_read_input_tokens": 5300,
			})},
		testutil.ClaudeLine{Type: "user", SessionID: "sess-1", CWD: "/work/claude-project", Timestamp: "2026-01-01T00:01:11Z",
			Message: map[string]any{"role": "user", "content": []any{
				testutil.ClaudeToolResult("tool_2", "passed"),
			}}},
	)
}

func TestClaudeIncrementalAndTruncate(t *testing.T) {
	dir := t.TempDir()
	proj := filepath.Join(dir, "projects", "-work-claude-project")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(proj, "sess-1.jsonl")
	testutil.WriteClaudeLines(t, src, initialLines()...)

	d := testutil.OpenDB(t)
	a := New()
	ctx := context.Background()

	res, err := a.Sync(ctx, d, pricing.DefaultPricing(), dir)
	if err != nil {
		t.Fatalf("initial sync: %v", err)
	}
	if res.Sessions != 1 || res.Events != 2 {
		t.Fatalf("initial = %+v, want 1 session/2 events", res)
	}
	assertClaudeSession(t, d, 2200, 350, 10200, 100, 1, 2, "done", 2)

	// Append a new turn and sync: totals must grow, events must not duplicate.
	testutil.WriteClaudeLines(t, src, appendLines()...)
	res2, err := a.Sync(ctx, d, pricing.DefaultPricing(), dir)
	if err != nil {
		t.Fatalf("append sync: %v", err)
	}
	if res2.Events != 2 {
		t.Fatalf("appended new events = %d, want 2", res2.Events)
	}
	var totalEvents int
	if err := d.QueryRow(`SELECT COUNT(*) FROM unified_events WHERE session_id='claude-code:sess-1'`).Scan(&totalEvents); err != nil {
		t.Fatal(err)
	}
	if totalEvents != 4 {
		t.Fatalf("appended total events = %d, want 4", totalEvents)
	}
	assertClaudeSession(t, d, 3500, 450, 15500, 100, 2, 3, "passed", 4)

	// A no-op sync must not duplicate anything.
	if _, err := a.Sync(ctx, d, pricing.DefaultPricing(), dir); err != nil {
		t.Fatalf("no-op sync: %v", err)
	}
	var noopEvents int
	if err := d.QueryRow(`SELECT COUNT(*) FROM unified_events WHERE session_id='claude-code:sess-1'`).Scan(&noopEvents); err != nil {
		t.Fatal(err)
	}
	if noopEvents != 4 {
		t.Fatalf("no-op events = %d, want 4", noopEvents)
	}
	assertClaudeSession(t, d, 3500, 450, 15500, 100, 2, 3, "passed", 4)

	// Incomplete trailing line must be ignored.
	f, err := os.OpenFile(src, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(`{"type":"assistant","message":`); err != nil {
		f.Close()
		t.Fatal(err)
	}
	f.Close()
	res4, err := a.Sync(ctx, d, pricing.DefaultPricing(), dir)
	if err != nil {
		t.Fatalf("partial sync: %v", err)
	}
	if res4.Events != 0 {
		t.Fatalf("partial line produced %d new events, want 0", res4.Events)
	}
	var partialEvents int
	if err := d.QueryRow(`SELECT COUNT(*) FROM unified_events WHERE session_id='claude-code:sess-1'`).Scan(&partialEvents); err != nil {
		t.Fatal(err)
	}
	if partialEvents != 4 {
		t.Fatalf("partial sync changed events: %d", partialEvents)
	}
	assertClaudeSession(t, d, 3500, 450, 15500, 100, 2, 3, "passed", 4)

	// Truncation must remove stale events/totals and re-read the remaining file.
	testutil.WriteClaudeLines(t, src, initialLines()...)
	res5, err := a.Sync(ctx, d, pricing.DefaultPricing(), dir)
	if err != nil {
		t.Fatalf("truncate sync: %v", err)
	}
	if res5.Events != 2 {
		t.Fatalf("truncated events = %d, want 2", res5.Events)
	}
	assertClaudeSession(t, d, 2200, 350, 10200, 100, 1, 2, "done", 2)

	var cmd string
	if err := d.QueryRow(`SELECT command_head FROM unified_events WHERE session_id='claude-code:sess-1' AND command_head='pytest'`).Scan(&cmd); err == nil {
		t.Fatalf("stale pytest event survived truncation")
	}
}

func assertClaudeSession(t *testing.T, d *db.DB, input, output, cacheRead, cacheWrite, turns, steps int, preview string, events int) {
	t.Helper()
	s, found, err := d.GetSession("claude-code:sess-1")
	if err != nil {
		t.Fatalf("get claude session: %v", err)
	}
	if !found {
		t.Fatalf("claude session not found")
	}
	if s.InputTokens != input || s.OutputTokens != output || s.CacheReadTokens != cacheRead ||
		s.CacheWriteTokens != cacheWrite || s.TurnsCount != turns || s.StepsCount != steps {
		t.Errorf("tokens/turns/steps = in=%d out=%d cr=%d cw=%d turns=%d steps=%d, want %d/%d/%d/%d/%d/%d",
			s.InputTokens, s.OutputTokens, s.CacheReadTokens, s.CacheWriteTokens,
			s.TurnsCount, s.StepsCount, input, output, cacheRead, cacheWrite, turns, steps)
	}
	if s.LastMessagePreview != preview {
		t.Errorf("preview = %q, want %q", s.LastMessagePreview, preview)
	}
	var gotEvents int
	if err := d.QueryRow(`SELECT COUNT(*) FROM unified_events WHERE session_id='claude-code:sess-1'`).Scan(&gotEvents); err != nil {
		t.Fatal(err)
	}
	if gotEvents != events {
		t.Errorf("events = %d, want %d", gotEvents, events)
	}
}

func TestClaudeNotFound(t *testing.T) {
	d := testutil.OpenDB(t)
	_, err := New().Sync(context.Background(), d, pricing.DefaultPricing(), filepath.Join(t.TempDir(), "missing-projects"))
	if err == nil {
		t.Fatalf("expected not-found error")
	}
}

func TestCommandHeadAndToolNormalization(t *testing.T) {
	tests := map[string]string{
		"git status --short":           "git",
		"sudo -E python3 - <<'EOF'":    "python3",
		"/usr/bin/env node app.js":     "node",
		"FOO=1 BAR=2 ls -la":           "ls",
		"  grep -r foo .   ":           "grep",
	}
	for in, want := range tests {
		if got := normalize.CommandHead(in); got != want {
			t.Errorf("CommandHead(%q) = %q, want %q", in, got, want)
		}
	}
	if normalize.NormalizeTool("Read") != "read" {
		t.Errorf("NormalizeTool(Read) = %q, want read", normalize.NormalizeTool("Read"))
	}
}

func TestClaudeSkillEventCarriesSkillName(t *testing.T) {
	dir := t.TempDir()
	proj := filepath.Join(dir, "projects", "-work-skill-project")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(proj, "sess-skill.jsonl")
	testutil.WriteClaudeLines(t, src,
		testutil.ClaudeLine{Type: "user", SessionID: "sess-skill", CWD: "/work/skill-project", Timestamp: "2026-01-01T00:00:00Z",
			Message: testutil.ClaudeText("load the skill")},
		testutil.ClaudeLine{Type: "assistant", SessionID: "sess-skill", CWD: "/work/skill-project", Timestamp: "2026-01-01T00:00:10Z",
			Message: testutil.ClaudeAssistant([]any{
				testutil.ClaudeToolUse("tool_s1", "Skill", map[string]any{"skill": "ego-browser"}),
			}, nil)},
	)

	d := testutil.OpenDB(t)
	a := New()
	if _, err := a.Sync(context.Background(), d, pricing.DefaultPricing(), dir); err != nil {
		t.Fatalf("sync: %v", err)
	}
	var name, head string
	err := d.QueryRow(`SELECT tool_name, command_head FROM unified_events
		WHERE session_id='claude-code:sess-skill' AND event_type='tool_call'`).Scan(&name, &head)
	if err != nil {
		t.Fatalf("query event: %v", err)
	}
	if name != "skill" {
		t.Errorf("tool_name = %q, want skill", name)
	}
	if head != "ego-browser" {
		t.Errorf("command_head = %q, want ego-browser", head)
	}
}