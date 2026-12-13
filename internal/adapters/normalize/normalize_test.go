package normalize

import "testing"

func TestNormalizeSkillTool(t *testing.T) {
	cases := map[string]string{
		"skill_view":         ToolSkill,
		"Skill":              ToolSkill,
		"load_skill":         ToolSkill,
		"skill":              ToolSkill,
		"mcp__x__skill_view": ToolSkill,
	}
	for in, want := range cases {
		if got := NormalizeTool(in); got != want {
			t.Errorf("NormalizeTool(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSkillNameFromInput(t *testing.T) {
	cases := []struct {
		in   map[string]any
		want string
	}{
		{map[string]any{"name": "hermes-agent"}, "hermes-agent"},
		{map[string]any{"skill": "ego-browser"}, "ego-browser"},
		{map[string]any{"command": "nl2sql"}, "nl2sql"},
		{map[string]any{"name": "  spaced  "}, "spaced"},
		{map[string]any{"name": 42}, ""},
		{map[string]any{}, ""},
	}
	for _, c := range cases {
		if got := SkillNameFromInput(c.in); got != c.want {
			t.Errorf("SkillNameFromInput(%v) = %q, want %q", c.in, got, c.want)
		}
	}
	if got := SkillNameFromInput(nil); got != "" {
		t.Errorf("SkillNameFromInput(nil) = %q, want empty", got)
	}
}
