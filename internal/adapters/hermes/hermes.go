// Package hermes reads ~/.hermes/state.db (and per-profile copies) in read-only
// mode. Schema is inspected defensively because Hermes adds/renames columns
// between releases.
package hermes

import (
	"context"
	"database/sql"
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

// Adapter reads Hermes Agent state.db.
type Adapter struct{}

func New() *Adapter { return &Adapter{} }

func (a *Adapter) Name() string  { return "hermes" }
func (a *Adapter) Label() string { return "Hermes Agent" }

func (a *Adapter) Resolve(override string) []paths.Candidate {
	return paths.ResolveHermes(paths.DetectEnv(), override)
}

type message struct {
	ID         string
	SessionID  string
	Role       string
	Content    string
	ToolName   string
	ToolCallID string
	Timestamp  float64
	ToolCalls  []common.ToolCall
	Order      int
}

type sessionData struct {
	row      common.Row
	messages []message
}

func queryRows(conn *sql.DB, query string) ([]common.Row, error) {
	rows, err := conn.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return common.ReadRows(rows)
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

	hasSessions, err := common.TableExists(conn, "sessions")
	if err != nil {
		return common.Result{}, err
	}
	if !hasSessions {
		return common.Result{}, fmt.Errorf("Hermes state.db has no sessions table")
	}
	hasMessages, err := common.TableExists(conn, "messages")
	if err != nil {
		return common.Result{}, err
	}

	sessionList, err := queryRows(conn, `SELECT * FROM sessions`)
	if err != nil {
		return common.Result{}, err
	}
	sessionRows := make(map[string]common.Row, len(sessionList))
	for _, r := range sessionList {
		if id := common.Str(r, "id"); id != "" {
			sessionRows[id] = r
		}
	}

	bySession := map[string]*sessionData{}
	if hasMessages {
		msgList, err := queryRows(conn, `SELECT * FROM messages`)
		if err != nil {
			return common.Result{}, err
		}
		for _, r := range msgList {
			sid := common.Str(r, "session_id")
			if sid == "" {
				continue
			}
			calls, _ := common.ParseToolCalls(common.Str(r, "tool_calls"))
			m := message{
				ID:         fmt.Sprint(common.Get(r, "id")),
				SessionID:  sid,
				Role:       strings.ToLower(common.Str(r, "role")),
				Content:    strings.TrimSpace(common.Str(r, "content")),
				ToolName:   common.Str(r, "tool_name"),
				ToolCallID: common.Str(r, "tool_call_id"),
				Timestamp:  common.Seconds(r, "timestamp"),
				ToolCalls:  calls,
			}
			if sd, ok := bySession[sid]; ok {
				m.Order = len(sd.messages)
				sd.messages = append(sd.messages, m)
			} else {
				// Keep the session row (not the first message row) for metadata.
				bySession[sid] = &sessionData{row: sessionRows[sid], messages: []message{m}}
			}
		}
	}

	keep := make(map[string]bool, len(sessionRows))
	totalEvents := 0
	for extID := range sessionRows {
		if err := ctx.Err(); err != nil {
			return common.Result{}, err
		}
		keep[extID] = true
		sd := bySession[extID]
		if sd == nil {
			sd = &sessionData{row: sessionRows[extID]}
		}
		s := buildHermesSession(extID, sd, p)
		events := buildHermesEvents(extID, sd.messages, s.StartedAt, s.UpdatedAt)
		if err := database.UpsertSession(s); err != nil {
			return common.Result{}, err
		}
		if err := database.ReplaceSessionEvents(s.ID, events); err != nil {
			return common.Result{}, err
		}
		totalEvents += len(events)
	}
	if err := database.DeleteSessionsNotInHarness("hermes", keep); err != nil {
		return common.Result{}, err
	}
	if err := database.RebuildDailyRollups(); err != nil {
		return common.Result{}, err
	}
	return common.Result{
		Files:    1,
		Sessions: len(sessionRows),
		Events:   totalEvents,
		Detail:   fmt.Sprintf("%d sessions, %d messages, %d tool events", len(sessionRows), len(bySession), totalEvents),
	}, nil
}

func buildHermesSession(extID string, sd *sessionData, p *pricing.Pricing) model.Session {
	row := sd.row
	if row == nil {
		row = common.Row{}
	}
	msgs := append([]message(nil), sd.messages...)
	sort.SliceStable(msgs, func(i, j int) bool {
		if msgs[i].Timestamp == msgs[j].Timestamp {
			return msgs[i].Order < msgs[j].Order
		}
		return msgs[i].Timestamp < msgs[j].Timestamp
	})

	started := common.Seconds(row, "started_at")
	ended := common.Seconds(row, "ended_at")
	updated := common.Seconds(row, "last_activity_at")
	if updated == 0 {
		updated = ended
	}
	if started == 0 && len(msgs) > 0 {
		started = msgs[0].Timestamp
	}
	if updated == 0 && len(msgs) > 0 {
		updated = msgs[len(msgs)-1].Timestamp
	}
	if started == 0 {
		started = updated
	}

	turns, steps, preview := 0, 0, ""
	for _, m := range msgs {
		switch m.Role {
		case "user":
			if m.Content != "" {
				turns++
			}
		case "assistant":
			steps++
		}
		if m.Content != "" {
			preview = truncate(m.Content, 400)
		}
	}
	if turns == 0 {
		turns = common.Int(row, "message_count")
	}
	if steps == 0 {
		steps = common.Int(row, "tool_call_count")
	}

	title := common.Str(row, "title")
	if title == "" {
		title = common.Str(row, "display_name")
	}
	if title == "" {
		title = extID
		if len(title) > 80 {
			title = title[:80]
		}
	}
	project := ""
	if cwd := common.Str(row, "cwd"); cwd != "" {
		project = filepath.Base(strings.TrimSuffix(cwd, string(filepath.Separator)))
		if project == string(filepath.Separator) || project == "." {
			project = ""
		}
	}

	input := common.Int(row, "input_tokens")
	output := common.Int(row, "output_tokens")
	reasoning := common.Int(row, "reasoning_tokens")
	cacheRead := common.Int(row, "cache_read_tokens")
	cacheWrite := common.Int(row, "cache_write_tokens")

	// Prefer a real harness cost; otherwise estimate from the local price table.
	cost, source := 0.0, "estimated"
	if actual := common.Float(row, "actual_cost_usd"); actual != 0 {
		cost, source = actual, "harness"
	} else if est := common.Float(row, "estimated_cost_usd"); est != 0 {
		cost, source = est, "harness"
	} else if c, _ := p.Cost(common.Str(row, "model"), input, output, reasoning, cacheRead, cacheWrite); c != 0 {
		cost, source = c, "estimated"
	}

	return model.Session{
		ID:                 "hermes:" + extID,
		Harness:            "hermes",
		ExternalSessionID:  extID,
		ProjectName:        project,
		Title:              title,
		Model:              common.Str(row, "model"),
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
		Archived:           common.Bool(row, "archived"),
	}
}

func buildHermesEvents(extID string, msgs []message, started, updated float64) []model.Event {
	if len(msgs) == 0 {
		return nil
	}
	fallbackTS := updated
	if fallbackTS == 0 {
		fallbackTS = started
	}
	for i := range msgs {
		if msgs[i].Timestamp == 0 {
			msgs[i].Timestamp = fallbackTS
		}
	}
	events := make([]model.Event, 0, len(msgs))
	type callInfo struct {
		name string
		ts   float64
	}
	callMap := map[string]callInfo{}
	order := 0
	for _, m := range msgs {
		for _, tc := range m.ToolCalls {
			callID := tc.ID
			if callID == "" {
				callID = fmt.Sprintf("idx-%d", order)
			}
			order++
			tool := normalize.NormalizeTool(tc.Name)
			ev := model.Event{
				SessionID:  "hermes:" + extID,
				Harness:    "hermes",
				EventType:  "tool_call",
				ToolName:   tool,
				OccurredAt: m.Timestamp,
				ExternalID: fmt.Sprintf("msg:%s:call:%s", m.ID, callID),
			}
			if normalize.IsShellTool(tool) {
				ev.CommandHead = normalize.CommandHeadFromInput(tc.Arguments)
			}
			if tool == normalize.ToolSkill {
				ev.CommandHead = normalize.SkillNameFromInput(tc.Arguments)
			}
			events = append(events, ev)
			callMap[callID] = callInfo{name: tool, ts: m.Timestamp}
		}
	}
	for _, m := range msgs {
		if m.Role != "tool" {
			continue
		}
		ts := m.Timestamp
		if ts == 0 {
			ts = fallbackTS
		}
		tool := normalize.NormalizeTool(m.ToolName)
		if tool == normalize.ToolOther && m.ToolCallID != "" {
			if ci, ok := callMap[m.ToolCallID]; ok {
				tool = ci.name
			}
		}
		ev := model.Event{
			SessionID:  "hermes:" + extID,
			Harness:    "hermes",
			EventType:  "tool_result",
			ToolName:   tool,
			OccurredAt: ts,
			ExternalID: fmt.Sprintf("msg:%s:result", m.ID),
		}
		if ci, ok := callMap[m.ToolCallID]; ok {
			ev.ToolName = ci.name
			if ci.ts > 0 {
				ev.DurationMS = int((ts - ci.ts) * 1000)
			}
		}
		events = append(events, ev)
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].OccurredAt < events[j].OccurredAt })
	return events
}

func truncate(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) <= max {
		return s
	}
	return s[:max] + "…"
}
