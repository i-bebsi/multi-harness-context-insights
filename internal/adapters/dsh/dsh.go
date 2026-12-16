// Package dsh reads DeepSeek Harness session transcripts. DeepSeek Harness
// ("dsh") stores each conversation as a Zstandard-compressed JSONL file,
// session.v4.jsonl.zstd, one file per session under ~/.dsh/sessions/<workspace>.
// The reader is read-only: it decompresses in memory and never touches the
// source files.
package dsh

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/klauspost/compress/zstd"

	"agent-context-insights/internal/adapters/common"
	"agent-context-insights/internal/adapters/normalize"
	"agent-context-insights/internal/db"
	"agent-context-insights/internal/model"
	"agent-context-insights/internal/paths"
	"agent-context-insights/internal/pricing"
)

// Adapter reads DeepSeek Harness session transcripts.
type Adapter struct{}

func New() *Adapter { return &Adapter{} }

func (a *Adapter) Name() string  { return "deepseek" }
func (a *Adapter) Label() string { return "DeepSeek" }

func (a *Adapter) Resolve(override string) []paths.Candidate {
	return paths.ResolveDeepSeek(paths.DetectEnv(), override)
}

// dshEvent is the version-4 envelope: every transcript line shares these keys,
// with the type-specific payload in data.
type dshEvent struct {
	Type      string          `json:"type"`
	Seq       int             `json:"seq"`
	Time      float64         `json:"time"`
	ID        string          `json:"id"`
	CreatedAt float64         `json:"createdAt"`
	Cwd       string          `json:"cwd"`
	Version   int             `json:"version"`
	Data      json.RawMessage `json:"data"`
}

// dataPayload captures the fields we read across the event types. Each field is
// only meaningful for the type that carries it; unused fields stay zero.
type dataPayload struct {
	Provider  string          `json:"provider"`
	Model     string          `json:"model"`
	Title     string          `json:"title"`
	CallID    string          `json:"callId"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
	Header    struct {
		Config struct {
			Provider string `json:"provider"`
			Model    string `json:"model"`
		} `json:"config"`
	} `json:"header"`
	Message struct {
		Role       string `json:"role"`
		ToolCallID string `json:"toolCallId"`
		Content    []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	} `json:"message"`
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	Usage struct {
		InputTokens     int `json:"inputTokens"`
		OutputTokens    int `json:"outputTokens"`
		TotalTokens     int `json:"totalTokens"`
		CacheReadTokens int `json:"cacheReadTokens"`
	} `json:"usage"`
}

type toolCallRef struct {
	name string
	ts   float64
}

type sessionAgg struct {
	sessionID   string
	project     string
	model       string
	title       string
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
	toolCalls   map[string]toolCallRef
}

func newAgg() *sessionAgg { return &sessionAgg{toolCalls: map[string]toolCallRef{}} }

func (a *Adapter) Sync(ctx context.Context, database *db.DB, p *pricing.Pricing, override string) (common.Result, error) {
	files, err := a.collectFiles(override)
	if err != nil {
		return common.Result{}, err
	}
	if len(files) == 0 {
		if override != "" {
			if _, err := os.Stat(override); err != nil {
				return common.Result{}, common.ErrNotFound
			}
		}
		return common.Result{Files: 0}, nil
	}

	keep := make(map[string]bool, len(files))
	totalEvents := 0
	for _, path := range files {
		if err := ctx.Err(); err != nil {
			return common.Result{}, err
		}
		s, events, err := parseSessionFile(path, p)
		if err != nil {
			return common.Result{}, err
		}
		keep[s.ExternalSessionID] = true
		if err := database.UpsertSession(s); err != nil {
			return common.Result{}, err
		}
		if err := database.ReplaceSessionEvents(s.ID, events); err != nil {
			return common.Result{}, err
		}
		totalEvents += len(events)
	}
	if err := database.DeleteSessionsNotInHarness("deepseek", keep); err != nil {
		return common.Result{}, err
	}
	if err := database.RebuildDailyRollups(); err != nil {
		return common.Result{}, err
	}
	return common.Result{Files: len(files), Sessions: len(keep), Events: totalEvents}, nil
}

// collectFiles returns every DeepSeek session transcript under the root. An
// override may point at the sessions root directory or at a single .zstd file.
func (a *Adapter) collectFiles(override string) ([]string, error) {
	if override != "" {
		info, err := os.Stat(override)
		if err != nil {
			return nil, common.ErrNotFound
		}
		if !info.IsDir() {
			return []string{override}, nil
		}
	}
	var files []string
	walkFn := func(path string, d os.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if !d.IsDir() && (strings.HasSuffix(d.Name(), ".jsonl.zstd") || strings.HasSuffix(d.Name(), ".zstd") || strings.HasSuffix(d.Name(), ".zst")) {
			files = append(files, path)
		}
		return nil
	}
	if override != "" {
		if err := filepath.WalkDir(override, walkFn); err != nil {
			return nil, err
		}
	} else {
		for _, c := range a.Resolve("") {
			if !c.Exists || !c.IsDir {
				continue
			}
			if err := filepath.WalkDir(c.Path, walkFn); err != nil {
				return nil, err
			}
		}
	}
	sort.Strings(files)
	return files, nil
}

// dec is a reusable zstd decoder (nil reader). DecodeAll is safe for
// single-threaded use (the dashboard syncs harnesses serially).
var dec, _ = zstd.NewReader(nil, zstd.WithDecoderMaxMemory(1<<30))

// parseSessionFile decompresses one transcript and maps it to a unified session
// plus its tool events. The session's external id is the "session-<uuid>" part.
func parseSessionFile(path string, p *pricing.Pricing) (model.Session, []model.Event, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return model.Session{}, nil, err
	}
	decoded, err := dec.DecodeAll(raw, nil)
	if err != nil {
		return model.Session{}, nil, fmt.Errorf("decompress %s: %w", path, err)
	}

	a := newAgg()
	a.sessionID = sessionIDFromPath(path)
	sc := bufio.NewScanner(bytes.NewReader(decoded))
	sc.Buffer(make([]byte, 0, 64*1024), 64*1024*1024)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		if err := processLine(line, a); err != nil {
			return model.Session{}, nil, err
		}
	}
	if err := sc.Err(); err != nil {
		return model.Session{}, nil, err
	}
	if a.sessionID == "" {
		a.sessionID = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	}
	return buildSession(a, p), a.events, nil
}

func sessionIDFromPath(path string) string {
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	return base
}

func msToSec(v float64) float64 {
	if v > 1e11 { // milliseconds
		return v / 1000
	}
	return v
}

// contentText returns the first non-empty plain text from a content block
// array, used for previews and the first prompt.
func contentText(blocks []struct {
	Type string `json:"type"`
	Text string `json:"text"`
}) string {
	for _, b := range blocks {
		if strings.TrimSpace(b.Text) != "" {
			return strings.TrimSpace(b.Text)
		}
	}
	return ""
}

func processLine(line []byte, a *sessionAgg) error {
	var ev dshEvent
	if err := json.Unmarshal(line, &ev); err != nil {
		return err
	}
	ts := msToSec(ev.Time)
	if ts != 0 {
		if a.firstTS == 0 || (ev.Type == "session" && ev.CreatedAt > 0) {
			// Prefer the session header's createdAt as the start.
		}
		if ev.CreatedAt > 0 {
			ca := msToSec(ev.CreatedAt)
			if a.firstTS == 0 || ca < a.firstTS {
				a.firstTS = ca
			}
		} else if a.firstTS == 0 {
			a.firstTS = ts
		}
		if ts > a.lastTS {
			a.lastTS = ts
		}
	}

	var d dataPayload
	if len(ev.Data) > 0 && string(ev.Data) != "null" {
		_ = json.Unmarshal(ev.Data, &d)
	}

	switch ev.Type {
	case "session":
		if ev.ID != "" {
			a.sessionID = ev.ID
		}
		if ev.Cwd != "" {
			a.project = filepath.Base(strings.TrimSuffix(ev.Cwd, string(filepath.Separator)))
		}
	case "model/selection":
		if a.model == "" && d.Model != "" {
			a.model = d.Model
		}
	case "request/header":
		if a.model == "" && d.Header.Config.Model != "" {
			a.model = d.Header.Config.Model
		}
	case "session/title":
		if a.title == "" && d.Title != "" {
			a.title = d.Title
		}
	case "user/message":
		a.turns++
		text := contentText(d.Content)
		if text != "" {
			if a.firstPrompt == "" {
				a.firstPrompt = text
			}
			if len(text) > len(a.preview) {
				a.preview = text
			}
		}
	case "assistant/message":
		a.steps++
		a.input += d.Usage.InputTokens
		a.output += d.Usage.OutputTokens
		a.cacheRead += d.Usage.CacheReadTokens
		if text := contentText(d.Message.Content); text != "" {
			a.preview = text
		}
	case "tool/call":
		name := normalize.NormalizeTool(d.Name)
		command := ""
		if normalize.IsShellTool(name) {
			command = normalize.CommandHeadFromInput(parseArgs(d.Arguments))
		}
		if name == normalize.ToolSkill {
			command = normalize.SkillNameFromInput(parseArgs(d.Arguments))
		}
		callID := d.CallID
		if callID == "" {
			callID = fmt.Sprintf("idx-%d", len(a.events))
		}
		a.toolCalls[callID] = toolCallRef{name: name, ts: ts}
		a.events = append(a.events, model.Event{
			SessionID:   "deepseek:" + a.sessionID,
			Harness:     "deepseek",
			EventType:   "tool_call",
			ToolName:    name,
			CommandHead: command,
			OccurredAt:  ts,
			ExternalID:  "deepseek:call:" + callID,
		})
	case "tool/result":
		ref := a.toolCalls[d.Message.ToolCallID]
		name := normalize.NormalizeTool(ref.name)
		if name == "" {
			name = normalize.ToolOther
		}
		dur := 0
		if ref.ts > 0 {
			if d := int(math.Round((ts - ref.ts) * 1000)); d > 0 {
				dur = d
			}
		}
		a.events = append(a.events, model.Event{
			SessionID:  "deepseek:" + a.sessionID,
			Harness:    "deepseek",
			EventType:  "tool_result",
			ToolName:   name,
			OccurredAt: ts,
			DurationMS: dur,
			ExternalID: "deepseek:result:" + d.Message.ToolCallID,
		})
	}
	return nil
}

// parseArgs decodes the tool/call arguments — a JSON string in the transcript
// — into a map for command/skill extraction.
func parseArgs(raw json.RawMessage) map[string]any {
	raw = json.RawMessage(strings.TrimSpace(string(raw)))
	if len(raw) == 0 {
		return nil
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		var m map[string]any
		if json.Unmarshal([]byte(s), &m) != nil {
			return nil
		}
		return m
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return nil
	}
	return m
}

func buildSession(a *sessionAgg, p *pricing.Pricing) model.Session {
	if a.firstTS == 0 {
		a.firstTS = a.lastTS
	}
	title := a.title
	if title == "" {
		title = a.firstPrompt
	}
	if title == "" {
		title = a.sessionID
		if len(title) > 120 {
			title = title[:120]
		}
	}
	cost, _ := p.Cost(a.model, a.input, a.output, a.reasoning, a.cacheRead, a.cacheWrite)
	return model.Session{
		ID:                 "deepseek:" + a.sessionID,
		Harness:            "deepseek",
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
}
