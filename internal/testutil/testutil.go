// Package testutil builds synthetic harness fixtures for adapter and API tests.
// It never touches real user data.
package testutil

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"agent-context-insights/internal/config"
	"agent-context-insights/internal/db"

	_ "modernc.org/sqlite"
)

const BaseTS float64 = 1700000000 // 2023-11-14T22:13:20Z

// OpenDB creates a temporary insights database with the full schema.
func OpenDB(t *testing.T) *db.DB {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "insights.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func WriteFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func JSONString(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(b)
}

// HermesFixture creates a state.db with the real-ish schema and two sessions.
func HermesFixture(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	conn, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open fixture: %v", err)
	}
	defer conn.Close()
	stmts := []string{
		`CREATE TABLE sessions (
			id TEXT PRIMARY KEY, source TEXT, user_id TEXT, session_key TEXT, chat_id TEXT,
			chat_type TEXT, thread_id TEXT, display_name TEXT, origin_json TEXT,
			model TEXT, model_config TEXT, system_prompt TEXT, parent_session_id TEXT,
			started_at REAL, ended_at REAL, end_reason TEXT, message_count INTEGER,
			tool_call_count INTEGER, input_tokens INTEGER, output_tokens INTEGER,
			cache_read_tokens INTEGER, cache_write_tokens INTEGER, reasoning_tokens INTEGER,
			cwd TEXT, git_branch TEXT, estimated_cost_usd REAL, actual_cost_usd REAL,
			cost_status TEXT, cost_source TEXT, title TEXT, title_source TEXT,
			last_activity_at REAL, archived INTEGER, pinned INTEGER, hidden INTEGER,
			tool_names TEXT, project_id TEXT
		)`,
		`CREATE TABLE messages (
			id INTEGER PRIMARY KEY, session_id TEXT, role TEXT, content TEXT,
			tool_call_id TEXT, tool_calls TEXT, tool_name TEXT, timestamp REAL,
			token_count INTEGER, finish_reason TEXT, active INTEGER, compacted INTEGER
		)`,
	}
	for _, s := range stmts {
		if _, err := conn.Exec(s); err != nil {
			t.Fatalf("create schema: %v", err)
		}
	}
	sessions := []struct {
		id, title, model, cwd   string
		started, last           float64
		msgCount, toolCount     int
		in, out, reason, cr, cw int
		actualCost              float64
	}{
		{"sess-a", "Fixture bash session", "test-model", "/work/project-alpha", BaseTS, BaseTS + 120, 4, 2, 1000, 200, 50, 8000, 0, 0.42},
		{"sess-b", "Simple chat", "test-model", "/work/project-beta", BaseTS + 1000, BaseTS + 1100, 2, 0, 100, 50, 0, 0, 0, 0},
	}
	for _, s := range sessions {
		_, err := conn.Exec(`INSERT INTO sessions(id,title,model,started_at,ended_at,last_activity_at,message_count,tool_call_count,
			input_tokens,output_tokens,cache_read_tokens,cache_write_tokens,reasoning_tokens,cwd,actual_cost_usd,cost_source)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			s.id, s.title, s.model, s.started, s.last, s.last, s.msgCount, s.toolCount,
			s.in, s.out, s.cr, s.cw, s.reason, s.cwd, s.actualCost, "provider")
		if err != nil {
			t.Fatalf("insert session: %v", err)
		}
	}
	msgs := []struct {
		id      int
		sid     string
		role    string
		content string
		toolID  string
		calls   string
		tool    string
		ts      float64
	}{
		{1, "sess-a", "user", "fix the bug", "", "", "", BaseTS},
		{2, "sess-a", "assistant", "", "", `[{"id":"call_1","type":"function","function":{"name":"terminal","arguments":"{\"command\":\"git status\"}"}}]`, "", BaseTS + 10},
		{3, "sess-a", "tool", "clean", "call_1", "", "terminal", BaseTS + 11},
		{4, "sess-a", "assistant", "done", "", "", "", BaseTS + 120},
		{5, "sess-b", "user", "hi", "", "", "", BaseTS + 1000},
		{6, "sess-b", "assistant", "hello", "", "", "", BaseTS + 1050},
	}
	for _, m := range msgs {
		if _, err := conn.Exec(`INSERT INTO messages(id,session_id,role,content,tool_call_id,tool_calls,tool_name,timestamp)
			VALUES (?,?,?,?,?,?,?,?)`, m.id, m.sid, m.role, m.content, m.toolID, m.calls, m.tool, m.ts); err != nil {
			t.Fatalf("insert message: %v", err)
		}
	}
}

// OpenCodeFixture creates an opencode.db in the requested mode:
// "mixed" (legacy message table populated, v2 table empty), "v2", or "legacy".
func OpenCodeFixture(t *testing.T, path, mode string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	conn, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open fixture: %v", err)
	}
	defer conn.Close()
	stmts := []string{
		`CREATE TABLE project (id TEXT PRIMARY KEY, worktree TEXT NOT NULL)`,
		`CREATE TABLE session (
			id TEXT PRIMARY KEY, project_id TEXT NOT NULL, directory TEXT NOT NULL,
			title TEXT NOT NULL, model TEXT, time_created INTEGER NOT NULL,
			time_updated INTEGER NOT NULL, cost REAL DEFAULT 0,
			tokens_input INTEGER DEFAULT 0, tokens_output INTEGER DEFAULT 0,
			tokens_reasoning INTEGER DEFAULT 0, tokens_cache_read INTEGER DEFAULT 0,
			tokens_cache_write INTEGER DEFAULT 0
		)`,
		`CREATE TABLE message (id TEXT PRIMARY KEY, session_id TEXT NOT NULL, time_created INTEGER NOT NULL, data TEXT NOT NULL)`,
		`CREATE TABLE part (id TEXT PRIMARY KEY, message_id TEXT NOT NULL, session_id TEXT NOT NULL, time_created INTEGER NOT NULL, data TEXT NOT NULL)`,
	}
	if mode != "legacy" {
		stmts = append(stmts, `CREATE TABLE session_message (id TEXT PRIMARY KEY, session_id TEXT NOT NULL, type TEXT NOT NULL,
			seq INTEGER NOT NULL, time_created INTEGER NOT NULL, time_updated INTEGER NOT NULL, data TEXT NOT NULL)`)
	}
	for _, s := range stmts {
		if _, err := conn.Exec(s); err != nil {
			t.Fatalf("create schema: %v", err)
		}
	}
	if _, err := conn.Exec(`INSERT INTO project(id,worktree) VALUES ('proj-1','/work/oc-project')`); err != nil {
		t.Fatalf("insert project: %v", err)
	}
	modelJSON := `{"id":"deepseek-v4.1-flash-free","providerID":"opencode"}`
	if _, err := conn.Exec(`INSERT INTO session(id,project_id,directory,title,model,time_created,time_updated,tokens_input,tokens_output,tokens_reasoning,tokens_cache_read,tokens_cache_write)
		VALUES ('oc-sess-1','proj-1','/work/oc-project','OpenCode fixture',?,?,?,5000,300,10,4000,0)`,
		modelJSON, int64(BaseTS*1000), int64((BaseTS+60)*1000)); err != nil {
		t.Fatalf("insert session: %v", err)
	}
	userData := fmt.Sprintf(`{"role":"user","time":{"created":%d}}`, int64(BaseTS*1000))
	asstData := fmt.Sprintf(`{"role":"assistant","tokens":{"total":9310,"input":5000,"output":300,"reasoning":10,"cache":{"write":0,"read":4000}},"time":{"created":%d,"completed":%d}}`,
		int64(BaseTS*1000)+1000, int64((BaseTS+60)*1000))
	if _, err := conn.Exec(`INSERT INTO message(id,session_id,time_created,data) VALUES ('msg-user','oc-sess-1',?,?)`,
		int64(BaseTS*1000), userData); err != nil {
		t.Fatalf("insert message: %v", err)
	}
	if _, err := conn.Exec(`INSERT INTO message(id,session_id,time_created,data) VALUES ('msg-asst','oc-sess-1',?,?)`,
		int64(BaseTS*1000)+1000, asstData); err != nil {
		t.Fatalf("insert message: %v", err)
	}
	if mode == "v2" {
		if _, err := conn.Exec(`INSERT INTO session_message(id,session_id,type,seq,time_created,time_updated,data)
			VALUES ('msg-user','oc-sess-1','user',1,?,?,'`+userData+`'),
			       ('msg-asst','oc-sess-1','assistant',2,?,?,'`+asstData+`')`,
			int64(BaseTS*1000), int64(BaseTS*1000), int64(BaseTS*1000)+1000, int64(BaseTS*1000)+1000); err != nil {
			t.Fatalf("insert v2 messages: %v", err)
		}
		if err := clearTable(t, conn, "message"); err != nil {
			t.Fatalf("clear legacy messages: %v", err)
		}
	} else if mode == "mixed" {
		if _, err := conn.Exec(`DELETE FROM session_message`); err != nil {
			t.Fatalf("clear v2 messages: %v", err)
		}
	}
	partData := fmt.Sprintf(`{"type":"tool","tool":"bash","state":{"input":{"command":"npm test"},"output":"ok","time":{"start":%d,"end":%d}}}`,
		int64(BaseTS*1000)+1500, int64(BaseTS*1000)+1750)
	if _, err := conn.Exec(`INSERT INTO part(id,message_id,session_id,time_created,data) VALUES ('part-tool','msg-asst','oc-sess-1',?,?)`,
		int64(BaseTS*1000)+1500, partData); err != nil {
		t.Fatalf("insert part: %v", err)
	}
	textData := fmt.Sprintf(`{"type":"text","text":"Running tests..."}`)
	if _, err := conn.Exec(`INSERT INTO part(id,message_id,session_id,time_created,data) VALUES ('part-text','msg-asst','oc-sess-1',?,?)`,
		int64(BaseTS*1000)+1200, textData); err != nil {
		t.Fatalf("insert text part: %v", err)
	}
}

func clearTable(t *testing.T, conn *sql.DB, table string) error {
	_, err := conn.Exec(`DELETE FROM ` + table)
	return err
}

// ClaudeLine builds one JSONL record.
type ClaudeLine struct {
	Type      string
	SessionID string
	CWD       string
	Timestamp string
	Message   map[string]any
}

func (l ClaudeLine) Bytes(t *testing.T) []byte {
	t.Helper()
	obj := map[string]any{
		"type":      l.Type,
		"sessionId": l.SessionID,
		"cwd":       l.CWD,
		"timestamp": l.Timestamp,
	}
	if l.Message != nil {
		obj["message"] = l.Message
	}
	b, err := json.Marshal(obj)
	if err != nil {
		t.Fatalf("marshal claude line: %v", err)
	}
	return b
}

func WriteClaudeLines(t *testing.T, path string, lines ...ClaudeLine) {
	t.Helper()
	var b []byte
	for _, l := range lines {
		b = append(b, l.Bytes(t)...)
		b = append(b, '\n')
	}
	WriteFile(t, path, string(b))
}

func ClaudeText(text string) map[string]any {
	return map[string]any{"role": "user", "content": text}
}

func ClaudeAssistant(content []any, usage map[string]any) map[string]any {
	msg := map[string]any{"role": "assistant", "content": content}
	if usage != nil {
		msg["usage"] = usage
	}
	return msg
}

func ClaudeToolUse(id, name string, input map[string]any) map[string]any {
	return map[string]any{"type": "tool_use", "id": id, "name": name, "input": input}
}

func ClaudeToolResult(id, content string) map[string]any {
	return map[string]any{"type": "tool_result", "tool_use_id": id, "content": content}
}

func ClaudeTextBlock(text string) map[string]any {
	return map[string]any{"type": "text", "text": text}
}

// ClaudeInitialFixture returns the four-line seed used by Claude adapter tests.
func ClaudeInitialFixture() []ClaudeLine {
	return []ClaudeLine{
		{Type: "user", SessionID: "sess-1", CWD: "/work/claude-project", Timestamp: "2026-01-01T00:00:00Z",
			Message: ClaudeText("fix the flaky test")},
		{Type: "assistant", SessionID: "sess-1", CWD: "/work/claude-project", Timestamp: "2026-01-01T00:00:10Z",
			Message: ClaudeAssistant([]any{
				ClaudeThinkingBlock("let me inspect"),
				ClaudeTextBlock("Let me check the git state"),
				ClaudeToolUse("tool_1", "Bash", map[string]any{"command": "git status --short"}),
			}, map[string]any{
				"input_tokens": 1000, "output_tokens": 200,
				"cache_creation_input_tokens": 100, "cache_read_input_tokens": 5000,
			})},
		{Type: "user", SessionID: "sess-1", CWD: "/work/claude-project", Timestamp: "2026-01-01T00:00:11Z",
			Message: map[string]any{"role": "user", "content": []any{ClaudeToolResult("tool_1", "clean")}}},
		{Type: "assistant", SessionID: "sess-1", CWD: "/work/claude-project", Timestamp: "2026-01-01T00:00:20Z",
			Message: ClaudeAssistant([]any{ClaudeTextBlock("done")}, map[string]any{
				"input_tokens": 1200, "output_tokens": 150, "cache_read_input_tokens": 5200,
			})},
	}
}

func ClaudeThinkingBlock(text string) map[string]any {
	return map[string]any{"type": "thinking", "thinking": text}
}

func ConfigWith(hermes, opencode, claude string) *config.Config {
	c := config.Default()
	set := func(s *config.Source, p string) {
		s.Path = p
		b := true
		s.Enabled = &b
	}
	set(&c.Hermes, hermes)
	set(&c.OpenCode, opencode)
	set(&c.Claude, claude)
	// Point DeepSeek at a path that never exists so SyncAll stays hermetic in
	// tests (an empty path would resolve to the real ~/.dsh/sessions).
	set(&c.DeepSeek, filepath.Join(filepath.Dir(hermes), "dsh-missing"))
	c.DebounceMS = 100
	return c
}

func MustWriteJSONL(t *testing.T, path string, lines ...ClaudeLine) {
	t.Helper()
	WriteClaudeLines(t, path, lines...)
}
