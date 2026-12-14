// Package common holds shared read-only SQLite and JSON helpers for harness
// adapters. Adapters never write to harness databases.
package common

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// Result describes what a sync produced.
type Result struct {
	Files    int    `json:"files"`
	Sessions int    `json:"sessions"`
	Events   int    `json:"events"`
	Detail   string `json:"detail,omitempty"`
}

// ErrNotFound means the harness data path does not exist. It is not an error
// condition for the dashboard: the adapter is reported as offline/not installed.
var ErrNotFound = fmt.Errorf("harness data not found")

// OpenReadOnly opens a SQLite database read-only with a busy timeout. It is
// used exclusively for harness databases; the app's own DB uses db.Open.
func OpenReadOnly(path string) (*sql.DB, error) {
	dsn := "file:" + path + "?mode=ro&_pragma=busy_timeout(5000)"
	conn, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open %s read-only: %w", path, err)
	}
	conn.SetMaxOpenConns(1)
	if err := conn.Ping(); err != nil {
		conn.Close()
		return nil, fmt.Errorf("open %s read-only: %w", path, err)
	}
	// Belt and braces: modernc maps _pragma for some driver versions, and the
	// explicit pragma guarantees writers cannot make us block forever.
	if _, err := conn.Exec(`PRAGMA busy_timeout=5000`); err != nil {
		conn.Close()
		return nil, fmt.Errorf("set busy_timeout on %s: %w", path, err)
	}
	if _, err := conn.Exec(`PRAGMA query_only=ON`); err != nil {
		conn.Close()
		return nil, fmt.Errorf("set query_only on %s: %w", path, err)
	}
	return conn, nil
}

// Columns returns the set of columns in a table (empty map if absent).
func Columns(conn *sql.DB, table string) (map[string]bool, error) {
	rows, err := conn.Query(`PRAGMA table_info(` + quoteIdent(table) + `)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var cid, notNull, pk, typeName sql.NullInt64
		var name, ctype sql.NullString
		if err := rows.Scan(&cid, &name, &ctype, &notNull, &pk, &typeName); err != nil {
			return nil, err
		}
		out[name.String] = true
	}
	return out, rows.Err()
}

// TableExists reports whether a table or view exists.
func TableExists(conn *sql.DB, table string) (bool, error) {
	rows, err := conn.Query(`SELECT 1 FROM sqlite_master WHERE type IN ('table','view') AND name=?`, table)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	if !rows.Next() {
		return false, rows.Err()
	}
	return true, rows.Err()
}

// Row is a result set keyed by column name.
type Row map[string]any

// ReadRows loads a result set into []Row. Adapters use this for bounded
// session/part tables; large message streams are consumed with Rows instead.
func ReadRows(rows *sql.Rows) ([]Row, error) {
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	out := make([]Row, 0)
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		row := make(Row, len(cols))
		for i, c := range cols {
			row[c] = vals[i]
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// Rows iterates result rows as maps without loading them all.
func Rows(fn func(Row) error, rows *sql.Rows) error {
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return err
	}
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return err
		}
		row := make(Row, len(cols))
		for i, c := range cols {
			row[c] = vals[i]
		}
		if err := fn(row); err != nil {
			return err
		}
	}
	return rows.Err()
}

func Get(m Row, key string) any {
	if m == nil {
		return nil
	}
	return m[key]
}

func Str(m Row, key string) string {
	switch v := Get(m, key).(type) {
	case nil:
		return ""
	case string:
		return v
	case []byte:
		return string(v)
	case int64:
		return fmt.Sprintf("%d", v)
	case float64:
		return fmt.Sprintf("%g", v)
	default:
		return fmt.Sprintf("%v", v)
	}
}

func Int(m Row, key string) int {
	switch v := Get(m, key).(type) {
	case nil:
		return 0
	case int64:
		return int(v)
	case int:
		return v
	case float64:
		return int(v)
	case string:
		var n int
		_, _ = fmt.Sscanf(v, "%d", &n)
		return n
	case bool:
		if v {
			return 1
		}
	}
	return 0
}

func Float(m Row, key string) float64 {
	switch v := Get(m, key).(type) {
	case nil:
		return 0
	case int64:
		return float64(v)
	case float64:
		return v
	case string:
		var n float64
		_, _ = fmt.Sscanf(v, "%g", &n)
		return n
	case bool:
		if v {
			return 1
		}
	}
	return 0
}

// Seconds normalizes epoch seconds/milliseconds to Unix seconds.
func Seconds(m Row, key string) float64 {
	v := Float(m, key)
	if v > 1e11 { // milliseconds
		v /= 1000
	}
	return v
}

func Bool(m Row, key string) bool {
	switch v := Get(m, key).(type) {
	case bool:
		return v
	case int64:
		return v != 0
	case float64:
		return v != 0
	case string:
		return v == "1" || strings.EqualFold(v, "true") || strings.EqualFold(v, "yes")
	}
	return false
}

// ToolCall is one parsed assistant tool invocation.
type ToolCall struct {
	ID        string
	Name      string
	Arguments map[string]any
	Raw       string
}

func parseJSON(raw string) (map[string]any, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, fmt.Errorf("empty json")
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	var out map[string]any
	if err := dec.Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

// ParseToolCalls handles Hermes-style arrays of {"function":{"name","arguments"}}
// and OpenAI-style flat {"name","arguments"} objects. Arguments may be a JSON
// string or an object; both are normalized to map[string]any.
func ParseToolCalls(raw string) ([]ToolCall, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "null" {
		return nil, nil
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	var arr []json.RawMessage
	if err := dec.Decode(&arr); err != nil {
		// Maybe a single object, or plain text that is not a tool call array.
		var single map[string]any
		if err2 := json.Unmarshal([]byte(raw), &single); err2 != nil {
			return nil, fmt.Errorf("parse tool_calls: %w", err)
		}
		arr = []json.RawMessage{json.RawMessage(raw)}
		_ = single
	}
	out := make([]ToolCall, 0, len(arr))
	for _, item := range arr {
		var m map[string]any
		if err := json.Unmarshal(item, &m); err != nil {
			continue
		}
		name := ""
		if fn, ok := m["function"].(map[string]any); ok {
			name = StrAny(fn, "name")
			if a, ok := fn["arguments"]; ok {
				args := stringifyArgs(a)
				if parsed, err := parseJSON(args); err == nil {
					m["_args"] = parsed
				} else {
					m["_args"] = map[string]any{"raw": args}
				}
			}
		} else {
			name = StrAny(m, "name")
			if a, ok := m["arguments"]; ok {
				args := stringifyArgs(a)
				if parsed, err := parseJSON(args); err == nil {
					m["_args"] = parsed
				} else {
					m["_args"] = map[string]any{"raw": args}
				}
			}
		}
		if name == "" {
			continue
		}
		args, _ := m["_args"].(map[string]any)
		out = append(out, ToolCall{
			ID:        StrAny(m, "id"),
			Name:      name,
			Arguments: args,
			Raw:       string(item),
		})
	}
	return out, nil
}

func stringifyArgs(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case map[string]any:
		b, _ := json.Marshal(x)
		return string(b)
	default:
		return fmt.Sprintf("%v", x)
	}
}

func StrAny(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	switch v := m[key].(type) {
	case string:
		return v
	case float64:
		return fmt.Sprintf("%v", v)
	case int64:
		return fmt.Sprintf("%d", v)
	case json.Number:
		return v.String()
	}
	return ""
}

// SortRows orders rows by a numeric key descending, used for deterministic
// previews and aggregates.
func SortRows(rows []Row, key string) {
	sort.SliceStable(rows, func(i, j int) bool { return Float(rows[i], key) > Float(rows[j], key) })
}

func quoteIdent(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}
