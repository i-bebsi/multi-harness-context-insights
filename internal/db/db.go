// Package db owns the unified SQLite store (insights.db), its schema, and the
// idempotent write operations used by the adapters.
package db

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"agent-context-insights/internal/model"

	_ "modernc.org/sqlite"
)

// DB wraps the unified *sql.DB so adapter code can use named store methods.
type DB struct {
	*sql.DB
}

// SchemaVersion is stamped into PRAGMA user_version. Version 2 changed how
// skill invocations are recorded (their own "skill" events carrying the skill
// name), so databases older than 2 drop their ingest cursors and re-parse
// every source on the next sync to backfill the new events.
const SchemaVersion = 2

var schema = []string{
	`CREATE TABLE IF NOT EXISTS meta (
		key TEXT PRIMARY KEY,
		value TEXT NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS ingest_cursors (
		source TEXT PRIMARY KEY,
		kind TEXT NOT NULL DEFAULT '',
		path TEXT NOT NULL,
		byte_offset INTEGER NOT NULL DEFAULT 0,
		line_number INTEGER NOT NULL DEFAULT 0,
		size INTEGER NOT NULL DEFAULT 0,
		mtime REAL NOT NULL DEFAULT 0,
		inode INTEGER NOT NULL DEFAULT 0,
		updated_at REAL NOT NULL DEFAULT 0
	)`,
	`CREATE TABLE IF NOT EXISTS unified_sessions (
		id TEXT PRIMARY KEY,
		harness TEXT NOT NULL,
		external_session_id TEXT NOT NULL,
		project_name TEXT NOT NULL DEFAULT '',
		title TEXT NOT NULL DEFAULT '',
		model TEXT NOT NULL DEFAULT '',
		started_at REAL NOT NULL DEFAULT 0,
		updated_at REAL NOT NULL DEFAULT 0,
		turns_count INTEGER NOT NULL DEFAULT 0,
		steps_count INTEGER NOT NULL DEFAULT 0,
		input_tokens INTEGER NOT NULL DEFAULT 0,
		output_tokens INTEGER NOT NULL DEFAULT 0,
		reasoning_tokens INTEGER NOT NULL DEFAULT 0,
		cache_read_tokens INTEGER NOT NULL DEFAULT 0,
		cache_write_tokens INTEGER NOT NULL DEFAULT 0,
		total_tokens INTEGER NOT NULL DEFAULT 0,
		est_cost_usd REAL NOT NULL DEFAULT 0,
		cost_source TEXT NOT NULL DEFAULT 'unknown',
		last_message_preview TEXT NOT NULL DEFAULT '',
		archived INTEGER NOT NULL DEFAULT 0,
		UNIQUE(harness, external_session_id)
	)`,
	`CREATE INDEX IF NOT EXISTS idx_sessions_harness ON unified_sessions(harness, updated_at)`,
	`CREATE INDEX IF NOT EXISTS idx_sessions_project ON unified_sessions(project_name, updated_at)`,
	`CREATE INDEX IF NOT EXISTS idx_sessions_updated ON unified_sessions(updated_at)`,
	`CREATE TABLE IF NOT EXISTS unified_events (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		session_id TEXT NOT NULL,
		harness TEXT NOT NULL,
		event_type TEXT NOT NULL,
		tool_name TEXT NOT NULL DEFAULT '',
		command_head TEXT NOT NULL DEFAULT '',
		tokens_delta INTEGER NOT NULL DEFAULT 0,
		duration_ms INTEGER NOT NULL DEFAULT 0,
		occurred_at REAL NOT NULL DEFAULT 0,
		source_file TEXT NOT NULL DEFAULT '',
		external_id TEXT NOT NULL DEFAULT '',
		FOREIGN KEY(session_id) REFERENCES unified_sessions(id) ON DELETE CASCADE
	)`,
	`CREATE INDEX IF NOT EXISTS idx_events_session ON unified_events(session_id, occurred_at)`,
	`CREATE INDEX IF NOT EXISTS idx_events_time ON unified_events(occurred_at)`,
	`CREATE INDEX IF NOT EXISTS idx_events_tool ON unified_events(event_type, tool_name)`,
	`CREATE INDEX IF NOT EXISTS idx_events_cmd ON unified_events(event_type, command_head)`,
	`CREATE TABLE IF NOT EXISTS daily_rollups (
		day TEXT NOT NULL,
		harness TEXT NOT NULL,
		project_name TEXT NOT NULL,
		sessions INTEGER NOT NULL DEFAULT 0,
		input_tokens INTEGER NOT NULL DEFAULT 0,
		output_tokens INTEGER NOT NULL DEFAULT 0,
		reasoning_tokens INTEGER NOT NULL DEFAULT 0,
		cache_read_tokens INTEGER NOT NULL DEFAULT 0,
		cache_write_tokens INTEGER NOT NULL DEFAULT 0,
		total_tokens INTEGER NOT NULL DEFAULT 0,
		est_cost_usd REAL NOT NULL DEFAULT 0,
		tool_calls INTEGER NOT NULL DEFAULT 0,
		commands INTEGER NOT NULL DEFAULT 0,
		PRIMARY KEY (day, harness, project_name)
	)`,
	`CREATE TABLE IF NOT EXISTS sync_state (
		name TEXT PRIMARY KEY,
		path TEXT NOT NULL DEFAULT '',
		files INTEGER NOT NULL DEFAULT 0,
		sessions INTEGER NOT NULL DEFAULT 0,
		events INTEGER NOT NULL DEFAULT 0,
		last_sync REAL NOT NULL DEFAULT 0,
		last_error TEXT NOT NULL DEFAULT ''
	)`,
	`CREATE TABLE IF NOT EXISTS claude_file_totals (
		source_file TEXT NOT NULL,
		session_id TEXT NOT NULL,
		input_tokens INTEGER NOT NULL DEFAULT 0,
		output_tokens INTEGER NOT NULL DEFAULT 0,
		reasoning_tokens INTEGER NOT NULL DEFAULT 0,
		cache_read_tokens INTEGER NOT NULL DEFAULT 0,
		cache_write_tokens INTEGER NOT NULL DEFAULT 0,
		turns INTEGER NOT NULL DEFAULT 0,
		steps INTEGER NOT NULL DEFAULT 0,
		preview TEXT NOT NULL DEFAULT '',
		first_ts REAL NOT NULL DEFAULT 0,
		last_ts REAL NOT NULL DEFAULT 0,
		PRIMARY KEY (source_file, session_id)
	)`,
	`CREATE INDEX IF NOT EXISTS idx_claude_file_session ON claude_file_totals(session_id)`,
}

// Open creates the parent directory and insights.db (WAL + busy timeout) and
// applies migrations. It never modifies harness data.
func Open(path string) (*DB, error) {
	if path == "" {
		return nil, fmt.Errorf("empty database path")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create db directory: %w", err)
	}
	dsn := "file:" + path + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)"
	conn, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open insights db: %w", err)
	}
	conn.SetMaxOpenConns(1)
	if err := conn.Ping(); err != nil {
		conn.Close()
		return nil, fmt.Errorf("ping insights db: %w", err)
	}
	var storedVersion int
	if err := conn.QueryRow(`PRAGMA user_version`).Scan(&storedVersion); err == nil &&
		storedVersion > 0 && storedVersion < SchemaVersion {
		// Older schema: drop the ingest cursors so the next sync re-parses
		// every source (idempotent) and backfills events added since.
		if _, err := conn.Exec(`DELETE FROM ingest_cursors`); err != nil {
			conn.Close()
			return nil, fmt.Errorf("migrate cursors from v%d: %w", storedVersion, err)
		}
	}
	for _, stmt := range schema {
		if _, err := conn.Exec(stmt); err != nil {
			conn.Close()
			return nil, fmt.Errorf("migrate: %w", err)
		}
	}
	if _, err := conn.Exec(fmt.Sprintf("PRAGMA user_version = %d", SchemaVersion)); err != nil {
		conn.Close()
		return nil, fmt.Errorf("set schema version: %w", err)
	}
	return &DB{conn}, nil
}

// UpsertSession inserts or updates a session and keeps total_tokens derived.
func (d *DB) UpsertSession(s model.Session) error {
	if s.ID == "" {
		s.ID = s.Harness + ":" + s.ExternalSessionID
	}
	if s.TotalTokens == 0 {
		s.TotalTokens = s.InputTokens + s.OutputTokens + s.ReasoningTokens + s.CacheReadTokens + s.CacheWriteTokens
	}
	_, err := d.Exec(`INSERT INTO unified_sessions(
		id, harness, external_session_id, project_name, title, model,
		started_at, updated_at, turns_count, steps_count,
		input_tokens, output_tokens, reasoning_tokens, cache_read_tokens, cache_write_tokens,
		total_tokens, est_cost_usd, cost_source, last_message_preview, archived
	) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
	ON CONFLICT(id) DO UPDATE SET
		harness=excluded.harness,
		external_session_id=excluded.external_session_id,
		project_name=excluded.project_name,
		title=excluded.title,
		model=excluded.model,
		started_at=excluded.started_at,
		updated_at=excluded.updated_at,
		turns_count=excluded.turns_count,
		steps_count=excluded.steps_count,
		input_tokens=excluded.input_tokens,
		output_tokens=excluded.output_tokens,
		reasoning_tokens=excluded.reasoning_tokens,
		cache_read_tokens=excluded.cache_read_tokens,
		cache_write_tokens=excluded.cache_write_tokens,
		total_tokens=excluded.total_tokens,
		est_cost_usd=excluded.est_cost_usd,
		cost_source=excluded.cost_source,
		last_message_preview=excluded.last_message_preview,
		archived=excluded.archived`,
		s.ID, s.Harness, s.ExternalSessionID, s.ProjectName, s.Title, s.Model,
		s.StartedAt, s.UpdatedAt, s.TurnsCount, s.StepsCount,
		s.InputTokens, s.OutputTokens, s.ReasoningTokens, s.CacheReadTokens, s.CacheWriteTokens,
		s.TotalTokens, s.EstCostUSD, s.CostSource, s.LastMessagePreview, boolInt(s.Archived),
	)
	return err
}

// ReplaceSessionEvents deletes all events for a session and inserts the given
// set. Used by full-scan adapters (Hermes/OpenCode) so updates converge.
func (d *DB) ReplaceSessionEvents(sessionID string, events []model.Event) error {
	tx, err := d.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM unified_events WHERE session_id=?`, sessionID); err != nil {
		return err
	}
	if len(events) == 0 {
		return tx.Commit()
	}
	stmt, err := tx.Prepare(`INSERT INTO unified_events(
		session_id, harness, event_type, tool_name, command_head, tokens_delta,
		duration_ms, occurred_at, source_file, external_id
	) VALUES (?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, e := range events {
		if _, err := stmt.Exec(e.SessionID, e.Harness, e.EventType, e.ToolName, e.CommandHead,
			e.TokensDelta, e.DurationMS, e.OccurredAt, e.SourceFile, e.ExternalID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// InsertEvents appends events without deleting (Claude incremental reader).
func (d *DB) InsertEvents(events []model.Event) error {
	if len(events) == 0 {
		return nil
	}
	stmt, err := d.Prepare(`INSERT INTO unified_events(
		session_id, harness, event_type, tool_name, command_head, tokens_delta,
		duration_ms, occurred_at, source_file, external_id
	) VALUES (?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, e := range events {
		if _, err := stmt.Exec(e.SessionID, e.Harness, e.EventType, e.ToolName, e.CommandHead,
			e.TokensDelta, e.DurationMS, e.OccurredAt, e.SourceFile, e.ExternalID); err != nil {
			return err
		}
	}
	return nil
}

// DeleteEventsBySource removes events produced by one source file (used when a
// JSONL file is truncated/rotated so stale events cannot linger).
func (d *DB) DeleteEventsBySource(sourceFile string) error {
	_, err := d.Exec(`DELETE FROM unified_events WHERE source_file=?`, sourceFile)
	return err
}

// DeleteClaudeFile removes all derived state for one JSONL file.
func (d *DB) DeleteClaudeFile(sourceFile string) error {
	tx, err := d.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM unified_events WHERE source_file=?`, sourceFile); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM claude_file_totals WHERE source_file=?`, sourceFile); err != nil {
		return err
	}
	return tx.Commit()
}

type Cursor struct {
	Source     string  `json:"source"`
	Kind       string  `json:"kind"`
	Path       string  `json:"path"`
	ByteOffset int64   `json:"byte_offset"`
	LineNumber int     `json:"line_number"`
	Size       int64   `json:"size"`
	Mtime      float64 `json:"mtime"`
	Inode      uint64  `json:"inode"`
	UpdatedAt  float64 `json:"updated_at"`
}

func (d *DB) GetCursor(source string) (*Cursor, error) {
	var c Cursor
	var updated float64
	err := d.QueryRow(`SELECT source, kind, path, byte_offset, line_number, size, mtime, inode, updated_at
		FROM ingest_cursors WHERE source=?`, source).
		Scan(&c.Source, &c.Kind, &c.Path, &c.ByteOffset, &c.LineNumber, &c.Size, &c.Mtime, &c.Inode, &updated)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	c.UpdatedAt = updated
	return &c, nil
}

func (d *DB) PutCursor(c Cursor) error {
	_, err := d.Exec(`INSERT INTO ingest_cursors(
		source, kind, path, byte_offset, line_number, size, mtime, inode, updated_at
	) VALUES (?,?,?,?,?,?,?,?,?)
	ON CONFLICT(source) DO UPDATE SET
		kind=excluded.kind, path=excluded.path, byte_offset=excluded.byte_offset,
		line_number=excluded.line_number, size=excluded.size, mtime=excluded.mtime,
		inode=excluded.inode, updated_at=excluded.updated_at`,
		c.Source, c.Kind, c.Path, c.ByteOffset, c.LineNumber, c.Size, c.Mtime, c.Inode, c.UpdatedAt)
	return err
}

func (d *DB) DeleteCursor(source string) error {
	_, err := d.Exec(`DELETE FROM ingest_cursors WHERE source=?`, source)
	return err
}

// FileTotal is the per-file, per-session contribution used by the Claude Code
// incremental reader so appended lines can be summed without re-reading history.
type FileTotal struct {
	SourceFile       string
	SessionID        string
	InputTokens      int
	OutputTokens     int
	ReasoningTokens  int
	CacheReadTokens  int
	CacheWriteTokens int
	Turns            int
	Steps            int
	Preview          string
	FirstTS          float64
	LastTS           float64
}

// AddFileTotal adds one parsed file's contribution to an existing aggregate.
// When resetting a truncated file, callers should use ResetFileTotals first.
func (d *DB) AddFileTotal(ft FileTotal) error {
	srcFile, sessionID := ft.SourceFile, ft.SessionID
	tx, err := d.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var cur FileTotal
	err = tx.QueryRow(`SELECT input_tokens, output_tokens, reasoning_tokens, cache_read_tokens,
		cache_write_tokens, turns, steps, preview, first_ts, last_ts
		FROM claude_file_totals WHERE source_file=? AND session_id=?`,
		ft.SourceFile, ft.SessionID).
		Scan(&cur.InputTokens, &cur.OutputTokens, &cur.ReasoningTokens, &cur.CacheReadTokens,
			&cur.CacheWriteTokens, &cur.Turns, &cur.Steps, &cur.Preview, &cur.FirstTS, &cur.LastTS)
	if err == nil {
		cur.InputTokens += ft.InputTokens
		cur.OutputTokens += ft.OutputTokens
		cur.ReasoningTokens += ft.ReasoningTokens
		cur.CacheReadTokens += ft.CacheReadTokens
		cur.CacheWriteTokens += ft.CacheWriteTokens
		cur.Turns += ft.Turns
		cur.Steps += ft.Steps
		if ft.Preview != "" {
			cur.Preview = ft.Preview
		}
		if ft.FirstTS > 0 && (cur.FirstTS == 0 || ft.FirstTS < cur.FirstTS) {
			cur.FirstTS = ft.FirstTS
		}
		if ft.LastTS > cur.LastTS {
			cur.LastTS = ft.LastTS
		}
		ft = cur
		ft.SourceFile, ft.SessionID = srcFile, sessionID
	} else if err != sql.ErrNoRows {
		return err
	}
	_, err = tx.Exec(`INSERT INTO claude_file_totals(
		source_file, session_id, input_tokens, output_tokens, reasoning_tokens,
		cache_read_tokens, cache_write_tokens, turns, steps, preview, first_ts, last_ts
	) VALUES (?,?,?,?,?,?,?,?,?,?,?,?)
	ON CONFLICT(source_file, session_id) DO UPDATE SET
		input_tokens=excluded.input_tokens, output_tokens=excluded.output_tokens,
		reasoning_tokens=excluded.reasoning_tokens, cache_read_tokens=excluded.cache_read_tokens,
		cache_write_tokens=excluded.cache_write_tokens, turns=excluded.turns,
		steps=excluded.steps, preview=excluded.preview,
		first_ts=excluded.first_ts, last_ts=excluded.last_ts`,
		ft.SourceFile, ft.SessionID, ft.InputTokens, ft.OutputTokens, ft.ReasoningTokens,
		ft.CacheReadTokens, ft.CacheWriteTokens, ft.Turns, ft.Steps, ft.Preview,
		ft.FirstTS, ft.LastTS)
	if err != nil {
		return err
	}
	return tx.Commit()
}

// ResetFileTotals removes a file's contributions (truncation/rotation).
func (d *DB) ResetFileTotals(sourceFile string) error {
	_, err := d.Exec(`DELETE FROM claude_file_totals WHERE source_file=?`, sourceFile)
	return err
}

// RecomputeClaudeSession recalculates a session's aggregate tokens/turns from
// its per-file totals. Call after a file append or reset.
func (d *DB) RecomputeClaudeSession(sessionID string) error {
	_, err := d.Exec(`UPDATE unified_sessions SET
		input_tokens = COALESCE((SELECT SUM(input_tokens) FROM claude_file_totals WHERE session_id=?),0),
		output_tokens = COALESCE((SELECT SUM(output_tokens) FROM claude_file_totals WHERE session_id=?),0),
		reasoning_tokens = COALESCE((SELECT SUM(reasoning_tokens) FROM claude_file_totals WHERE session_id=?),0),
		cache_read_tokens = COALESCE((SELECT SUM(cache_read_tokens) FROM claude_file_totals WHERE session_id=?),0),
		cache_write_tokens = COALESCE((SELECT SUM(cache_write_tokens) FROM claude_file_totals WHERE session_id=?),0),
		total_tokens = input_tokens + output_tokens + reasoning_tokens + cache_read_tokens + cache_write_tokens,
		turns_count = COALESCE((SELECT SUM(turns) FROM claude_file_totals WHERE session_id=?),0),
		steps_count = COALESCE((SELECT SUM(steps) FROM claude_file_totals WHERE session_id=?),0),
		last_message_preview = COALESCE(
			(SELECT preview FROM claude_file_totals WHERE session_id=? AND preview!=''
			 ORDER BY last_ts DESC LIMIT 1), last_message_preview),
		started_at = COALESCE((SELECT MIN(first_ts) FROM claude_file_totals WHERE session_id=?), started_at),
		updated_at = COALESCE((SELECT MAX(last_ts) FROM claude_file_totals WHERE session_id=?), updated_at)
	WHERE id = 'claude-code:' || ?`, sessionID, sessionID, sessionID, sessionID, sessionID, sessionID, sessionID, sessionID, sessionID, sessionID, sessionID)
	if err != nil {
		return err
	}
	// SQLite's SET clause sees the old row, so recompute total_tokens from the
	// freshly updated component columns.
	_, err = d.Exec(`UPDATE unified_sessions SET
		total_tokens = input_tokens + output_tokens + reasoning_tokens + cache_read_tokens + cache_write_tokens
		WHERE id=?`, sessionID)
	return err
}

// GetSession loads a unified session by canonical ID.
func (d *DB) GetSession(id string) (model.Session, bool, error) {
	var s model.Session
	var archived int
	err := d.QueryRow(`SELECT id, harness, external_session_id, project_name, title, model,
		started_at, updated_at, turns_count, steps_count, input_tokens, output_tokens,
		reasoning_tokens, cache_read_tokens, cache_write_tokens, total_tokens, est_cost_usd,
		cost_source, last_message_preview, archived
		FROM unified_sessions WHERE id=?`, id).
		Scan(&s.ID, &s.Harness, &s.ExternalSessionID, &s.ProjectName, &s.Title, &s.Model,
			&s.StartedAt, &s.UpdatedAt, &s.TurnsCount, &s.StepsCount,
			&s.InputTokens, &s.OutputTokens, &s.ReasoningTokens, &s.CacheReadTokens, &s.CacheWriteTokens,
			&s.TotalTokens, &s.EstCostUSD, &s.CostSource, &s.LastMessagePreview, &archived)
	if err == sql.ErrNoRows {
		return model.Session{}, false, nil
	}
	if err != nil {
		return model.Session{}, false, err
	}
	s.Archived = archived != 0
	return s, true, nil
}

// UpdateCost replaces the stored cost for a session.
func (d *DB) UpdateCost(id string, cost float64, source string) error {
	_, err := d.Exec(`UPDATE unified_sessions SET est_cost_usd=?, cost_source=? WHERE id=?`, cost, source, id)
	return err
}

// AllCursors returns every ingest cursor (used to detect deleted JSONL files).
func (d *DB) AllCursors() ([]Cursor, error) {
	rows, err := d.Query(`SELECT source, kind, path, byte_offset, line_number, size, mtime, inode, updated_at
		FROM ingest_cursors ORDER BY source`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Cursor
	for rows.Next() {
		var c Cursor
		if err := rows.Scan(&c.Source, &c.Kind, &c.Path, &c.ByteOffset, &c.LineNumber, &c.Size, &c.Mtime, &c.Inode, &c.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// SessionIDsForFile returns sessions that have derived totals for a JSONL file.
func (d *DB) SessionIDsForFile(sourceFile string) ([]string, error) {
	rows, err := d.Query(`SELECT DISTINCT session_id FROM claude_file_totals WHERE source_file=? ORDER BY session_id`, sourceFile)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// DeleteSessionsNotInHarness removes unified sessions for a harness that the
// source no longer reports. Events cascade via foreign keys.
func (d *DB) DeleteSessionsNotInHarness(harness string, keep map[string]bool) error {
	rows, err := d.Query(`SELECT id FROM unified_sessions WHERE harness=?`, harness)
	if err != nil {
		return err
	}
	var stale []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		if !keep[id] && !keep[strings.TrimPrefix(id, harness+":")] {
			stale = append(stale, id)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, id := range stale {
		if _, err := d.Exec(`DELETE FROM unified_sessions WHERE id=?`, id); err != nil {
			return err
		}
	}
	return nil
}

// RebuildDailyRollups regenerates the aggregate table from sessions/events.
func (d *DB) RebuildDailyRollups() error {
	tx, err := d.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM daily_rollups`); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO daily_rollups(
		day, harness, project_name, sessions, input_tokens, output_tokens, reasoning_tokens,
		cache_read_tokens, cache_write_tokens, total_tokens, est_cost_usd, tool_calls, commands
	)
	SELECT date(started_at,'unixepoch') AS day, harness, project_name, COUNT(*), SUM(input_tokens),
		SUM(output_tokens), SUM(reasoning_tokens), SUM(cache_read_tokens), SUM(cache_write_tokens),
		SUM(total_tokens), SUM(est_cost_usd), 0, 0
	FROM unified_sessions GROUP BY day, harness, project_name`); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO daily_rollups(
		day, harness, project_name, tool_calls, commands
	)
	SELECT date(e.occurred_at,'unixepoch') AS day, e.harness, s.project_name,
		SUM(CASE WHEN e.event_type='tool_call' THEN 1 ELSE 0 END),
		SUM(CASE WHEN e.command_head!='' THEN 1 ELSE 0 END)
	FROM unified_events e JOIN unified_sessions s ON s.id=e.session_id
	GROUP BY day, e.harness, s.project_name
	ON CONFLICT(day,harness,project_name) DO UPDATE SET
		tool_calls=daily_rollups.tool_calls+excluded.tool_calls,
		commands=daily_rollups.commands+excluded.commands`); err != nil {
		return err
	}
	return tx.Commit()
}

type SyncState struct {
	Name      string  `json:"name"`
	Path      string  `json:"path"`
	Files     int     `json:"files"`
	Sessions  int     `json:"sessions"`
	Events    int     `json:"events"`
	LastSync  float64 `json:"last_sync"`
	LastError string  `json:"last_error"`
}

func (d *DB) SaveSyncState(s SyncState) error {
	_, err := d.Exec(`INSERT INTO sync_state(name,path,files,sessions,events,last_sync,last_error)
		VALUES (?,?,?,?,?,?,?)
		ON CONFLICT(name) DO UPDATE SET
			path=excluded.path, files=excluded.files, sessions=excluded.sessions,
			events=excluded.events, last_sync=excluded.last_sync, last_error=excluded.last_error`,
		s.Name, s.Path, s.Files, s.Sessions, s.Events, s.LastSync, s.LastError)
	return err
}

func (d *DB) Counts(harness string) (sessions, events int) {
	_ = d.QueryRow(`SELECT COUNT(*) FROM unified_sessions WHERE harness=?`, harness).Scan(&sessions)
	_ = d.QueryRow(`SELECT COUNT(*) FROM unified_events WHERE harness=?`, harness).Scan(&events)
	return
}

// Now returns current Unix seconds.
func Now() float64 { return float64(time.Now().Unix()) }

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
