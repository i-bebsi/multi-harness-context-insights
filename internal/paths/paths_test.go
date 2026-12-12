package paths

import (
	"os"
	"path/filepath"
	"testing"
)

func hasPath(cands []Candidate, want string) bool {
	for _, c := range cands {
		if c.Path == want {
			return true
		}
	}
	return false
}

func TestResolveLinux(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".hermes", "profiles", "p1"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".hermes", "state.db"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".hermes", "profiles", "p1", "state.db"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	e := Env{Home: home, XDGDataHome: filepath.Join(home, ".local", "share"), GOOS: "linux"}

	hermes := ResolveHermes(e, "")
	if !hasPath(hermes, filepath.Join(home, ".hermes", "state.db")) {
		t.Fatalf("hermes default missing: %v", hermes)
	}
	if !hasPath(hermes, filepath.Join(home, ".hermes", "profiles", "p1", "state.db")) {
		t.Fatalf("hermes profile missing: %v", hermes)
	}
	if primary, ok := Primary(hermes); !ok || primary != filepath.Join(home, ".hermes", "state.db") {
		t.Fatalf("hermes primary = %q, %v", primary, ok)
	}

	opencode := ResolveOpenCode(e, "")
	wantOC := filepath.Join(home, ".local", "share", "opencode", "opencode.db")
	if !hasPath(opencode, wantOC) {
		t.Fatalf("opencode default missing: %v", opencode)
	}

	claude := ResolveClaude(e, "")
	wantCC := filepath.Join(home, ".claude", "projects")
	if !hasPath(claude, wantCC) {
		t.Fatalf("claude default missing: %v", claude)
	}
}

func TestResolveWindowsAndDarwin(t *testing.T) {
	eWin := Env{
		Home:          `C:\Users\u`,
		LocalAppData:  `C:\Users\u\AppData\Local`,
		UserProfile:   `C:\Users\u`,
		GOOS:          "windows",
	}
	hermes := ResolveHermes(eWin, "")
	if !hasPath(hermes, filepath.Join(`C:\Users\u\AppData\Local`, "hermes", "state.db")) {
		t.Fatalf("windows hermes missing: %v", hermes)
	}
	opencode := ResolveOpenCode(eWin, "")
	if !hasPath(opencode, filepath.Join(`C:\Users\u`, ".local", "share", "opencode", "opencode.db")) {
		t.Fatalf("windows opencode missing: %v", opencode)
	}
	claude := ResolveClaude(eWin, "")
	if !hasPath(claude, filepath.Join(`C:\Users\u`, ".claude", "projects")) {
		t.Fatalf("windows claude missing: %v", claude)
	}

	eDarwin := Env{Home: "/Users/u", GOOS: "darwin"}
	opencode = ResolveOpenCode(eDarwin, "")
	if !hasPath(opencode, "/Users/u/Library/Application Support/opencode/opencode.db") {
		t.Fatalf("darwin opencode missing: %v", opencode)
	}
	claude = ResolveClaude(eDarwin, "")
	if !hasPath(claude, "/Users/u/.claude/projects") {
		t.Fatalf("darwin claude missing: %v", claude)
	}
}

func TestOverrideAndMissingDoNotPanic(t *testing.T) {
	root := t.TempDir()
	hermesDB := filepath.Join(root, "custom.db")
	if err := os.WriteFile(hermesDB, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	ocDB := filepath.Join(root, "oc.db")
	if err := os.WriteFile(ocDB, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	claudeDir := filepath.Join(root, "projects")
	if err := os.MkdirAll(claudeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	e := Env{Home: root, GOOS: "linux"}

	if primary, ok := Primary(ResolveHermes(e, hermesDB)); !ok || primary != hermesDB {
		t.Fatalf("hermes override primary = %q, %v", primary, ok)
	}
	if primary, ok := Primary(ResolveOpenCode(e, ocDB)); !ok || primary != ocDB {
		t.Fatalf("opencode override primary = %q, %v", primary, ok)
	}
	if primary, ok := Primary(ResolveClaude(e, claudeDir)); !ok || primary != claudeDir {
		t.Fatalf("claude override primary = %q, %v", primary, ok)
	}

	// Missing overrides should still return candidates without panicking.
	missing := filepath.Join(root, "missing.db")
	cands := ResolveHermes(e, missing)
	if len(cands) == 0 {
		t.Fatalf("expected candidates even for missing override")
	}
	if _, ok := Primary(cands); ok {
		// A missing override should not be the primary if no default exists.
		t.Fatalf("expected no primary for missing-only source, got %q", cands[0].Path)
	}
}