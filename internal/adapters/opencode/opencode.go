// Package opencode reads the OpenCode SQLite store (opencode.db) read-only.
// It supports the current schema (session/message/part) and the v2
// (session_v2/session_message) layout, with a legacy fallback.
package opencode

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"agent-context-insights/internal/adapters/common"
	"agent-context-insights/internal/adapters/normalize"
	"agent-context-insights/internal/db"
	"agent-context-insights/internal/model"
	"agent-context-insights/internal/paths"
	"agent-context-insights/internal/pricing"
)

// Adapter reads OpenCode sessions from opencode.db.
type Adapter struct{}

func New() *Adapter { return &Adapter{} }

func (a *Adapter) Name() string  { return "opencode" }
func (a *Adapter) Label() string { return "OpenCode" }

func (a *Adapter) Resolve(override string) []paths.Candidate {
	return paths.ResolveOpenCode(paths.DetectEnv(), override)
}

type messageRow struct {
	Role                                            string
	TS                                              float64
	HasTokens                                       bool
	Input, Output, Reasoning, CacheRead, CacheWrite int
}

func (a *Adapter) Sync(ctx context.Context, database *db.DB, p *pricing.Pricing, override string) (common.Result, error) {
	cands := a.Resolve(override)
	srcPath, found := paths.Primary(cands)
	if !found {
		return common.Result{}, common.ErrNotFound
	}
	conn, err := common.OpenReadOnly(srcPath)
	if err != nil {
		return common.Result{}, err
	}
	defer conn.Close()

	sessionTable := "session"
	if ok, err := common.TableExists(conn, "session_v2"); err != nil {
		return common.Result{}, err
	} else if ok {
		sessionTable = "session_v2"
	}
	hasSessions, err := common.TableExists(conn, sessionTable)
	if err != nil {
		return common.Result{}, err
	}
	if !hasSessions {
		return common.Result{}, fmt.Errorf("OpenCode db has no %s table", sessionTable)
	}

	// Prefer v2 messages when populated, otherwise fall back to legacy message.
	messageTable := "message"
	if ok, err := common.TableExists(conn, "session_message"); err != nil {
		return common.Result{}, err
	} else if ok {
		var n int
		_ = conn.QueryRow(`SELECT COUNT(*) FROM session_message`).Scan(&n)
		if n > 0 {
			messageTable = "session_message"
		}
	}

	sessionList, err := queryRows(conn, `SELECT * FROM `+quoteIdent(sessionTable))
	if err != nil {
		return common.Result{}, err
	}
	projectWorktree := map[string]string{}
	if ok, _ := common.TableExists(conn, "project"); ok {
		if projRows, err := queryRows(conn, `SELECT * FROM project`); err == nil {
			for _, r := range projRows {
				if id := common.Str(r, "id"); id != "" {
					projectWorktree[id] = common.Str(r, "worktree")
				}
			}
		}
	}

	// Tool calls and text previews live in parts (both schemas share the shape).
	msgTokens := map[string][]messageRow{}
	toolEvents := map[string][]model.Event{}
	previews := map[string]string{}
	userCounts := map[string]int{}
	assistantCounts := map[string]int{}
	if ok, _ := common.TableExists(conn, messageTable); ok {
		msgList, err := queryRows(conn, `SELECT * FROM `+quoteIdent(messageTable))
		if err != nil {
			return common.Result{}, err
		}
		for _, r := range msgList {
			sid := common.Str(r, "session_id")
			if sid == "" {
				continue
			}
			var obj map[string]any
			if err := json.Unmarshal([]byte(common.Str(r, "data")), &obj); err != nil {
				continue
			}
			role, _ := obj["role"].(string)
			if role == "user" {
				userCounts[sid]++
			} else if role == "assistant" {
				assistantCounts[sid]++
			}
			tokens, _ := obj["tokens"].(map[string]any)
			if tokens == nil {
				continue
			}
			mr := messageRow{Role: role, TS: common.Seconds(r, "time_created"), HasTokens: true}
			mr.Input = jsonInt(tokens, "input")
			mr.Output = jsonInt(tokens, "output")
			mr.Reasoning = jsonInt(tokens, "reasoning")
			if cache, ok := tokens["cache"].(map[string]any); ok {
				mr.CacheRead = jsonInt(cache, "read")
				mr.CacheWrite = jsonInt(cache, "write")
			}
			msgTokens[sid] = append(msgTokens[sid], mr)
		}
	}

	// Tool calls and text previews live in parts (both schemas share the shape).
	if ok, _ := common.TableExists(conn, "part"); ok {
		partList, err := queryRows(conn, `SELECT * FROM part`)
		if err != nil {
			return common.Result{}, err
		}
		for _, r := range partList {
			sid := common.Str(r, "session_id")
			if sid == "" {
				continue
			}
			var obj struct {
				Type  string `json:"type"`
				Text  string `json:"text"`
				Tool  string `json:"tool"`
				State *struct {
					Input  map[string]any `json:"input"`
					Output string         `json:"output"`
					Time   *struct {
						Start int64 `json:"start"`
						End   int64 `json:"end"`
					} `json:"time"`
				} `json:"state"`
			}
			if err := json.Unmarshal([]byte(common.Str(r, "data")), &obj); err != nil {
				continue
			}
			if obj.Type == "text" && strings.TrimSpace(obj.Text) != "" {
				if _, exists := previews[sid]; !exists {
					previews[sid] = truncateText(obj.Text, 400)
				}
				continue
			}
			if obj.Type != "tool" && obj.Type != "tool-invocation" {
				continue
			}
			name := obj.Tool
			if name == "" {
				continue
			}
			normalized := normalize.NormalizeTool(name)
			ev := model.Event{
				SessionID:  "opencode:" + sid,
				Harness:    "opencode",
				EventType:  "tool_call",
				ToolName:   normalized,
				OccurredAt: common.Seconds(r, "time_created"),
				ExternalID: "part:" + common.Str(r, "id"),
			}
			if obj.State != nil {
				ev.CommandHead = normalize.CommandHeadFromInput(obj.State.Input)
				if obj.State.Time != nil && obj.State.Time.End > obj.State.Time.Start {
					ev.DurationMS = int(obj.State.Time.End - obj.State.Time.Start)
				}
			}
			toolEvents[sid] = append(toolEvents[sid], ev)
		}
	}

	keep := make(map[string]bool, len(sessionList))
	totalEvents := 0
	for _, sr := range sessionList {
		if err := ctx.Err(); err != nil {
			return common.Result{}, err
		}
		sid := common.Str(sr, "id")
		if sid == "" {
			continue
		}
		keep[sid] = true

		input := common.Int(sr, "tokens_input")
		output := common.Int(sr, "tokens_output")
		reasoning := common.Int(sr, "tokens_reasoning")
		cacheRead := common.Int(sr, "tokens_cache_read")
		cacheWrite := common.Int(sr, "tokens_cache_write")
		if input == 0 && output == 0 && reasoning == 0 && cacheRead == 0 && cacheWrite == 0 {
			for _, m := range msgTokens[sid] {
				input += m.Input
				output += m.Output
				reasoning += m.Reasoning
				cacheRead += m.CacheRead
				cacheWrite += m.CacheWrite
			}
		}

		project := ""
		if d := common.Str(sr, "directory"); d != "" {
			project = filepath.Base(strings.TrimSuffix(d, string(filepath.Separator)))
		}
		if project == "" || project == "." {
			if wt := projectWorktree[common.Str(sr, "project_id")]; wt != "" {
				project = filepath.Base(strings.TrimSuffix(wt, string(filepath.Separator)))
			}
		}

		title := common.Str(sr, "title")
		if title == "" {
			title = sid
			if len(title) > 80 {
				title = title[:80]
			}
		}
		modelID := parseModelJSON(common.Str(sr, "model"))

		started := common.Seconds(sr, "time_created")
		updated := common.Seconds(sr, "time_updated")
		if updated == 0 {
			updated = started
		}

		turns := userCounts[sid]
		steps := assistantCounts[sid]
		if steps == 0 {
			steps = turns
		}

		cost, source := 0.0, "estimated"
		if c := common.Float(sr, "cost"); c != 0 {
			cost, source = c, "harness"
		} else if c, _ := p.Cost(modelID, input, output, reasoning, cacheRead, cacheWrite); c != 0 {
			cost, source = c, "estimated"
		}

		preview := previews[sid]
		s := model.Session{
			ID:                 "opencode:" + sid,
			Harness:            "opencode",
			ExternalSessionID:  sid,
			ProjectName:        project,
			Title:              title,
			Model:              modelID,
			StartedAt:          started,
			UpdatedAt:          updated,
			TurnsCount:         turns,
			StepsCount:         steps,
			InputTokens:        input,
			OutputTokens:       output,
			ReasoningTokens:    reasoning,
			CacheReadTokens:    cacheRead,
			CacheWriteTokens:   cacheWrite,
			TotalTokens:        input + output + reasoning + cacheRead + cacheWrite,
			EstCostUSD:         cost,
			CostSource:         source,
			LastMessagePreview: preview,
		}
		events := toolEvents[sid]
		sort.SliceStable(events, func(i, j int) bool { return events[i].OccurredAt < events[j].OccurredAt })
		if err := database.UpsertSession(s); err != nil {
			return common.Result{}, err
		}
		if err := database.ReplaceSessionEvents(s.ID, events); err != nil {
			return common.Result{}, err
		}
		totalEvents += len(events)
	}
	if err := database.DeleteSessionsNotInHarness("opencode", keep); err != nil {
		return common.Result{}, err
	}
	if err := database.RebuildDailyRollups(); err != nil {
		return common.Result{}, err
	}
	return common.Result{
		Files:    1,
		Sessions: len(sessionList),
		Events:   totalEvents,
		Detail:   fmt.Sprintf("%d sessions, %d tool calls", len(sessionList), totalEvents),
	}, nil
}

func queryRows(conn *sql.DB, query string) ([]common.Row, error) {
	rows, err := conn.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return common.ReadRows(rows)
}

func quoteIdent(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

func jsonInt(m map[string]any, key string) int {
	switch v := m[key].(type) {
	case float64:
		return int(v)
	case json.Number:
		n, _ := v.Int64()
		return int(n)
	case string:
		var n int
		_, _ = fmt.Sscanf(v, "%d", &n)
		return n
	}
	return 0
}

func truncateText(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) <= max {
		return s
	}
	return s[:max] + "…"
}

func parseModelJSON(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(raw), &obj); err != nil {
		return raw
	}
	for _, k := range []string{"id", "modelID", "model"} {
		if v, ok := obj[k].(string); ok && v != "" {
			return v
		}
	}
	return raw
}
