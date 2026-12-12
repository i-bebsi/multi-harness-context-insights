package api

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"agent-context-insights/internal/adapters"
	"agent-context-insights/internal/db"
	"agent-context-insights/internal/model"
	"agent-context-insights/internal/pricing"
	"agent-context-insights/internal/watcher"
)

//go:embed static/dist
var webDist embed.FS

type Server struct {
	db      *db.DB
	reg     *adapters.Registry
	hub     *watcher.Hub
	pricing *pricing.Pricing
}

func NewAPI(d *db.DB, reg *adapters.Registry, hub *watcher.Hub, p *pricing.Pricing) http.Handler {
	s := &Server{db: d, reg: reg, hub: hub, pricing: p}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/health", s.handleHealth)
	mux.HandleFunc("/api/overview", s.handleOverview)
	mux.HandleFunc("/api/sessions", s.handleSessions)
	mux.HandleFunc("/api/adapters/status", s.handleAdapterStatus)
	mux.HandleFunc("/api/pricing", s.handlePricing)
	mux.HandleFunc("/api/events", s.handleEvents)
	mux.Handle("/", staticHandler())
	return mux
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		// Best effort: response headers are already sent.
		_ = err
	}
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// ---------- pricing ----------

type priceRow struct {
	Model      string  `json:"model"`
	Input      float64 `json:"input_per_mtok"`
	Output     float64 `json:"output_per_mtok"`
	CacheRead  float64 `json:"cache_read_per_mtok"`
	CacheWrite float64 `json:"cache_write_per_mtok"`
}

type pricingView struct {
	Default priceRow   `json:"default"`
	Models  []priceRow `json:"models"`
}

func (s *Server) handlePricing(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	models := make([]priceRow, 0, len(s.pricing.Models))
	for name, p := range s.pricing.Models {
		models = append(models, priceRow{
			Model:      name,
			Input:      p.Input,
			Output:     p.Output,
			CacheRead:  p.CacheRead,
			CacheWrite: p.CacheWrite,
		})
	}
	sort.Slice(models, func(i, j int) bool { return models[i].Model < models[j].Model })
	d := s.pricing.Default
	writeJSON(w, http.StatusOK, pricingView{
		Default: priceRow{Model: "default", Input: d.Input, Output: d.Output, CacheRead: d.CacheRead, CacheWrite: d.CacheWrite},
		Models:  models,
	})
}

// ---------- filters / range ----------

type filt struct {
	harness string
	project string
	from    float64
	to      float64
}

func parseFilter(r *http.Request, now float64) (filt, error) {
	q := r.URL.Query()
	f := filt{harness: "", project: q.Get("project"), from: now - 7*86400, to: now}
	if h := q.Get("harness"); h != "" && !strings.EqualFold(h, "all") {
		if h == "claude" {
			h = "claude-code"
		}
		f.harness = h
	}
	rangePreset := q.Get("range")
	if rangePreset == "" {
		rangePreset = "7d"
	}
	hasBounds := q.Has("from") || q.Has("to")
	switch rangePreset {
	case "today":
		start := time.Now().UTC().Truncate(24 * time.Hour)
		f.from = float64(start.Unix())
		f.to = now
	case "7d":
		f.from = now - 7*86400
	case "30d":
		f.from = now - 30*86400
	case "all":
		f.from = 0
	case "custom":
		// fall through to explicit bounds below
	default:
		return f, fmt.Errorf("unknown range %q (use today, 7d, 30d, custom or all)", rangePreset)
	}
	if hasBounds {
		var err error
		if q.Has("from") {
			f.from, err = parseBound(q.Get("from"), false)
			if err != nil {
				return f, err
			}
		} else if rangePreset != "custom" {
			f.from = now - 7*86400
		}
		if q.Has("to") {
			f.to, err = parseBound(q.Get("to"), true)
			if err != nil {
				return f, err
			}
		} else if rangePreset != "custom" {
			f.to = now
		}
	}
	if rangePreset == "custom" && !q.Has("from") && !q.Has("to") {
		return f, fmt.Errorf("custom range requires from and to")
	}
	if f.to <= f.from {
		return f, fmt.Errorf("to must be after from")
	}
	return f, nil
}

func parseBound(s string, endOfDay bool) (float64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("empty date")
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return float64(t.Unix()), nil
	}
	if t, err := time.Parse("2006-01-02", s); err == nil {
		if endOfDay {
			t = t.Add(24 * time.Hour)
		}
		return float64(t.Unix()), nil
	}
	return 0, fmt.Errorf("invalid date %q (use RFC3339 or YYYY-MM-DD)", s)
}

func (f filt) sessionWhere() (string, []any) {
	clauses := []string{"s.updated_at >= ?", "s.updated_at < ?"}
	args := []any{f.from, f.to}
	if f.harness != "" {
		clauses = append(clauses, "s.harness = ?")
		args = append(args, f.harness)
	}
	if f.project != "" {
		clauses = append(clauses, "s.project_name = ?")
		args = append(args, f.project)
	}
	return strings.Join(clauses, " AND "), args
}

func (f filt) eventWhere() (string, []any) {
	clauses := []string{"e.occurred_at >= ?", "e.occurred_at < ?"}
	args := []any{f.from, f.to}
	if f.harness != "" {
		clauses = append(clauses, "s.harness = ?")
		args = append(args, f.harness)
	}
	if f.project != "" {
		clauses = append(clauses, "s.project_name = ?")
		args = append(args, f.project)
	}
	return strings.Join(clauses, " AND "), args
}

// ---------- queries ----------

type aggregates struct {
	Sessions            int
	Archived            int
	Input               int
	Output              int
	Reasoning           int
	CacheRead           int
	CacheWrite          int
	Total               int
	Cost                float64
	HarnessCostSessions int
	EstimatedSessions   int
	ActiveSeconds       float64
	WorkTokens          int
}

func queryAggregates(d *db.DB, f filt) (aggregates, error) {
	where, args := f.sessionWhere()
	var a aggregates
	err := d.QueryRow(`SELECT COUNT(*), COALESCE(SUM(s.archived),0),
		COALESCE(SUM(s.input_tokens),0), COALESCE(SUM(s.output_tokens),0),
		COALESCE(SUM(s.reasoning_tokens),0), COALESCE(SUM(s.cache_read_tokens),0),
		COALESCE(SUM(s.cache_write_tokens),0), COALESCE(SUM(s.total_tokens),0),
		COALESCE(SUM(s.est_cost_usd),0),
		COALESCE(SUM(CASE WHEN s.cost_source='harness' THEN 1 ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN s.cost_source='estimated' THEN 1 ELSE 0 END),0),
		COALESCE(SUM(MAX(0, s.updated_at - s.started_at)),0),
		COALESCE(SUM(s.input_tokens + s.output_tokens + s.reasoning_tokens),0)
		FROM unified_sessions s WHERE `+where, args...,
	).Scan(&a.Sessions, &a.Archived, &a.Input, &a.Output, &a.Reasoning, &a.CacheRead,
		&a.CacheWrite, &a.Total, &a.Cost, &a.HarnessCostSessions, &a.EstimatedSessions, &a.ActiveSeconds,
		&a.WorkTokens)
	return a, err
}

func queryEventCounts(d *db.DB, f filt) (toolCalls, commands int, err error) {
	where, args := f.eventWhere()
	err = d.QueryRow(`SELECT
		COALESCE(SUM(CASE WHEN e.event_type='tool_call' THEN 1 ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN e.event_type='tool_call' AND e.command_head<>'' THEN 1 ELSE 0 END),0)
		FROM unified_events e JOIN unified_sessions s ON s.id=e.session_id WHERE `+where, args...,
	).Scan(&toolCalls, &commands)
	return
}

type dayAgg struct {
	Sessions  int
	Total     int
	Cost      float64
	ToolCalls int
	Commands  int
}

func queryDaily(d *db.DB, f filt) (map[string]dayAgg, error) {
	out := map[string]dayAgg{}
	sessionWhere, sessionArgs := f.sessionWhere()
	rows, err := d.Query(`SELECT date(s.updated_at,'unixepoch'), COUNT(*), SUM(s.total_tokens), SUM(s.est_cost_usd)
		FROM unified_sessions s WHERE `+sessionWhere+` GROUP BY date(s.updated_at,'unixepoch')`, sessionArgs...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var day string
		var a dayAgg
		if err := rows.Scan(&day, &a.Sessions, &a.Total, &a.Cost); err != nil {
			rows.Close()
			return nil, err
		}
		out[day] = a
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	eventWhere, eventArgs := f.eventWhere()
	rows, err = d.Query(`SELECT date(e.occurred_at,'unixepoch'),
		SUM(CASE WHEN e.event_type='tool_call' THEN 1 ELSE 0 END),
		SUM(CASE WHEN e.event_type='tool_call' AND e.command_head<>'' THEN 1 ELSE 0 END)
		FROM unified_events e JOIN unified_sessions s ON s.id=e.session_id
		WHERE `+eventWhere+` GROUP BY date(e.occurred_at,'unixepoch')`, eventArgs...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var day string
		var tools, cmds int
		if err := rows.Scan(&day, &tools, &cmds); err != nil {
			rows.Close()
			return nil, err
		}
		a := out[day]
		a.ToolCalls += tools
		a.Commands += cmds
		out[day] = a
	}
	return out, rows.Err()
}

func dailySeries(d *db.DB, f filt, maxDays int) ([]map[string]any, error) {
	aggs, err := queryDaily(d, f)
	if err != nil {
		return nil, err
	}
	start := time.Unix(int64(math.Floor(f.from)), 0).UTC()
	end := time.Unix(int64(math.Ceil(f.to)), 0).UTC()
	days := int(end.Sub(start).Hours()/24) + 1
	if maxDays > 0 && days > maxDays {
		days = maxDays
		start = end.AddDate(0, 0, -days+1)
	}
	out := make([]map[string]any, 0, days)
	for d := start; d.Before(end); d = d.AddDate(0, 0, 1) {
		key := d.Format("2006-01-02")
		a := aggs[key]
		out = append(out, map[string]any{
			"date": key, "sessions": a.Sessions, "tokens": a.Total, "cost": a.Cost,
			"tool_calls": a.ToolCalls, "commands": a.Commands,
		})
	}
	return out, nil
}

type countStat struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

type groupStat struct {
	Harness  string  `json:"harness,omitempty"`
	Project  string  `json:"project,omitempty"`
	Sessions int     `json:"sessions"`
	Tokens   int     `json:"tokens"`
	CostUSD  float64 `json:"cost_usd"`
}

func queryGroups(d *db.DB, f filt, project bool, limit int) ([]groupStat, error) {
	where, args := f.sessionWhere()
	col := "s.harness"
	if project {
		col = "s.project_name"
	}
	rows, err := d.Query(`SELECT `+col+`, COUNT(*), SUM(s.total_tokens), SUM(s.est_cost_usd)
		FROM unified_sessions s WHERE `+where+` GROUP BY `+col+` ORDER BY COUNT(*) DESC, `+col+` LIMIT ?`,
		append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []groupStat
	for rows.Next() {
		var g groupStat
		if project {
			if err := rows.Scan(&g.Project, &g.Sessions, &g.Tokens, &g.CostUSD); err != nil {
				return nil, err
			}
		} else {
			if err := rows.Scan(&g.Harness, &g.Sessions, &g.Tokens, &g.CostUSD); err != nil {
				return nil, err
			}
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func queryTop(d *db.DB, f filt, commandMode bool, limit int) ([]countStat, error) {
	where, args := f.eventWhere()
	col := "e.tool_name"
	if commandMode {
		col = "e.command_head"
	}
	rows, err := d.Query(`SELECT `+col+`, COUNT(*) FROM unified_events e
		JOIN unified_sessions s ON s.id=e.session_id
		WHERE e.event_type='tool_call' AND `+col+`<>'' AND `+where+`
		GROUP BY `+col+` ORDER BY COUNT(*) DESC, `+col+` LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []countStat
	for rows.Next() {
		var c countStat
		if err := rows.Scan(&c.Name, &c.Count); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

const sessionSelect = `SELECT s.id, s.harness, s.external_session_id, s.project_name, s.title, s.model,
	s.started_at, s.updated_at, s.turns_count, s.steps_count,
	s.input_tokens, s.output_tokens, s.reasoning_tokens, s.cache_read_tokens, s.cache_write_tokens,
	s.total_tokens, s.est_cost_usd, s.cost_source, s.last_message_preview, s.archived,
	(SELECT COUNT(*) FROM unified_events e WHERE e.session_id=s.id AND e.event_type='tool_call'),
	(SELECT COUNT(*) FROM unified_events e WHERE e.session_id=s.id AND e.command_head<>'')
	FROM unified_sessions s`

type sessionOpts struct {
	limit  int
	offset int
	sort   string
	q      string
}

func querySessions(d *db.DB, f filt, o sessionOpts) ([]model.Session, int, error) {
	where, args := f.sessionWhere()
	if o.q != "" {
		where += " AND (s.title LIKE ? OR s.project_name LIKE ? OR s.external_session_id LIKE ? OR s.model LIKE ?)"
		like := "%" + o.q + "%"
		args = append(args, like, like, like, like)
	}
	countArgs := append([]any{}, args...)
	var total int
	if err := d.QueryRow(`SELECT COUNT(*) FROM unified_sessions s WHERE `+where, countArgs...).Scan(&total); err != nil {
		return nil, 0, err
	}
	order := "s.updated_at DESC"
	switch o.sort {
	case "started_at":
		order = "s.started_at DESC"
	case "total_tokens":
		order = "s.total_tokens DESC, s.updated_at DESC"
	case "title":
		order = "s.title COLLATE NOCASE ASC"
	}
	limit := o.limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	args = append(args, limit, o.offset)
	rows, err := d.Query(sessionSelect+` WHERE `+where+` ORDER BY `+order+` LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := make([]model.Session, 0, limit)
	for rows.Next() {
		var s model.Session
		var archived int
		if err := rows.Scan(
			&s.ID, &s.Harness, &s.ExternalSessionID, &s.ProjectName, &s.Title, &s.Model,
			&s.StartedAt, &s.UpdatedAt, &s.TurnsCount, &s.StepsCount,
			&s.InputTokens, &s.OutputTokens, &s.ReasoningTokens, &s.CacheReadTokens, &s.CacheWriteTokens,
			&s.TotalTokens, &s.EstCostUSD, &s.CostSource, &s.LastMessagePreview, &archived,
			&s.ToolCalls, &s.Commands,
		); err != nil {
			return nil, 0, err
		}
		s.Archived = archived != 0
		out = append(out, s)
	}
	return out, total, rows.Err()
}

// ---------- handlers ----------

type kpi struct {
	Sessions            int     `json:"sessions"`
	ArchivedSessions    int     `json:"archived_sessions"`
	InputTokens         int     `json:"input_tokens"`
	OutputTokens        int     `json:"output_tokens"`
	ReasoningTokens     int     `json:"reasoning_tokens"`
	CacheReadTokens     int     `json:"cache_read_tokens"`
	CacheWriteTokens    int     `json:"cache_write_tokens"`
	TotalTokens         int     `json:"total_tokens"`
	EstCostUSD          float64 `json:"est_cost_usd"`
	CostSource          string  `json:"cost_source"`
	CacheHitPct         float64 `json:"cache_hit_pct"`
	CacheHitAvailable   bool    `json:"cache_hit_available"`
	CacheHitFormula     string  `json:"cache_hit_formula"`
	ToolCalls           int     `json:"tool_calls"`
	Commands            int     `json:"commands"`
	ActiveMinutes       float64 `json:"active_minutes"`
	ThroughputTPS       float64 `json:"throughput_tps"`
	ThroughputAvailable bool    `json:"throughput_available"`
}

type tokenStats struct {
	InputTokens      int    `json:"input_tokens"`
	OutputTokens     int    `json:"output_tokens"`
	ReasoningTokens  int    `json:"reasoning_tokens"`
	CacheReadTokens  int    `json:"cache_read_tokens"`
	CacheWriteTokens int    `json:"cache_write_tokens"`
	TotalTokens      int    `json:"total_tokens"`
	ToolCalls        int    `json:"tool_calls"`
	Note             string `json:"note"`
}

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	now := float64(time.Now().Unix())
	f, err := parseFilter(r, now)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	agg, err := queryAggregates(s.db, f)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	toolCalls, commands, err := queryEventCounts(s.db, f)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	daily, err := dailySeries(s.db, f, 400)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	heatmap, err := s.heatmap(now)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	byHarness, err := queryGroups(s.db, f, false, 20)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	byProject, err := queryGroups(s.db, f, true, 20)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	topTools, err := queryTop(s.db, f, false, 20)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	topCommands, err := queryTop(s.db, f, true, 20)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	recent, _, err := querySessions(s.db, f, sessionOpts{limit: 6, sort: "updated_at"})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	costSource := "unknown"
	if agg.HarnessCostSessions > 0 && agg.EstimatedSessions > 0 {
		costSource = "mixed"
	} else if agg.HarnessCostSessions > 0 {
		costSource = "harness"
	} else if agg.EstimatedSessions > 0 {
		costSource = "estimated"
	}
	cacheHit, cacheOK := pricing.CacheHit(agg.Input, agg.CacheRead)
	k := kpi{
		Sessions: agg.Sessions, ArchivedSessions: agg.Archived,
		InputTokens: agg.Input, OutputTokens: agg.Output, ReasoningTokens: agg.Reasoning,
		CacheReadTokens: agg.CacheRead, CacheWriteTokens: agg.CacheWrite, TotalTokens: agg.Total,
		EstCostUSD: agg.Cost, CostSource: costSource,
		CacheHitPct: cacheHit, CacheHitAvailable: cacheOK,
		CacheHitFormula: "cache_read / (input + cache_read)",
		ToolCalls:       toolCalls, Commands: commands,
		ActiveMinutes: agg.ActiveSeconds / 60,
	}
	if agg.ActiveSeconds > 0 {
		k.ThroughputTPS = float64(agg.WorkTokens) / agg.ActiveSeconds
		k.ThroughputAvailable = true
	}
	ts := tokenStats{
		InputTokens: agg.Input, OutputTokens: agg.Output, ReasoningTokens: agg.Reasoning,
		CacheReadTokens: agg.CacheRead, CacheWriteTokens: agg.CacheWrite,
		TotalTokens: agg.Total, ToolCalls: toolCalls,
		Note: "Tool vs answer output split depends on harness data; tool_calls is authoritative for counts.",
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"range": map[string]any{
			"from": f.from, "to": f.to, "harness": f.harness, "project": f.project,
		},
		"kpis":            k,
		"token_stats":     ts,
		"by_harness":      byHarness,
		"by_project":      byProject,
		"daily":           daily,
		"heatmap":         heatmap,
		"top_tools":       topTools,
		"top_commands":    topCommands,
		"recent_sessions": recent,
		"generated_at":    now,
	})
}

func (s *Server) heatmap(now float64) ([]map[string]any, error) {
	start := time.Unix(int64(now), 0).UTC().AddDate(0, 0, -364)
	f := filt{from: float64(start.Unix()), to: now + 86400}
	aggs, err := queryDaily(s.db, f)
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, 365)
	maxSessions := 0
	for i := 364; i >= 0; i-- {
		d := start.AddDate(0, 0, i)
		key := d.Format("2006-01-02")
		a := aggs[key]
		if a.Sessions > maxSessions {
			maxSessions = a.Sessions
		}
		out = append(out, map[string]any{"date": key, "sessions": a.Sessions, "tokens": a.Total, "level": 0})
	}
	// Second pass: assign levels based on the observed maximum.
	t1 := max(1, maxSessions/4)
	t2 := max(2, maxSessions/2)
	t3 := max(4, maxSessions*3/4)
	for _, row := range out {
		a := aggs[row["date"].(string)]
		lvl := 0
		switch {
		case a.Sessions == 0:
			lvl = 0
		case a.Sessions <= t1:
			lvl = 1
		case a.Sessions <= t2:
			lvl = 2
		case a.Sessions <= t3:
			lvl = 3
		default:
			lvl = 4
		}
		row["level"] = lvl
	}
	return out, nil
}

func (s *Server) handleSessions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	now := float64(time.Now().Unix())
	f, err := parseFilter(r, now)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))
	items, total, err := querySessions(s.db, f, sessionOpts{
		limit: limit, offset: offset, sort: q.Get("sort"), q: q.Get("q"),
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items, "total": total, "limit": limit, "offset": offset,
		"range": map[string]any{"from": f.from, "to": f.to, "harness": f.harness, "project": f.project},
	})
}

func (s *Server) handleAdapterStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"adapters": s.reg.Status(r.Context())})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	now := float64(time.Now().Unix())
	var sessions, events int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM unified_sessions`).Scan(&sessions)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM unified_events`).Scan(&events)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"time":     now,
		"sessions": sessions,
		"events":   events,
		"adapters": len(s.reg.Order()),
	})
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	ch := s.hub.Subscribe()
	defer s.hub.Unsubscribe(ch)
	fmt.Fprint(w, "retry: 3000\n\n")
	flusher.Flush()
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case msg, ok := <-ch:
			if !ok {
				return
			}
			fmt.Fprintf(w, "data: %s\n\n", msg)
			flusher.Flush()
		case <-ticker.C:
			fmt.Fprint(w, ": keepalive\n\n")
			flusher.Flush()
		case <-r.Context().Done():
			return
		}
	}
}

// staticHandler serves the embedded React build with SPA fallback.
func staticHandler() http.Handler {
	sub, err := fs.Sub(webDist, "static/dist")
	if err != nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			writeErr(w, http.StatusInternalServerError, "frontend not built; run `npm run build` in web/")
		})
	}
	fileServer := http.FileServer(http.FS(sub))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/")
		if p == "" {
			p = "index.html"
		}
		if p == "index.html" {
			// http.FileServer redirects /index.html to /; serve the directory
			// form so the SPA root gets a 200 instead of a 301.
			p = ""
		}
		if p != "" {
			if _, err := fs.Stat(sub, p); err != nil {
				// SPA fallback: unknown routes serve the app shell.
				p = ""
			}
		}
		// Preserve query strings for assets.
		r2 := r.Clone(r.Context())
		r2.URL.Path = "/" + p
		fileServer.ServeHTTP(w, r2)
	})
}
