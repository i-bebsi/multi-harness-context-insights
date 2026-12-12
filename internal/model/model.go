// Package model defines the canonical, harness-neutral data model used by the
// collectors, the unified SQLite store and the API/web dashboard.
package model

// Session is one agent conversation, regardless of which harness produced it.
// All timestamps are Unix seconds (UTC, fractional when available).
type Session struct {
	ID                 string  `json:"id"`
	Harness            string  `json:"harness"`
	ExternalSessionID  string  `json:"external_session_id"`
	ProjectName        string  `json:"project_name"`
	Title              string  `json:"title"`
	Model              string  `json:"model"`
	StartedAt          float64 `json:"started_at"`
	UpdatedAt          float64 `json:"updated_at"`
	TurnsCount         int     `json:"turns_count"`
	StepsCount         int     `json:"steps_count"`
	InputTokens        int     `json:"input_tokens"`
	OutputTokens       int     `json:"output_tokens"`
	ReasoningTokens    int     `json:"reasoning_tokens"`
	CacheReadTokens    int     `json:"cache_read_tokens"`
	CacheWriteTokens   int     `json:"cache_write_tokens"`
	TotalTokens        int     `json:"total_tokens"`
	EstCostUSD         float64 `json:"est_cost_usd"`
	CostSource         string  `json:"cost_source"` // harness | estimated | unknown
	LastMessagePreview string  `json:"last_message_preview"`
	Archived           bool    `json:"archived"`

	// Aggregates from unified_events, filled in by the API layer.
	ToolCalls int `json:"tool_calls,omitempty"`
	Commands  int `json:"commands,omitempty"`
}

// Event is a normalized tool/command/interesting message. external_id is used
// for idempotent ingestion (empty values are allowed for full-replace adapters).
type Event struct {
	ID           int64  `json:"id,omitempty"`
	SessionID    string `json:"session_id"`
	Harness      string `json:"harness"`
	EventType    string `json:"event_type"` // tool_call | tool_result | command | message | note
	ToolName     string `json:"tool_name,omitempty"`
	CommandHead  string `json:"command_head,omitempty"`
	TokensDelta  int    `json:"tokens_delta,omitempty"`
	DurationMS   int    `json:"duration_ms,omitempty"`
	OccurredAt   float64 `json:"occurred_at"`
	SourceFile   string `json:"source_file,omitempty"`
	ExternalID   string `json:"external_id,omitempty"`
}