package dsh

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/klauspost/compress/zstd"

	"agent-context-insights/internal/adapters/common"
	"agent-context-insights/internal/pricing"
	"agent-context-insights/internal/testutil"
)

// zstdJSONL compresses the given JSONL lines (one object per line) into a
// synthetic session.v4.jsonl.zstd fixture matching the deepseek-harness format.
func zstdJSONL(t *testing.T, lines ...string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w, err := zstd.NewWriter(&buf)
	if err != nil {
		t.Fatalf("zstd writer: %v", err)
	}
	for _, l := range lines {
		if _, err := w.Write([]byte(l + "\n")); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	return buf.Bytes()
}

const t0 = 1700000000000 // ms epoch for the fixture's createdAt

// dshFixture builds a root directory containing one session file with a bash
// tool call and token usage. Returns the root path and the workspace path.
func dshFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	lines := []string{
		`{"type":"session","version":4,"id":"session-11111111-2222-4333-8444-555555555555","createdAt":` + fic(t0) + `,"cwd":"/work/dsh-proj","isSeeded":false,"delegationDepth":0,"agentPreset":"standard"}`,
		`{"type":"model/selection","seq":0,"time":` + fic(t0+1) + `,"data":{"provider":"aigateway","model":"glm-test"}}`,
		`{"type":"turn/start","seq":1,"time":` + fic(t0+2) + `,"data":{"turn":1}}`,
		`{"type":"step/start","seq":2,"time":` + fic(t0+3) + `,"data":{"turn":1,"step":1}}`,
		`{"type":"user/message","seq":3,"time":` + fic(t0+4) + `,"data":{"content":[{"type":"text","text":"fix the bug"}],"role":"user","id":"u1"},"surfaceOp":"append"}`,
		`{"type":"request/header","seq":4,"time":` + fic(t0+5) + `,"data":{"header":{"config":{"provider":"aigateway","model":"glm-test"},"tools":[]}}}`,
		`{"type":"session/title","seq":5,"time":` + fic(t0+6) + `,"data":{"title":"fix the bug","source":{"kind":"fallback"}}}`,
		`{"type":"assistant/message","seq":6,"time":` + fic(t0+7) + `,"data":{"turn":1,"step":1,"usage":{"inputTokens":1000,"outputTokens":200,"totalTokens":1200,"cacheReadTokens":500},"message":{"role":"assistant","content":[{"type":"text","text":"ok, on it"}]},"stream":false}}`,
		`{"type":"tool/call","seq":7,"time":` + fic(t0+8) + `,"data":{"turn":1,"step":2,"callId":"call_1","name":"bash","arguments":"{\"command\":\"git status\",\"description\":\"check state\"}"}}`,
		`{"type":"tool/result","seq":8,"time":` + fic(t0+18) + `,"data":{"turn":1,"step":2,"message":{"role":"tool","toolCallId":"call_1","content":[{"type":"text","text":"clean"}],"isError":false,"id":"r1"},"meta":{"cwd":"/work/dsh-proj"}},"sourceEventSeqs":[7],"surfaceOp":"append"}`,
		`{"type":"step/end","seq":9,"time":` + fic(t0+19) + `,"data":{"turn":1,"step":2}}`,
		`{"type":"turn/end","seq":10,"time":` + fic(t0+20) + `,"data":{"turn":1,"reason":{"kind":"completed"}}}`,
	}
	pi := filepath.Join(root, "--work-dsh-proj--", "session-11111111-2222-4333-8444-555555555555", "session.v4.jsonl.zstd")
	if err := os.MkdirAll(filepath.Dir(pi), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(pi, zstdJSONL(t, lines...), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	return root
}

func fic(ms float64) string { return strconv.FormatInt(int64(ms), 10) }

func TestDshParseSessionAndSync(t *testing.T) {
	root := dshFixture(t)
	d := testutil.OpenDB(t)
	a := New()
	ctx := context.Background()

	res, err := a.Sync(ctx, d, pricing.DefaultPricing(), root)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if res.Sessions != 1 {
		t.Fatalf("sessions = %d, want 1 (%s)", res.Sessions, res.Detail)
	}
	if res.Events != 2 {
		t.Fatalf("events = %d, want 2 (1 tool_call + 1 tool_result)", res.Events)
	}

	s, found, err := d.GetSession("deepseek:session-11111111-2222-4333-8444-555555555555")
	if err != nil {
		t.Fatalf("get session: %v", err)
	}
	if !found {
		t.Fatalf("deepseek session not found")
	}
	if s.Harness != "deepseek" {
		t.Errorf("harness = %q, want deepseek", s.Harness)
	}
	if s.ProjectName != "dsh-proj" {
		t.Errorf("project = %q, want dsh-proj", s.ProjectName)
	}
	if s.Model != "glm-test" {
		t.Errorf("model = %q, want glm-test", s.Model)
	}
	if s.Title != "fix the bug" {
		t.Errorf("title = %q, want 'fix the bug'", s.Title)
	}
	if s.InputTokens != 1000 || s.OutputTokens != 200 || s.ReasoningTokens != 0 || s.CacheReadTokens != 500 {
		t.Errorf("tokens = %+v", s)
	}
	if s.TotalTokens != 1700 {
		t.Errorf("total = %d, want 1700", s.TotalTokens)
	}
	if s.TurnsCount != 1 || s.StepsCount != 1 {
		t.Errorf("turns/steps = %d/%d, want 1/1", s.TurnsCount, s.StepsCount)
	}

	// Verify normalized tool events with command heads + duration.
	evs, err := d.Query(`SELECT event_type, tool_name, command_head, duration_ms, occurred_at
		FROM unified_events WHERE session_id='deepseek:session-11111111-2222-4333-8444-555555555555' ORDER BY occurred_at`)
	if err != nil {
		t.Fatalf("query events: %v", err)
	}
	defer evs.Close()
	type ev struct {
		typ, tool, cmd string
		dur            int
	}
	var got []ev
	for evs.Next() {
		var e ev
		if err := evs.Scan(&e.typ, &e.tool, &e.cmd, &e.dur, new(any)); err != nil {
			t.Fatalf("scan: %v", err)
		}
		got = append(got, e)
	}
	if len(got) != 2 {
		t.Fatalf("events = %+v, want 2", got)
	}
	if got[0].typ != "tool_call" || got[0].tool != "bash" || got[0].cmd != "git" {
		t.Errorf("tool_call = %+v, want bash/git", got[0])
	}
	if got[1].typ != "tool_result" || got[1].tool != "bash" || got[1].dur != 10 {
		t.Errorf("tool_result = %+v, want bash result with 10ms", got[1])
	}

	// Re-sync must be idempotent (no duplicates).
	res2, err := a.Sync(ctx, d, pricing.DefaultPricing(), root)
	if err != nil {
		t.Fatalf("resync: %v", err)
	}
	if res2.Sessions != 1 || res2.Events != 2 {
		t.Errorf("resync = %+v, want 1 session/2 events", res2)
	}
	var n int
	if err := d.QueryRow(`SELECT COUNT(*) FROM unified_events WHERE session_id='deepseek:session-11111111-2222-4333-8444-555555555555'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("duplicate events after resync: %d", n)
	}
}

func TestDshNotFound(t *testing.T) {
	d := testutil.OpenDB(t)
	_, err := New().Sync(context.Background(), d, pricing.DefaultPricing(), filepath.Join(t.TempDir(), "missing"))
	if err != common.ErrNotFound {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}
