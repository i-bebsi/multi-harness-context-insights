package api

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"math"
	"net/http"
	"os"
	"path/filepath"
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

// Version is the application version reported by /api/health, /api/version and the CLI.
// It is a var so the build can inject it via -ldflags -X internal/api.Version.
var Version = "1.0.0"

type Server struct {
	db          *db.DB
	reg         *adapters.Registry
	hub         *watcher.Hub
	pricing     *pricing.Pricing
	pricingPath string
	publicDir   string
}

func NewAPI(d *db.DB, reg *adapters.Registry, hub *watcher.Hub, p *pricing.Pricing, pricingPath string, publicDir string) http.Handler {
	s := &Server{db: d, reg: reg, hub: hub, pricing: p, pricingPath: pricingPath, publicDir: publicDir}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/health", s.handleHealth)
	mux.HandleFunc("/api/version", s.handleVersion)
	mux.HandleFunc("/api/overview", s.handleOverview)
	mux.HandleFunc("/api/overview-v2", s.handleOverviewV2)
	mux.HandleFunc("/api/sessions", s.handleSessions)
	mux.HandleFunc("/api/adapters/status", s.handleAdapterStatus)
	mux.HandleFunc("/api/pricing", s.handlePricingRequest)
	mux.HandleFunc("/api/pricing.csv", s.handlePricingCSV)
	mux.HandleFunc("/api/aigateway/status", s.handleAIGatewayStatus)
	mux.HandleFunc("/api/aigateway/models", s.handleAIGatewayModels)
	mux.HandleFunc("/api/aigateway/keyinfo", s.handleAIGatewayKeyInfo)
	mux.HandleFunc("/api/aigateway/health", s.handleAIGatewayKeyHealth)
	mux.HandleFunc("/api/aigateway/spend", s.handleAIGatewaySpend)
	mux.HandleFunc("/api/aigateway/logs", s.handleAIGatewayLogs)
	mux.HandleFunc("/api/aigateway/proxyhealth", s.handleAIGatewayProxyHealth)
	mux.HandleFunc("/api/aigateway/modelhealth", s.handleAIGatewayModelHealth)
	mux.HandleFunc("/api/events", s.handleEvents)
	mux.Handle("/public/", publicHandler(s.publicDir))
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

type usedModel struct {
	Model    string  `json:"model"`
	Sessions int     `json:"sessions"`
	Tokens   int64   `json:"tokens"`
	CostUSD  float64 `json:"cost_usd"`
	Priced   bool    `json:"priced"`
	Source   string  `json:"source"` // pricing | default
}

// pricingTableRow is one row of the pricing display table: the default pricing
// (docs/pricing - pricing.csv) merged with the most-used session models.
type pricingTableRow struct {
	Model      string  `json:"model"`
	Input      float64 `json:"input_per_mtok"`
	Output     float64 `json:"output_per_mtok"`
	CacheRead  float64 `json:"cache_read_per_mtok"`
	CacheWrite float64 `json:"cache_write_per_mtok"`
	Sessions   int     `json:"sessions"`
	Tokens     int64   `json:"tokens"`
	Priced     bool    `json:"priced"`
	Source     string  `json:"source"` // pricing | default
}

type pricingView struct {
	Default priceRow          `json:"default"`
	Models  []priceRow        `json:"models"`
	Used    []usedModel       `json:"used"`
	Table   []pricingTableRow `json:"table"`
}

func (s *Server) handlePricingRequest(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.handlePricing(w, r)
	case http.MethodPost:
		s.handlePricingUpload(w, r)
	default:
		w.Header().Set("Allow", "GET, POST")
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// handlePricing returns the effective price list plus the models used in the
// database, with counts and whether each uses an explicit price or fallback.
func (s *Server) handlePricing(w http.ResponseWriter, r *http.Request) {
	used, err := s.usedModels()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "load used models: "+err.Error())
		return
	}
	defaultPrice, models := s.pricing.Snapshot()
	table, err := s.pricingDisplayTable(used, models)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "build pricing table: "+err.Error())
		return
	}
	rows := make([]priceRow, 0, len(models))
	for name, p := range models {
		rows = append(rows, priceRow{
			Model:      name,
			Input:      p.Input,
			Output:     p.Output,
			CacheRead:  p.CacheRead,
			CacheWrite: p.CacheWrite,
		})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Model < rows[j].Model })
	writeJSON(w, http.StatusOK, pricingView{
		Default: priceRow{
			Model:      "default",
			Input:      defaultPrice.Input,
			Output:     defaultPrice.Output,
			CacheRead:  defaultPrice.CacheRead,
			CacheWrite: defaultPrice.CacheWrite,
		},
		Models: rows,
		Used:   used,
		Table:  table,
	})
}

// pricingDisplayTable builds the table shown on the Pricing tab: the default
// pricing table (docs/pricing - pricing.csv, in file order) merged with the
// five most-used session models. Used models already listed in the default
// table are annotated with their usage instead of being duplicated; rates
// always come from the effective table so uploads and pricing.json edits are
// reflected.
func (s *Server) pricingDisplayTable(used []usedModel, models map[string]pricing.ModelPrice) ([]pricingTableRow, error) {
	csvRows, err := pricing.DefaultCSVRows()
	if err != nil {
		return nil, err
	}
	usage := make(map[string]usedModel, len(used))
	for _, u := range used {
		usage[u.Model] = u
	}
	rows := make([]pricingTableRow, 0, len(csvRows)+5)
	listed := make(map[string]bool, len(csvRows)+5)
	for _, cr := range csvRows {
		row := pricingTableRow{
			Model:      cr.Model,
			Input:      cr.Price.Input,
			Output:     cr.Price.Output,
			CacheRead:  cr.Price.CacheRead,
			CacheWrite: cr.Price.CacheWrite,
			Priced:     true,
			Source:     "pricing",
		}
		if p, ok := models[cr.Model]; ok {
			row.Input, row.Output, row.CacheRead, row.CacheWrite = p.Input, p.Output, p.CacheRead, p.CacheWrite
		}
		if u, ok := usage[cr.Model]; ok {
			row.Sessions, row.Tokens = u.Sessions, u.Tokens
		}
		rows = append(rows, row)
		listed[cr.Model] = true
	}
	limit := 5
	if len(used) < limit {
		limit = len(used)
	}
	for _, u := range used[:limit] {
		if listed[u.Model] {
			continue
		}
		row := pricingTableRow{
			Model:    u.Model,
			Sessions: u.Sessions,
			Tokens:   u.Tokens,
			Priced:   u.Priced,
			Source:   u.Source,
		}
		p, ok := models[u.Model]
		if !ok {
			p, _ = s.pricing.Lookup(u.Model)
		}
		row.Input, row.Output, row.CacheRead, row.CacheWrite = p.Input, p.Output, p.CacheRead, p.CacheWrite
		rows = append(rows, row)
		listed[u.Model] = true
	}
	return rows, nil
}

func (s *Server) usedModels() ([]usedModel, error) {
	rows, err := s.db.Query(`
		SELECT model, COUNT(*), SUM(total_tokens), SUM(est_cost_usd)
		FROM unified_sessions
		GROUP BY model
		ORDER BY COUNT(*) DESC, model ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]usedModel, 0, 16)
	for rows.Next() {
		var (
			model    string
			sessions int
			tokens   int64
			cost     float64
		)
		if err := rows.Scan(&model, &sessions, &tokens, &cost); err != nil {
			return nil, err
		}
		_, priced := s.pricing.Lookup(model)
		source := "default"
		if priced {
			source = "pricing"
		}
		label := model
		if label == "" {
			label = "(blank)"
		}
		out = append(out, usedModel{
			Model:    label,
			Sessions: sessions,
			Tokens:   tokens,
			CostUSD:  cost,
			Priced:   priced,
			Source:   source,
		})
	}
	return out, rows.Err()
}

func (s *Server) pricingCSVRows(defaultPrice pricing.ModelPrice, models map[string]pricing.ModelPrice, used []usedModel) []pricing.CSVRow {
	rows := make([]pricing.CSVRow, 0, len(models)+len(used)+1)
	rows = append(rows, pricing.CSVRow{Model: "default", Price: defaultPrice, Source: "default"})
	configured := make(map[string]bool, len(models))
	for name, p := range models {
		rows = append(rows, pricing.CSVRow{Model: name, Price: p, Source: "pricing"})
		configured[name] = true
	}
	for _, u := range used {
		if configured[u.Model] {
			continue
		}
		price, ok := s.pricing.Lookup(u.Model)
		source := "fallback"
		if ok {
			source = "pricing"
		}
		rows = append(rows, pricing.CSVRow{Model: u.Model, Price: price, Source: source})
	}
	sort.Slice(rows[1:], func(i, j int) bool { return rows[i+1].Model < rows[j+1].Model })
	return rows
}

// handlePricingCSV exports the full effective table: the fallback row, every
// configured model, and every model used in the database (using the fallback
// price when it has no explicit entry).
func (s *Server) handlePricingCSV(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	defaultPrice, models := s.pricing.Snapshot()
	used, err := s.usedModels()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "load used models: "+err.Error())
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="pricing.csv"`)
	if err := pricing.WriteCSV(w, s.pricingCSVRows(defaultPrice, models, used)); err != nil {
		fmt.Fprintf(w, "error: %v\n", err)
	}
}

// handlePricingUpload merges a CSV into the active table, writes pricing.json
// atomically, and recalculates local estimates with the new rates.
func (s *Server) handlePricingUpload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	rows, err := pricing.ParseCSV(r.Body)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	oldDefault, oldModels := s.pricing.Snapshot()
	newDefault := oldDefault
	newModels := make(map[string]pricing.ModelPrice, len(oldModels)+len(rows))
	for name, p := range oldModels {
		newModels[name] = p
	}
	added, updated := 0, 0
	defaultChanged := false
	for _, row := range rows {
		if row.Model == "default" {
			if row.Price != oldDefault {
				newDefault = row.Price
				defaultChanged = true
			}
			continue
		}
		old, exists := oldModels[row.Model]
		if !exists {
			newModels[row.Model] = row.Price
			added++
		} else if old != row.Price {
			newModels[row.Model] = row.Price
			updated++
		}
	}
	if added == 0 && updated == 0 && !defaultChanged {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":              true,
			"added":           0,
			"updated":         0,
			"default_changed": false,
			"recalculated":    0,
			"recalc_error":    "",
		})
		return
	}
	if err := writePricingFile(s.pricingPath, newDefault, newModels); err != nil {
		writeErr(w, http.StatusInternalServerError, "write pricing.json: "+err.Error())
		return
	}
	s.pricing.Replace(newDefault, newModels)
	recalculated, recalcErr := s.recalculateCosts()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":              true,
		"added":           added,
		"updated":         updated,
		"default_changed": defaultChanged,
		"recalculated":    recalculated,
		"recalc_error":    recalcErr,
	})
}

func writePricingFile(path string, defaultPrice pricing.ModelPrice, models map[string]pricing.ModelPrice) error {
	if path == "" {
		return nil
	}
	payload := struct {
		Default pricing.ModelPrice            `json:"default"`
		Models  map[string]pricing.ModelPrice `json:"models"`
	}{Default: defaultPrice, Models: models}
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".pricing-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

// recalculateCosts rewrites estimated/unknown session costs with the active
// pricing. Harness-provided costs are left untouched.
func (s *Server) recalculateCosts() (int, string) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err.Error()
	}
	defer tx.Rollback()

	rows, err := tx.Query(`
		SELECT id, model, input_tokens, output_tokens, reasoning_tokens, cache_read_tokens, cache_write_tokens
		FROM unified_sessions
		WHERE cost_source IN ('estimated', 'unknown')`)
	if err != nil {
		return 0, err.Error()
	}
	type todo struct {
		id   string
		cost float64
	}
	todos := make([]todo, 0, 64)
	for rows.Next() {
		var (
			id         string
			model      string
			input      int
			output     int
			reasoning  int
			cacheRead  int
			cacheWrite int
		)
		if err := rows.Scan(&id, &model, &input, &output, &reasoning, &cacheRead, &cacheWrite); err != nil {
			rows.Close()
			return 0, err.Error()
		}
		cost, _ := s.pricing.Cost(model, input, output, reasoning, cacheRead, cacheWrite)
		todos = append(todos, todo{id: id, cost: cost})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err.Error()
	}
	rows.Close()
	for _, t := range todos {
		if _, err := tx.Exec(`UPDATE unified_sessions SET est_cost_usd=?, cost_source='estimated' WHERE id=?`, t.cost, t.id); err != nil {
			return 0, err.Error()
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err.Error()
	}
	return len(todos), ""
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
	// Always return an empty list (never JSON null) when there are no rows,
	// so by_project/by_harness stay [] and the frontend .length never crashes.
	out := make([]groupStat, 0, limit)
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
		// Skill invocations carry the skill name in command_head, but they are
		// not shell commands (and have their own panel).
		where += " AND e.tool_name<>'skill'"
	}
	rows, err := d.Query(`SELECT `+col+`, COUNT(*) FROM unified_events e
		JOIN unified_sessions s ON s.id=e.session_id
		WHERE e.event_type='tool_call' AND `+col+`<>'' AND `+where+`
		GROUP BY `+col+` ORDER BY COUNT(*) DESC, `+col+` LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	// Always return an empty list (never JSON null) when there are no rows.
	out := make([]countStat, 0, limit)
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
		"version":  Version,
		"sessions": sessions,
		"events":   events,
		"adapters": len(s.reg.Order()),
	})
}

// handleVersion returns a minimal {version} payload (used by the UI's About/Info modal).
func (s *Server) handleVersion(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"version": Version})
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

// publicHandler serves files from a disk directory (e.g. a built macOS .dmg)
// at /public/ so downloads work over the server (LAN) too, not just the embedded
// SPA. Forces Content-Disposition: attachment so the browser downloads.
func publicHandler(dir string) http.Handler {
	fileServer := http.FileServer(http.Dir(dir))
	return http.StripPrefix("/public/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Disposition", "attachment")
		fileServer.ServeHTTP(w, r)
	}))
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
