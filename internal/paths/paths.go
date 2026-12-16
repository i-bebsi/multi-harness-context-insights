// Package paths resolves harness data locations for macOS, Windows and Linux.
//
// Resolution never panics and never requires a harness to be installed: callers
// receive a list of candidates with an Exists flag. Config overrides are
// supported through config.Source.Path (a file, or a directory for Claude Code).
package paths

import (
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// Env holds the ambient environment values needed for resolution. It is a
// struct (instead of reading os.Getenv directly) so resolution logic can be
// unit-tested for every GOOS on any build host.
type Env struct {
	Home             string
	LocalAppData     string
	UserProfile      string
	XDGDataHome      string
	HermesHome       string
	ClaudeConfigDir  string
	OpenCodeDataHome string
	DSHHome          string
	GOOS             string
}

// DetectEnv captures the current process environment.
func DetectEnv() Env {
	home, _ := os.UserHomeDir()
	e := Env{
		Home:             home,
		XDGDataHome:      os.Getenv("XDG_DATA_HOME"),
		HermesHome:       os.Getenv("HERMES_HOME"),
		ClaudeConfigDir:  os.Getenv("CLAUDE_CONFIG_DIR"),
		OpenCodeDataHome: os.Getenv("OPENCODE_DATA_HOME"),
		DSHHome:          os.Getenv("DSH_HOME"),
		GOOS:             runtime.GOOS,
	}
	if v := os.Getenv("LOCALAPPDATA"); v != "" {
		e.LocalAppData = v
	}
	if v := os.Getenv("USERPROFILE"); v != "" {
		e.UserProfile = v
	}
	if e.HermesHome == "" {
		if e.GOOS == "windows" && e.LocalAppData != "" {
			e.HermesHome = filepath.Join(e.LocalAppData, "hermes")
		} else {
			e.HermesHome = filepath.Join(home, ".hermes")
		}
	}
	return e
}

// Candidate is one resolved location. Exists is false when the harness (or the
// directory) is not installed; that is normal and must not be treated as an
// error by the dashboard.
type Candidate struct {
	Path   string `json:"path"`
	Exists bool   `json:"exists"`
	IsDir  bool   `json:"is_dir"`
	Source string `json:"source"` // default | env | config
}

func (c Candidate) clean() string {
	return strings.TrimSuffix(c.Path, string(filepath.Separator))
}

// ResolveHermes returns state.db locations, including per-profile databases.
// Windows: %LOCALAPPDATA%\hermes\state.db. macOS/Linux: ~/.hermes/state.db or
// $HERMES_HOME/state.db, plus <root>/profiles/*/state.db.
func ResolveHermes(e Env, override string) []Candidate {
	var out []Candidate
	add := func(path, source string, isDir bool) {
		if path == "" {
			return
		}
		out = append(out, Candidate{Path: path, Exists: pathExists(path), IsDir: isDir, Source: source})
	}
	if override != "" {
		if e.GOOS == "windows" || strings.HasSuffix(strings.ToLower(override), ".db") || isFile(override) {
			add(override, "config", false)
		} else {
			for _, p := range []string{filepath.Join(override, "state.db"), filepath.Join(override, "profiles", "default", "state.db")} {
				add(p, "config", false)
			}
			add(override, "config", true)
		}
		return out
	}

	roots := []string{e.HermesHome}
	if e.HermesHome == "" {
		if e.GOOS == "windows" && e.LocalAppData != "" {
			roots = []string{filepath.Join(e.LocalAppData, "hermes")}
		} else {
			roots = []string{filepath.Join(e.Home, ".hermes")}
		}
	}
	if e.GOOS == "windows" && e.LocalAppData != "" {
		alt := filepath.Join(e.LocalAppData, "hermes")
		if alt != e.HermesHome {
			roots = append(roots, alt)
		}
	}
	seen := map[string]bool{}
	for _, root := range roots {
		for _, p := range []string{
			filepath.Join(root, "state.db"),
			filepath.Join(root, "profiles", "default", "state.db"),
		} {
			if !seen[p] {
				seen[p] = true
				add(p, "default", false)
			}
		}
		matches, _ := filepath.Glob(filepath.Join(root, "profiles", "*", "state.db"))
		sort.Strings(matches)
		for _, p := range matches {
			if !seen[p] {
				seen[p] = true
				add(p, "default", false)
			}
		}
	}
	return out
}

// ResolveOpenCode returns opencode.db locations per PRD section 2.
func ResolveOpenCode(e Env, override string) []Candidate {
	var out []Candidate
	add := func(path, source string) {
		out = append(out, Candidate{Path: path, Exists: pathExists(path), IsDir: false, Source: source})
	}
	if override != "" {
		if isFile(override) || strings.HasSuffix(strings.ToLower(override), ".db") {
			add(override, "config")
		} else {
			add(filepath.Join(override, "opencode.db"), "config")
		}
		return out
	}
	var roots []string
	if e.OpenCodeDataHome != "" {
		roots = append(roots, filepath.Join(e.OpenCodeDataHome, "opencode"))
	}
	switch e.GOOS {
	case "darwin":
		roots = append(roots, filepath.Join(e.Home, "Library", "Application Support", "opencode"))
		fallthrough
	case "linux":
		xdg := e.XDGDataHome
		if xdg == "" {
			xdg = filepath.Join(e.Home, ".local", "share")
		}
		roots = append(roots, filepath.Join(xdg, "opencode"))
	case "windows":
		base := e.UserProfile
		if base == "" {
			base = e.Home
		}
		roots = append(roots, filepath.Join(base, ".local", "share", "opencode"))
	}
	seen := map[string]bool{}
	for _, r := range roots {
		p := filepath.Join(r, "opencode.db")
		if !seen[p] {
			seen[p] = true
			add(p, "default")
		}
	}
	return out
}

// ResolveClaude returns the project directories containing .jsonl transcripts.
// $CLAUDE_CONFIG_DIR/projects/ is preferred when set; otherwise
// ~/.claude/projects (and %USERPROFILE%\.claude\projects on Windows).
func ResolveClaude(e Env, override string) []Candidate {
	var out []Candidate
	add := func(path, source string) {
		out = append(out, Candidate{Path: path, Exists: pathExists(path), IsDir: true, Source: source})
	}
	if override != "" {
		if isDir(override) {
			add(override, "config")
		} else {
			add(filepath.Dir(override), "config")
		}
		return out
	}
	roots := []string{}
	if e.ClaudeConfigDir != "" {
		roots = append(roots, filepath.Join(e.ClaudeConfigDir, "projects"), e.ClaudeConfigDir)
	}
	home := e.Home
	if e.GOOS == "windows" && e.UserProfile != "" {
		home = e.UserProfile
	}
	roots = append(roots, filepath.Join(home, ".claude", "projects"))
	seen := map[string]bool{}
	for _, r := range roots {
		if seen[r] {
			continue
		}
		seen[r] = true
		add(r, "default")
	}
	return out
}

// Primary returns the first existing candidate, or the first candidate when
// nothing exists (so status output can show the expected path).
func Primary(cands []Candidate) (string, bool) {
	for _, c := range cands {
		if c.Exists {
			return c.Path, true
		}
	}
	if len(cands) > 0 {
		return cands[0].Path, false
	}
	return "", false
}

func pathExists(p string) bool {
	if p == "" {
		return false
	}
	_, err := os.Stat(p)
	return err == nil
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// ResolveDeepSeek returns DeepSeek Harness session roots. DeepSeek Harness
// ("dsh") stores one session file per session under $DSH_HOME/sessions (default
// ~/.dsh/sessions), grouped by workspace subdirectory. An override may point at
// the sessions root or at a single transcript file.
func ResolveDeepSeek(e Env, override string) []Candidate {
	var out []Candidate
	add := func(path, source string) {
		if path == "" {
			return
		}
		out = append(out, Candidate{Path: path, Exists: pathExists(path), IsDir: isDir(path), Source: source})
	}
	if override != "" {
		add(override, "config")
		return out
	}
	root := e.DSHHome
	if root == "" {
		root = filepath.Join(e.Home, ".dsh", "sessions")
	}
	add(root, "default")
	return out
}
