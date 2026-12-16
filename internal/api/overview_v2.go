package api

import (
	"net/http"
	"time"

	"agent-context-insights/internal/db"
	"agent-context-insights/internal/pricing"
)

// ---------- GET /api/overview-v2 ----------

type v2KPI struct {
	Sessions            int     `json:"sessions"`
	ArchivedSessions    int     `json:"archived_sessions"`
	Turns               int     `json:"turns"`
	ModelCalls          int     `json:"model_calls"`
	TotalTokens         int     `json:"total_tokens"`
	EstCostUSD          float64 `json:"est_cost_usd"`
	PricedSessions      int     `json:"priced_sessions"`
	SessionsWithCache   int     `json:"sessions_with_cache"`
	CacheHitPct         float64 `json:"cache_hit_pct"`
	CacheHitAvailable   bool    `json:"cache_hit_available"`
	CacheHitFormula     string  `json:"cache_hit_formula"`
	ToolCalls           int     `json:"tool_calls"`
	Commands            int     `json:"commands"`
	ToolRunSeconds      float64 `json:"tool_run_seconds"`
	ActiveSeconds       float64 `json:"active_seconds"`
	ThroughputTPS       float64 `json:"throughput_tps"`
	ThroughputAvailable bool    `json:"throughput_available"`
}

type v2TokenStats struct {
	InputTokens      int `json:"input_tokens"`
	OutputTokens     int `json:"output_tokens"`
	ReasoningTokens  int `json:"reasoning_tokens"`
	CacheReadTokens  int `json:"cache_read_tokens"`
	CacheWriteTokens int `json:"cache_write_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

type timingStats struct {
	LifetimeSeconds   float64      `json:"lifetime_seconds"`
	ToolRunSeconds    float64      `json:"tool_run_seconds"`
	ToolRunByCategory []toolRunCat `json:"tool_run_by_category"`
	ModelSeconds      float64      `json:"model_seconds"`
	Available         bool         `json:"available"`
	ThroughputTPS     float64      `json:"throughput_tps"`
	Note              string       `json:"note"`
}

// toolRunCat is one tool-result bucket: the normalized tool name and the
// summed guarded duration it accumulated (in seconds).
type toolRunCat struct {
	Tool    string  `json:"tool"`
	Seconds float64 `json:"seconds"`
}

type listSummary struct {
	Distinct int `json:"distinct"`
	Total    int `json:"total"`
}

func (s *Server) handleOverviewV2(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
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
	turns, steps, withCache, err := querySessionCountsV2(s.db, f)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	toolRunMS, err := queryToolRunMS(s.db, f)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	toolRunCat, err := queryToolRunByCategory(s.db, f)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	priced, err := s.countPricedSessions(f)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	cacheHit, cacheOK := pricing.CacheHit(agg.Input, agg.CacheRead)
	k := v2KPI{
		Sessions: agg.Sessions, ArchivedSessions: agg.Archived,
		Turns: turns, ModelCalls: steps, TotalTokens: agg.Total,
		EstCostUSD: agg.Cost, PricedSessions: priced, SessionsWithCache: withCache,
		CacheHitPct: cacheHit, CacheHitAvailable: cacheOK,
		CacheHitFormula: "cache_read / (input + cache_read)",
		ToolCalls:       toolCalls, Commands: commands,
		ToolRunSeconds: toolRunMS / 1000,
		ActiveSeconds:  agg.ActiveSeconds,
	}
	if agg.ActiveSeconds > 0 {
		k.ThroughputTPS = float64(agg.WorkTokens) / agg.ActiveSeconds
		k.ThroughputAvailable = true
	}
	ts := v2TokenStats{
		InputTokens: agg.Input, OutputTokens: agg.Output, ReasoningTokens: agg.Reasoning,
		CacheReadTokens: agg.CacheRead, CacheWriteTokens: agg.CacheWrite, TotalTokens: agg.Total,
	}
	tmg := timingStats{
		LifetimeSeconds:   agg.ActiveSeconds,
		ToolRunSeconds:    toolRunMS / 1000,
		ToolRunByCategory: toolRunCat,
		Available:         agg.ActiveSeconds > 0,
		ThroughputTPS:     k.ThroughputTPS,
	}
	tmg.ModelSeconds = tmg.LifetimeSeconds - tmg.ToolRunSeconds
	if tmg.ModelSeconds < 0 {
		tmg.ModelSeconds = 0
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
	topTools, err := queryTop(s.db, f, false, 10)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	topCommands, err := queryTop(s.db, f, true, 10)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	toolsSum, err := queryTopSummary(s.db, f, false)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	cmdsSum, err := queryTopSummary(s.db, f, true)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	skills, err := querySkills(s.db, f, 10)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	skillSum, err := querySkillSummary(s.db, f)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	recent, _, err := querySessions(s.db, f, sessionOpts{limit: 6, sort: "updated_at"})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"version":          Version,
		"range":            map[string]any{"from": f.from, "to": f.to, "harness": f.harness, "project": f.project},
		"kpis":             k,
		"token_stats":      ts,
		"timing_stats":     tmg,
		"daily":            daily,
		"heatmap":          heatmap,
		"by_harness":       byHarness,
		"by_project":       byProject,
		"top_tools":        topTools,
		"top_commands":     topCommands,
		"tools_summary":    toolsSum,
		"commands_summary": cmdsSum,
		"skills":           skills,
		"skills_summary":   skillSum,
		"recent_sessions":  recent,
	})
}

// skillStat is one loaded skill: the skill name (stored in command_head of
// skill tool calls), how often it was loaded and in how many sessions.
type skillStat struct {
	Name     string `json:"name"`
	Count    int    `json:"count"`
	Sessions int    `json:"sessions"`
}

// querySkills returns the most-loaded skills in the filtered range. Skill
// invocations are stored as tool_call events with tool_name='skill' and the
// skill name in command_head (see the adapters).
func querySkills(d *db.DB, f filt, limit int) ([]skillStat, error) {
	where, args := f.eventWhere()
	rows, err := d.Query(`SELECT e.command_head, COUNT(*), COUNT(DISTINCT e.session_id)
		FROM unified_events e JOIN unified_sessions s ON s.id=e.session_id
		WHERE e.event_type='tool_call' AND e.tool_name='skill' AND e.command_head<>'' AND `+where+`
		GROUP BY e.command_head ORDER BY COUNT(*) DESC, e.command_head ASC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]skillStat, 0, 8)
	for rows.Next() {
		var st skillStat
		if err := rows.Scan(&st.Name, &st.Count, &st.Sessions); err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

// querySkillSummary returns distinct skill names and total loads in range.
func querySkillSummary(d *db.DB, f filt) (listSummary, error) {
	where, args := f.eventWhere()
	var out listSummary
	err := d.QueryRow(`SELECT COUNT(DISTINCT e.command_head), COUNT(*)
		FROM unified_events e JOIN unified_sessions s ON s.id=e.session_id
		WHERE e.event_type='tool_call' AND e.tool_name='skill' AND e.command_head<>'' AND `+where, args...).Scan(&out.Distinct, &out.Total)
	return out, err
}

// queryTopSummary returns distinct/total counts for the tool or command list.
func queryTopSummary(d *db.DB, f filt, commandMode bool) (listSummary, error) {
	where, args := f.eventWhere()
	col := "e.tool_name"
	if commandMode {
		col = "e.command_head"
		// Skill invocations carry the skill name in command_head, but they are
		// not shell commands (and have their own panel).
		where += " AND e.tool_name<>'skill'"
	}
	var out listSummary
	err := d.QueryRow(`SELECT COUNT(DISTINCT `+col+`), COUNT(*) FROM unified_events e
		JOIN unified_sessions s ON s.id=e.session_id
		WHERE e.event_type='tool_call' AND `+col+`<>'' AND `+where, args...).Scan(&out.Distinct, &out.Total)
	return out, err
}

// querySessionCountsV2 sums turns/steps and counts sessions carrying cache
// data (input + cache_read > 0).
func querySessionCountsV2(d *db.DB, f filt) (turns, steps, withCache int, err error) {
	where, args := f.sessionWhere()
	err = d.QueryRow(`SELECT COALESCE(SUM(s.turns_count),0), COALESCE(SUM(s.steps_count),0),
		COALESCE(SUM(CASE WHEN s.input_tokens + s.cache_read_tokens > 0 THEN 1 ELSE 0 END),0)
		FROM unified_sessions s WHERE `+where, args...).Scan(&turns, &steps, &withCache)
	return
}

// queryToolRunMS sums tool_result durations in ms. The guard is required:
// production data contains negative/absurd duration_ms; only 0..1 day per
// event is accepted.
func queryToolRunMS(d *db.DB, f filt) (float64, error) {
	where, args := f.eventWhere()
	var ms float64
	err := d.QueryRow(`SELECT COALESCE(SUM(CASE WHEN e.duration_ms BETWEEN 0 AND 86400000 THEN e.duration_ms ELSE 0 END),0)
		FROM unified_events e JOIN unified_sessions s ON s.id=e.session_id
		WHERE e.event_type='tool_result' AND `+where, args...).Scan(&ms)
	return ms, err
}

// queryToolRunByCategory sums guarded tool_result durations broken down by
// normalized tool name, so the Timing Stats donut can show per-category time
// (shell vs file read/edit/write vs search vs skill vs other). Same
// 0..1-day guard as queryToolRunMS; tool_result rows with no tool name are
// bucketed as "other". Always returns a non-nil slice (JSON [] on no rows).
func queryToolRunByCategory(d *db.DB, f filt) ([]toolRunCat, error) {
	where, args := f.eventWhere()
	out := make([]toolRunCat, 0, 8)
	rows, err := d.Query(`SELECT COALESCE(NULLIF(e.tool_name,''),'other') AS t,
			COALESCE(SUM(CASE WHEN e.duration_ms BETWEEN 0 AND 86400000 THEN e.duration_ms ELSE 0 END),0) AS ms
		FROM unified_events e JOIN unified_sessions s ON s.id=e.session_id
		WHERE e.event_type='tool_result' AND `+where+`
		GROUP BY t ORDER BY ms DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var tool string
		var ms float64
		if err := rows.Scan(&tool, &ms); err != nil {
			return nil, err
		}
		if s := ms / 1000; s > 0 {
			out = append(out, toolRunCat{Tool: tool, Seconds: s})
		}
	}
	return out, rows.Err()
}

// countPricedSessions counts sessions with a harness-provided cost or an
// explicitly priced model (pricing.Lookup ok, not the default fallback).
func (s *Server) countPricedSessions(f filt) (int, error) {
	where, args := f.sessionWhere()
	rows, err := s.db.Query(`SELECT s.model, s.cost_source='harness', COUNT(*)
		FROM unified_sessions s WHERE `+where+` GROUP BY s.model, s.cost_source='harness'`, args...)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	priced := 0
	for rows.Next() {
		var (
			model       string
			harnessCost int
			n           int
		)
		if err := rows.Scan(&model, &harnessCost, &n); err != nil {
			return 0, err
		}
		if _, ok := s.pricing.Lookup(model); harnessCost != 0 || ok {
			priced += n
		}
	}
	return priced, rows.Err()
}
