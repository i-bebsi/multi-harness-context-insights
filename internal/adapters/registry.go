// Package adapters defines the harness adapter contract and the registry that
// resolves, syncs and reports on each source.
package adapters

import (
	"context"
	"errors"
	"time"

	"agent-context-insights/internal/adapters/claudecode"
	"agent-context-insights/internal/adapters/common"
	"agent-context-insights/internal/adapters/dsh"
	"agent-context-insights/internal/adapters/hermes"
	"agent-context-insights/internal/adapters/opencode"
	"agent-context-insights/internal/config"
	"agent-context-insights/internal/db"
	"agent-context-insights/internal/paths"
	"agent-context-insights/internal/pricing"
)

// Result is the sync result reported by adapters and the API.
type Result = common.Result

// Adapter is implemented by each harness reader.
type Adapter interface {
	Name() string
	Label() string
	Resolve(override string) []paths.Candidate
	Sync(ctx context.Context, database *db.DB, p *pricing.Pricing, override string) (Result, error)
}

// ErrDisabled is returned when a harness is disabled in configuration.
var ErrDisabled = errors.New("adapter disabled")

// AdapterStatus is exposed by GET /api/adapters/status.
type AdapterStatus struct {
	Name       string            `json:"name"`
	Label      string            `json:"label"`
	Enabled    bool              `json:"enabled"`
	Found      bool              `json:"found"`
	Path       string            `json:"path,omitempty"`
	Paths      []paths.Candidate `json:"paths"`
	LastSync   float64           `json:"last_sync"`
	LastError  string            `json:"last_error,omitempty"`
	Sessions   int               `json:"sessions"`
	Events     int               `json:"events"`
	Files      int               `json:"files"`
	Detail     string            `json:"detail,omitempty"`
	Configured string            `json:"configured,omitempty"`
}

// Registry holds one adapter per supported harness and syncs them read-only.
type Registry struct {
	cfg      *config.Config
	pricing  *pricing.Pricing
	db       *db.DB
	env      paths.Env
	hermes   *hermes.Adapter
	opencode *opencode.Adapter
	claude   *claudecode.Adapter
	deepseek *dsh.Adapter
	order    []string
}

func NewRegistry(cfg *config.Config, p *pricing.Pricing, d *db.DB) *Registry {
	r := &Registry{
		cfg:      cfg,
		pricing:  p,
		db:       d,
		env:      paths.DetectEnv(),
		hermes:   hermes.New(),
		opencode: opencode.New(),
		claude:   claudecode.New(),
		deepseek: dsh.New(),
	}
	r.order = []string{"hermes", "opencode", "claude-code", "deepseek"}
	return r
}

func (r *Registry) adapter(name string) (Adapter, error) {
	switch name {
	case "hermes":
		return r.hermes, nil
	case "opencode":
		return r.opencode, nil
	case "claude-code":
		return r.claude, nil
	case "deepseek":
		return r.deepseek, nil
	}
	return nil, errors.New("unknown adapter: " + name)
}

func (r *Registry) override(name string) string {
	switch name {
	case "hermes":
		return r.cfg.Hermes.Path
	case "opencode":
		return r.cfg.OpenCode.Path
	case "claude-code":
		return r.cfg.Claude.Path
	case "deepseek":
		return r.cfg.DeepSeek.Path
	}
	return ""
}

func (r *Registry) enabled(name string) bool {
	switch name {
	case "hermes":
		return r.cfg.Hermes.IsEnabled()
	case "opencode":
		return r.cfg.OpenCode.IsEnabled()
	case "claude-code":
		return r.cfg.Claude.IsEnabled()
	case "deepseek":
		return r.cfg.DeepSeek.IsEnabled()
	}
	return false
}

func (r *Registry) primaryPath(name string) string {
	a, err := r.adapter(name)
	if err != nil {
		return ""
	}
	p, _ := paths.Primary(a.Resolve(r.override(name)))
	return p
}

// Order returns the stable adapter order (hermes, opencode, claude-code, deepseek).
func (r *Registry) Order() []string { return append([]string(nil), r.order...) }

// Enabled reports whether a harness is enabled in configuration.
func (r *Registry) Enabled(name string) bool { return r.enabled(name) }

// Candidates returns the configured data locations for a harness.
func (r *Registry) Candidates(name string) []paths.Candidate {
	a, err := r.adapter(name)
	if err != nil {
		return nil
	}
	return a.Resolve(r.override(name))
}

func (r *Registry) counts(name string) (int, int) {
	if r.db == nil {
		return 0, 0
	}
	var s, e int
	_ = r.db.QueryRow(`SELECT COUNT(*) FROM unified_sessions WHERE harness=?`, name).Scan(&s)
	_ = r.db.QueryRow(`SELECT COUNT(*) FROM unified_events WHERE harness=?`, name).Scan(&e)
	return s, e
}

func (r *Registry) saveStatus(name, path string, files, sessions, events int, lastSync float64, errMsg string) error {
	if r.db == nil {
		return nil
	}
	_, err := r.db.Exec(`INSERT INTO sync_state(name,path,files,sessions,events,last_sync,last_error)
		VALUES (?,?,?,?,?,?,?)
		ON CONFLICT(name) DO UPDATE SET
			path=excluded.path, files=excluded.files, sessions=excluded.sessions,
			events=excluded.events, last_sync=excluded.last_sync, last_error=excluded.last_error`,
		name, path, files, sessions, events, lastSync, errMsg)
	return err
}

// SyncOne runs one adapter and persists its status. ErrNotFound is returned
// when the harness is not installed (a normal, non-fatal condition).
func (r *Registry) SyncOne(ctx context.Context, name string) (Result, error) {
	a, err := r.adapter(name)
	if err != nil {
		return Result{}, err
	}
	if !r.enabled(name) {
		return Result{}, ErrDisabled
	}
	res, err := a.Sync(ctx, r.db, r.pricing, r.override(name))
	if err != nil {
		msg := err.Error()
		if errors.Is(err, common.ErrNotFound) {
			msg = "not found"
		}
		_ = r.saveStatus(name, r.primaryPath(name), 0, 0, 0, 0, msg)
		return res, err
	}
	s, e := r.counts(name)
	_ = r.saveStatus(name, r.primaryPath(name), res.Files, s, e, float64(time.Now().Unix()), "")
	return res, nil
}

// SyncAll syncs every enabled adapter and returns per-adapter results. A
// missing/erroring harness does not prevent the others from syncing.
func (r *Registry) SyncAll(ctx context.Context) map[string]Result {
	out := make(map[string]Result, len(r.order))
	for _, name := range r.order {
		if !r.enabled(name) {
			continue
		}
		res, err := r.SyncOne(ctx, name)
		if err != nil && !errors.Is(err, common.ErrNotFound) && !errors.Is(err, ErrDisabled) {
			continue
		}
		out[name] = res
	}
	return out
}

// Status returns current adapter health, path candidates and live counts.
func (r *Registry) Status(ctx context.Context) []AdapterStatus {
	out := make([]AdapterStatus, 0, len(r.order))
	for _, name := range r.order {
		a, err := r.adapter(name)
		if err != nil {
			continue
		}
		st := AdapterStatus{Name: a.Name(), Label: a.Label(), Enabled: r.enabled(name)}
		cands := a.Resolve(r.override(name))
		st.Paths = cands
		primary, found := paths.Primary(cands)
		st.Path = primary
		st.Found = found
		st.Configured = r.override(name)
		if !r.enabled(name) {
			st.Detail = "disabled in config"
			out = append(out, st)
			continue
		}
		if !found {
			st.Detail = "not installed or path not found"
			out = append(out, st)
			continue
		}
		var ss db.SyncState
		err = r.db.QueryRow(`SELECT name,path,files,sessions,events,last_sync,last_error FROM sync_state WHERE name=?`, name).
			Scan(&ss.Name, &ss.Path, &ss.Files, &ss.Sessions, &ss.Events, &ss.LastSync, &ss.LastError)
		if err == nil {
			st.Files = ss.Files
			st.LastSync = ss.LastSync
			st.LastError = ss.LastError
		}
		st.Sessions, st.Events = r.counts(name)
		if st.LastSync == 0 {
			st.Detail = "not synced yet"
		} else if st.LastError != "" {
			st.Detail = st.LastError
		}
		out = append(out, st)
	}
	return out
}
