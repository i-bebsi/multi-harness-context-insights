// Package claudecode reads Claude Code JSONL transcripts with incremental,
// offset-based ingestion. It handles appended lines, file truncation/rotation,
// tool_use/tool_result blocks, usage/cache tokens and shell command extraction.
package claudecode

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"agent-context-insights/internal/adapters/common"
	"agent-context-insights/internal/adapters/normalize"
	"agent-context-insights/internal/db"
	"agent-context-insights/internal/model"
	"agent-context-insights/internal/paths"
	"agent-context-insights/internal/pricing"
)

// Adapter reads Claude Code project transcripts.
type Adapter struct{}

func New() *Adapter { return &Adapter{} }

func (a *Adapter) Name() string  { return "claude-code" }
func (a *Adapter) Label() string { return "Claude Code" }

func (a *Adapter) Resolve(override string) []paths.Candidate {
	return paths.ResolveClaude(paths.DetectEnv(), override)
}

type usage struct {
	InputTokens              int `json:"input_tokens"`
	OutputTokens             int `json:"output_tokens"`
	CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
	CacheReadInputTokens     int `json:"cache_read_input_tokens"`
}

type contentBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
}

type lineMessage struct {
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
	Usage   *usage          `json:"usage"`
	Model   string          `json:"model"`
}

type claudeLine struct {
	Type      string       `json:"type"`
	SessionID string       `json:"sessionId"`
	CWD       string       `json:"cwd"`
	Timestamp string       `json:"timestamp"`
	Model     string       `json:"model"`
	Message   *lineMessage `json:"message"`
	Usage     *usage       `json:"usage"`
}

type toolUse struct {
	name string
	ts   float64
}

type agg struct {
	sessionID   string
	project     string
	model       string
	firstPrompt string
	preview     string
	input       int
	output      int
	reasoning   int
	cacheRead   int
	cacheWrite  int
	turns       int
	steps       int
	firstTS     float64
	lastTS      float64
	events      []model.Event
	toolUses    map[string]toolUse
	tools       map[string]int
	commands    map[string]int
}

func newAgg() *agg {
	return &agg{toolUses: map[string]toolUse{}, tools: map[string]int{}, commands: map[string]int{}}
}

func (a *Adapter) Sync(ctx context.Context, database *db.DB, p *pricing.Pricing, override string) (common.Result, error) {
	files, err := a.collectFiles(override)
	if err != nil {
		return common.Result{}, err
	}
	if len(files) == 0 {
		// Root exists but has no transcripts (or override points nowhere).
		if override != "" {
			if _, err := os.Stat(override); err != nil {
				return common.Result{}, common.ErrNotFound
			}
		}
		return common.Result{Files: 0}, nil
	}

	// Remove derived state for JSONL files that no longer exist.
	cursors, err := database.AllCursors()
	if err != nil {
		return common.Result{}, err
	}
	for _, c := range cursors {
		if !strings.HasPrefix(c.Source, "claude:") {
			continue
		}
		if _, err := os.Stat(strings.TrimPrefix(c.Source, "claude:")); err == nil {
			continue
		}
		sessionIDs, err := database.SessionIDsForFile(strings.TrimPrefix(c.Source, "claude:"))
		if err != nil {
			return common.Result{}, err
		}
		if err := database.DeleteClaudeFile(strings.TrimPrefix(c.Source, "claude:")); err != nil {
			return common.Result{}, err
		}
		_ = database.DeleteCursor(c.Source)
		for _, sid := range sessionIDs {
			if err := database.RecomputeClaudeSession(sid); err != nil {
				return common.Result{}, err
			}
		}
	}

	totalSessions := 0
	totalEvents := 0
	for _, path := range files {
		if err := ctx.Err(); err != nil {
			return common.Result{}, err
		}
		res, err := a.syncFile(database, path, p)
		if err != nil {
			return common.Result{}, err
		}
		totalSessions += res.Sessions
		totalEvents += res.Events
	}
	if err := database.RebuildDailyRollups(); err != nil {
		return common.Result{}, err
	}
	return common.Result{Files: len(files), Sessions: totalSessions, Events: totalEvents}, nil
}

func (a *Adapter) collectFiles(override string) ([]string, error) {
	if override != "" {
		info, err := os.Stat(override)
		if err != nil {
			return nil, common.ErrNotFound
		}
		if !info.IsDir() {
			return []string{override}, nil
		}
		var files []string
		walkErr := filepath.WalkDir(override, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				if os.IsNotExist(err) {
					return nil
				}
				return err
			}
			if d.IsDir() {
				return nil
			}
			if strings.EqualFold(filepath.Ext(path), ".jsonl") {
				files = append(files, path)
			}
			return nil
		})
		if walkErr != nil {
			return nil, walkErr
		}
		return files, nil
	}
	roots := make([]string, 0, 4)
	seen := map[string]bool{}
	for _, c := range a.Resolve(override) {
		if !c.Exists || !c.IsDir {
			continue
		}
		if seen[c.Path] {
			continue
		}
		seen[c.Path] = true
		roots = append(roots, c.Path)
	}
	if len(roots) == 0 {
		return nil, common.ErrNotFound
	}
	var files []string
	for _, root := range roots {
		err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				if os.IsNotExist(err) {
					return nil
				}
				return err
			}
			if !d.IsDir() && strings.EqualFold(filepath.Ext(path), ".jsonl") {
				files = append(files, path)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	sort.Strings(files)
	return files, nil
}

type fileOutcome struct {
	Sessions int
	Events   int
}

func (a *Adapter) syncFile(database *db.DB, path string, p *pricing.Pricing) (fileOutcome, error) {
	info, err := os.Stat(path)
	if err != nil {
		return fileOutcome{}, err
	}
	srcKey := "claude:" + path
	cur, err := database.GetCursor(srcKey)
	if err != nil {
		return fileOutcome{}, err
	}
	full := cur == nil
	offset := int64(0)
	lineNo := 0
	if !full {
		if info.Size() < cur.ByteOffset {
			full = true
		} else if info.Size() == cur.Size && cur.Mtime == float64(info.ModTime().UnixNano())/1e9 {
			return fileOutcome{}, nil // unchanged
		} else {
			offset = cur.ByteOffset
			lineNo = cur.LineNumber
		}
	}

	if full {
		if err := database.DeleteClaudeFile(path); err != nil {
			return fileOutcome{}, err
		}
	}

	f, err := os.Open(path)
	if err != nil {
		return fileOutcome{}, err
	}
	defer f.Close()
	if offset > 0 {
		if _, err := f.Seek(offset, io.SeekStart); err != nil {
			return fileOutcome{}, err
		}
	}

	aggs := map[string]*agg{}
	reader := bufio.NewReaderSize(f, 256*1024)
	readOffset := offset
	for {
		line, readErr := reader.ReadBytes('\n')
		if len(line) > 0 {
			if line[len(line)-1] == '\n' {
				lineNo++
				if err := processLine(bytesTrimLine(line), lineNo, path, info.ModTime(), aggs); err != nil {
					// Malformed/partial JSON: skip and keep the cursor after it.
					// Robust parsing is more important than aborting a whole sync.
					_ = err
				}
				readOffset += int64(len(line))
			} else {
				// Incomplete trailing line: wait for the next append.
				break
			}
		}
		if readErr != nil {
			if readErr == io.EOF {
				break
			}
			return fileOutcome{}, readErr
		}
	}

	// Persist per-file totals and new events. For full reads the old file
	// totals/events were deleted above, so this is a complete replacement.
	allEvents := make([]model.Event, 0)
	for _, a := range aggs {
		ft := db.FileTotal{
			SourceFile:       path,
			SessionID:        a.sessionID,
			InputTokens:      a.input,
			OutputTokens:     a.output,
			ReasoningTokens:  a.reasoning,
			CacheReadTokens:  a.cacheRead,
			CacheWriteTokens: a.cacheWrite,
			Turns:            a.turns,
			Steps:            a.steps,
			Preview:          a.preview,
			FirstTS:          a.firstTS,
			LastTS:           a.lastTS,
		}
		if err := database.AddFileTotal(ft); err != nil {
			return fileOutcome{}, err
		}
		allEvents = append(allEvents, a.events...)
	}
	sessionIDs := make([]string, 0, len(aggs))
	for sid, a := range aggs {
		sessionIDs = append(sessionIDs, sid)
		// Insert sessions first: unified_events has a foreign key to
		// unified_sessions, and a first sync has no session row yet.
		if err := syncSession(database, a, p, full); err != nil {
			return fileOutcome{}, err
		}
	}
	sort.Strings(sessionIDs)

	if full {
		// Full re-read: drop events for these sessions by ID (incremental
		// events may not carry the source file) before inserting the full set.
		for sid := range aggs {
			if _, err := database.Exec(`DELETE FROM unified_events WHERE session_id=?`, "claude-code:"+sid); err != nil {
				return fileOutcome{}, err
			}
		}
	}
	if err := database.InsertEvents(allEvents); err != nil {
		return fileOutcome{}, err
	}
	// Refresh totals now that the new events are present (no-op for files that
	// were replaced, since their events were deleted above).
	for _, sid := range sessionIDs {
		if err := syncSession(database, aggs[sid], p, full); err != nil {
			return fileOutcome{}, err
		}
	}

	if err := database.PutCursor(db.Cursor{
		Source: srcKey, Kind: "jsonl", Path: path,
		ByteOffset: readOffset, LineNumber: lineNo, Size: info.Size(),
		Mtime: float64(info.ModTime().UnixNano()) / 1e9, UpdatedAt: float64(time.Now().Unix()),
	}); err != nil {
		return fileOutcome{}, err
	}
	return fileOutcome{Sessions: len(sessionIDs), Events: len(allEvents)}, nil
}

func bytesTrimLine(b []byte) []byte { return []byte(strings.TrimSpace(string(b))) }

func syncSession(database *db.DB, a *agg, p *pricing.Pricing, full bool) error {
	id := "claude-code:" + a.sessionID
	_, found, err := database.GetSession(id)
	if err != nil {
		return err
	}
	if !found {
		title := a.firstPrompt
		if title == "" {
			title = a.sessionID
			if len(title) > 120 {
				title = title[:120]
			}
		}
		cost, _ := p.Cost(a.model, a.input, a.output, a.reasoning, a.cacheRead, a.cacheWrite)
		s := model.Session{
			ID:                 id,
			Harness:            "claude-code",
			ExternalSessionID:  a.sessionID,
			ProjectName:        a.project,
			Title:              title,
			Model:              a.model,
			StartedAt:          a.firstTS,
			UpdatedAt:          a.lastTS,
			TurnsCount:         a.turns,
			StepsCount:         a.steps,
			InputTokens:        a.input,
			OutputTokens:       a.output,
			ReasoningTokens:    a.reasoning,
			CacheReadTokens:    a.cacheRead,
			CacheWriteTokens:   a.cacheWrite,
			TotalTokens:        a.input + a.output + a.reasoning + a.cacheRead + a.cacheWrite,
			EstCostUSD:         cost,
			CostSource:         "estimated",
			LastMessagePreview: a.preview,
		}
		return database.UpsertSession(s)
	}

	// Existing session: totals come from claude_file_totals (which now includes
	// the new delta or the full replacement), while title/project/model are
	// preserved. Recompute then refresh the row with the resulting aggregates.
	if err := database.RecomputeClaudeSession(a.sessionID); err != nil {
		return err
	}
	s, found, err := database.GetSession(id)
	if err != nil {
		return err
	}
	if !found {
		return nil
	}
	if s.Title == "" {
		s.Title = a.firstPrompt
		if s.Title == "" {
			s.Title = a.sessionID
		}
	}
	if s.ProjectName == "" {
		s.ProjectName = a.project
	}
	if s.Model == "" {
		s.Model = a.model
	}
	cost, _ := p.Cost(s.Model, s.InputTokens, s.OutputTokens, s.ReasoningTokens, s.CacheReadTokens, s.CacheWriteTokens)
	s.EstCostUSD = cost
	s.CostSource = "estimated"
	if full {
		// A full replacement is authoritative for the whole transcript.
		s.StartedAt = a.firstTS
		s.UpdatedAt = a.lastTS
	}
	return database.UpsertSession(s)
}

func processLine(line []byte, lineNo int, source string, modTime time.Time, aggs map[string]*agg) error {
	line = bytesTrimLine(line)
	var l claudeLine
	if err := json.Unmarshal(line, &l); err != nil {
		return fmt.Errorf("line %d: %w", lineNo, err)
	}
	if l.SessionID == "" {
		l.SessionID = "unknown:" + filepath.Base(source)
	}
	a := aggs[l.SessionID]
	if a == nil {
		a = newAgg()
		a.sessionID = l.SessionID
		aggs[l.SessionID] = a
	}
	if a.project == "" && l.CWD != "" {
		a.project = filepath.Base(strings.TrimSuffix(l.CWD, string(filepath.Separator)))
	}
	if l.Model != "" {
		a.model = l.Model
	} else if l.Message != nil && l.Message.Model != "" {
		a.model = l.Message.Model
	}

	ts := parseTimestamp(l.Timestamp)
	if ts == 0 {
		ts = float64(modTime.Unix())
	}
	if a.firstTS == 0 || ts < a.firstTS {
		a.firstTS = ts
	}
	if ts > a.lastTS {
		a.lastTS = ts
	}
	if l.Message == nil {
		return nil
	}

	usage := l.Message.Usage
	if usage == nil {
		usage = l.Usage
	}
	blocks, plain := decodeContent(l.Message.Content)

	switch l.Type {
	case "user":
		hasText := false
		if strings.TrimSpace(plain) != "" {
			hasText = true
			a.preview = truncate(plain, 400)
			if a.firstPrompt == "" {
				a.firstPrompt = strings.TrimSpace(plain)
			}
		}
		for _, b := range blocks {
			switch b.Type {
			case "text":
				if strings.TrimSpace(b.Text) != "" {
					hasText = true
					a.preview = truncate(b.Text, 400)
					if a.firstPrompt == "" {
						a.firstPrompt = strings.TrimSpace(b.Text)
					}
				}
			case "tool_result":
				if t := blockText(b.Content); strings.TrimSpace(t) != "" {
					a.preview = truncate(t, 400)
				}
				if b.ToolUseID == "" {
					continue
				}
				if tu, ok := a.toolUses[b.ToolUseID]; ok {
					name := normalize.NormalizeTool(tu.name)
					ev := model.Event{
						SessionID:  "claude-code:" + a.sessionID,
						Harness:    "claude-code",
						EventType:  "tool_result",
						ToolName:   name,
						OccurredAt: ts,
						ExternalID: externalID(source, lineNo, b.ToolUseID, "result"),
					}
					if tu.ts > 0 {
						ev.DurationMS = int((ts - tu.ts) * 1000)
					}
					a.events = append(a.events, ev)
				}
			}
		}
		if hasText {
			a.turns++
		}
	case "assistant":
		a.steps++
		if usage != nil {
			a.input += usage.InputTokens
			a.output += usage.OutputTokens
			a.cacheWrite += usage.CacheCreationInputTokens
			a.cacheRead += usage.CacheReadInputTokens
		}
		if strings.TrimSpace(plain) != "" {
			a.preview = truncate(plain, 400)
		}
		for _, b := range blocks {
			switch b.Type {
			case "text":
				if strings.TrimSpace(b.Text) != "" {
					a.preview = truncate(b.Text, 400)
				}
			case "thinking":
				// Reasoning content is not separately billed in the JSONL
				// usage block; keep it out of token totals (see README).
			case "tool_use":
				input := decodeMap(b.Input)
				name := normalize.NormalizeTool(b.Name)
				if name != normalize.ToolOther {
					a.tools[name]++
				}
				command := ""
				if normalize.IsShellTool(name) {
					command = normalize.CommandHeadFromInput(input)
					if command != "" {
						a.commands[command]++
					}
				}
				if name == normalize.ToolSkill {
					command = normalize.SkillNameFromInput(input)
				}
				useID := b.ID
				if useID == "" {
					useID = fmt.Sprintf("line-%d-%d", lineNo, len(a.toolUses))
				}
				a.toolUses[useID] = toolUse{name: b.Name, ts: ts}
				ev := model.Event{
					SessionID:   "claude-code:" + a.sessionID,
					Harness:     "claude-code",
					EventType:   "tool_call",
					ToolName:    name,
					CommandHead: command,
					OccurredAt:  ts,
					ExternalID:  externalID(source, lineNo, useID, "tool_use"),
				}
				a.events = append(a.events, ev)
			}
		}
	}
	return nil
}

func decodeContent(raw json.RawMessage) ([]contentBlock, string) {
	if len(raw) == 0 {
		return nil, ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return nil, s
	}
	var blocks []contentBlock
	if err := json.Unmarshal(raw, &blocks); err != nil {
		return nil, ""
	}
	return blocks, ""
}

// blockText extracts display text from a string or an array of content blocks,
// including nested tool_result content. Used for previews that come from
// tool_result messages, where decodeContent deliberately returns no plain text.
func blockText(raw json.RawMessage) string {
	raw = json.RawMessage(strings.TrimSpace(string(raw)))
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []contentBlock
	if json.Unmarshal(raw, &blocks) == nil {
		var parts []string
		for _, b := range blocks {
			switch b.Type {
			case "text":
				if b.Text != "" {
					parts = append(parts, b.Text)
				}
			case "tool_result":
				if t := blockText(b.Content); strings.TrimSpace(t) != "" {
					parts = append(parts, t)
				}
			}
		}
		return strings.Join(parts, "\n")
	}
	return string(raw)
}

func decodeMap(raw json.RawMessage) map[string]any {
	if len(raw) == 0 {
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil
	}
	return m
}

func parseTimestamp(s string) float64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return float64(t.UnixNano()) / 1e9
	}
	return 0
}

func externalID(source string, lineNo int, id, kind string) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%d|%s|%s", source, lineNo, id, kind)))
	return hex.EncodeToString(sum[:12])
}

func truncate(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) <= max {
		return s
	}
	return s[:max] + "…"
}
