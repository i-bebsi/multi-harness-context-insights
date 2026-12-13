// Package normalize normalizes tool names across harnesses and extracts the
// primary command from shell tool arguments. It is intentionally conservative:
// unknown tools map to "other" rather than guessing.
package normalize

import (
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Canonical tool names used by the unified schema and dashboard.
const (
	ToolBash     = "bash"
	ToolRead     = "read"
	ToolEdit     = "edit"
	ToolWrite    = "write"
	ToolGrep     = "grep"
	ToolGlob     = "glob"
	ToolCompress = "compress"
	ToolTodo     = "todo"
	ToolSkill    = "skill"
	ToolOther    = "other"
)

var toolMap = map[string]string{
	// shell / execution
	"bash": ToolBash, "sh": ToolBash, "shell": ToolBash, "terminal": ToolBash,
	"exec": ToolBash, "command": ToolBash, "run_command": ToolBash, "bash_command": ToolBash,
	"computer": ToolBash, "container_exec": ToolBash,
	// file reads
	"read": ToolRead, "cat": ToolRead, "view": ToolRead, "open": ToolRead, "head": ToolRead,
	"read_file": ToolRead, "file_read": ToolRead,
	// edits
	"edit": ToolEdit, "patch": ToolEdit, "str_replace": ToolEdit, "str_replace_editor": ToolEdit,
	"apply_patch": ToolEdit, "edit_file": ToolEdit, "file_edit": ToolEdit,
	// writes
	"write": ToolWrite, "create": ToolWrite, "write_file": ToolWrite, "file_write": ToolWrite,
	// search
	"grep": ToolGrep, "search": ToolGrep, "ripgrep": ToolGrep, "rg": ToolGrep,
	"find_by_regex": ToolGrep, "code_search": ToolGrep,
	"glob": ToolGlob, "find": ToolGlob, "ls": ToolGlob, "list_files": ToolGlob,
	"file_search": ToolGlob,
	// compaction
	"compress": ToolCompress, "compact": ToolCompress, "context_compress": ToolCompress,
	"summarize": ToolCompress,
	// todo / planning
	"todowrite": ToolTodo, "todo_write": ToolTodo, "update_todos": ToolTodo,
	"task": ToolOther, "subagent": ToolOther, "agent": ToolOther, "exit": ToolOther,
	// skills
	"skill": ToolSkill, "skill_view": ToolSkill, "load_skill": ToolSkill,
}

// NormalizeTool maps vendor-specific tool names to the canonical set.
func NormalizeTool(name string) string {
	n := strings.TrimSpace(strings.ToLower(name))
	if n == "" {
		return ToolOther
	}
	// The exact name wins first: snake_case names like "skill_view" would
	// otherwise lose everything after the last underscore to the namespace
	// strip below.
	if mapped, ok := toolMap[n]; ok {
		return mapped
	}
	// Strip common prefixes/namespaces: "mcp__server__bash", "tools.bash".
	// Only "__" is a separator here — splitting on any underscore would turn
	// "mcp__x__skill_view" into "view" and lose snake_case tool names.
	if i := strings.LastIndex(n, "__"); i >= 0 {
		if mapped, ok := toolMap[n[i+2:]]; ok {
			return mapped
		}
	}
	if i := strings.LastIndexAny(n, ".:"); i >= 0 {
		if mapped, ok := toolMap[n[i+1:]]; ok {
			return mapped
		}
	}
	// Treat obvious variants before falling through.
	switch {
	case strings.HasPrefix(n, "bash") || strings.HasPrefix(n, "terminal"):
		return ToolBash
	case strings.HasPrefix(n, "read") || strings.HasPrefix(n, "cat"):
		return ToolRead
	case strings.HasPrefix(n, "edit") || strings.HasPrefix(n, "patch") || strings.HasPrefix(n, "str_replace"):
		return ToolEdit
	case strings.HasPrefix(n, "write"):
		return ToolWrite
	case strings.HasPrefix(n, "grep") || strings.HasPrefix(n, "rg"):
		return ToolGrep
	case strings.HasPrefix(n, "glob") || strings.HasPrefix(n, "find"):
		return ToolGlob
	case strings.HasPrefix(n, "compress"):
		return ToolCompress
	case strings.HasPrefix(n, "skill"):
		return ToolSkill
	}
	return ToolOther
}

// SkillNameFromInput extracts the skill name from a skill tool's arguments.
// Harnesses use different keys: Hermes sends {"name": "..."}, Claude Code
// sends {"skill": "..."} (older builds {"command": "..."}). Non-string or
// missing values yield "".
func SkillNameFromInput(args map[string]any) string {
	for _, key := range []string{"name", "skill", "command"} {
		v, ok := args[key]
		if !ok {
			continue
		}
		if s, ok := v.(string); ok {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

var shellTools = map[string]bool{
	ToolBash: true, "command": true, "shell": true, "terminal": true,
}

// IsShellTool reports whether a canonical tool executes a shell command.
func IsShellTool(tool string) bool {
	return shellTools[tool] || tool == "command" || tool == "shell" || tool == "terminal"
}

// commandPrefixes are wrappers to skip when identifying the real command.
var commandPrefixes = map[string]bool{
	"sudo": true, "env": true, "nohup": true, "time": true, "timeout": true,
	"command": true, "exec": true, "nice": true, "ionice": true, "doas": true,
	"stdbuf": true, "xargs": false, // xargs is a wrapper but its target varies
}

// headRe captures the first whitespace-separated token.
var headRe = regexp.MustCompile(`\S+`)

// CommandHead returns the primary command name (lowercased, base name) from a
// shell command string. Examples:
//
//	"python3 - <<'EOF' ..." -> "python3"
//	"git status --short"    -> "git"
//	"sudo -E grep -r x ."   -> "grep"
//	"/usr/bin/env node x.js" -> "node"
func CommandHead(command string) string {
	c := strings.TrimSpace(command)
	if c == "" {
		return ""
	}
	// Strip leading assignments: FOO=1 BAR=2 cmd ...
	fields := headRe.FindAllString(c, -1)
	if len(fields) == 0 {
		return ""
	}
	i := 0
	for i < len(fields) {
		f := fields[i]
		base := strings.Trim(filepath.Base(f), "'\"`")
		if strings.Contains(f, "=") && !strings.HasPrefix(f, "=") && !strings.HasPrefix(f, "(") {
			// VAR=value or VAR="a b"? tokenised, so treat as assignment.
			i++
			continue
		}
		// Launchers that only change how the real command is executed.
		switch base {
		case "sudo", "env", "command", "nohup", "time", "stdbuf":
			i++
			if base == "env" || base == "sudo" || base == "stdbuf" {
				// Skip options/assignments before the actual command.
				for i < len(fields) {
					next := fields[i]
					if strings.HasPrefix(next, "-") {
						i++
						continue
					}
					if strings.Contains(next, "=") && !strings.HasPrefix(next, "(") {
						i++
						continue
					}
					break
				}
			}
			continue
		}
		if commandPrefixes[f] && f != "xargs" {
			i++
			continue
		}
		break
	}
	if i >= len(fields) {
		return ""
	}
	cmd := fields[i]
	// Remove surrounding quotes and path components.
	cmd = strings.Trim(cmd, "'\"`")
	if cmd == "" {
		return ""
	}
	cmd = filepath.Base(cmd)
	// Common interpreter invocations with a shebang script as first arg still
	// report the interpreter (e.g. "bash script.sh" -> bash).
	return strings.ToLower(cmd)
}

// CommandHeadFromInput extracts a shell command from a tool input object. It
// handles the common key names used by Claude/OpenCode/Hermes.
func CommandHeadFromInput(input map[string]any) string {
	if input == nil {
		return ""
	}
	for _, k := range []string{"command", "cmd", "shell", "script", "command_line", "cmdline"} {
		if v, ok := input[k].(string); ok {
			if h := CommandHead(v); h != "" {
				return h
			}
		}
	}
	// Some tools nest the shell command (e.g. {shell:{command:...}}).
	for _, k := range []string{"shell", "exec", "terminal"} {
		if v, ok := input[k].(map[string]any); ok {
			if h := CommandHeadFromInput(v); h != "" {
				return h
			}
		}
	}
	return ""
}

// TopCommands returns the most frequent command heads, deterministically
// sorted (count desc, then name) for stable API responses.
func TopCommands(counts map[string]int, limit int) []string {
	items := make([]string, 0, len(counts))
	for k, v := range counts {
		if v > 0 && strings.TrimSpace(k) != "" {
			items = append(items, k)
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if counts[items[i]] != counts[items[j]] {
			return counts[items[i]] > counts[items[j]]
		}
		return items[i] < items[j]
	})
	if limit > 0 && len(items) > limit {
		items = items[:limit]
	}
	return items
}
