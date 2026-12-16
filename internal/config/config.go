// Package config loads and validates the application configuration.
//
// Precedence: built-in defaults < config JSON < environment variables < CLI flags.
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Source is an optional override for one harness data location. An empty Path
// means "auto-detect using the usual per-OS locations". Enabled nil means true.
type Source struct {
	Path    string `json:"path,omitempty"`
	Enabled *bool  `json:"enabled,omitempty"`
}

func (s Source) IsEnabled() bool { return s.Enabled == nil || *s.Enabled }

// Config is the runtime configuration. JSON tags match config.json.
type Config struct {
	Port        int    `json:"port"`
	DBPath      string `json:"db_path"`
	PricingPath string `json:"pricing_path"`
	Hermes      Source `json:"hermes"`
	OpenCode    Source `json:"opencode"`
	Claude      Source `json:"claude"`
	DeepSeek    Source `json:"deepseek"`
	DebounceMS  int    `json:"debounce_ms"`
}

const (
	defaultPort   = 9120
	defaultConfig = ".agent-context-insights/config.json"
)

// Default returns a configuration with all data sources enabled.
func Default() *Config {
	home, err := os.UserHomeDir()
	if err != nil {
		home = "."
	}
	root := filepath.Join(home, ".agent-context-insights")
	return &Config{
		Port:        defaultPort,
		DBPath:      filepath.Join(root, "insights.db"),
		PricingPath: filepath.Join(root, "pricing.json"),
		DebounceMS:  500,
	}
}

// Load reads path (if non-empty and exists) and applies environment overrides.
// If path is empty it looks for the default config file; a missing default is
// not an error. An explicitly provided missing config file is an error.
func Load(path string) (*Config, error) {
	c := Default()
	explicit := path != ""
	if path == "" {
		if env := os.Getenv("AGENT_CONTEXT_INSIGHTS_CONFIG"); env != "" {
			path = expandHome(env)
		} else if home, err := os.UserHomeDir(); err == nil {
			path = filepath.Join(home, defaultConfig)
		}
	}
	if path != "" {
		if _, err := os.Stat(path); err == nil {
			raw, err := os.ReadFile(path)
			if err != nil {
				return nil, fmt.Errorf("read config %s: %w", path, err)
			}
			if err := json.Unmarshal(raw, c); err != nil {
				return nil, fmt.Errorf("parse config %s: %w", path, err)
			}
		} else if explicit {
			return nil, fmt.Errorf("config %s: %w", path, err)
		}
	}
	if c.Port <= 0 || c.Port > 65535 {
		return nil, fmt.Errorf("invalid port %d", c.Port)
	}
	if c.DBPath == "" {
		c.DBPath = Default().DBPath
	}
	if c.PricingPath == "" {
		c.PricingPath = Default().PricingPath
	}
	if c.DebounceMS <= 0 {
		c.DebounceMS = 500
	}
	c.applyEnv()
	return c, nil
}

func (c *Config) applyEnv() {
	if v := os.Getenv("AGENT_CONTEXT_INSIGHTS_PORT"); v != "" {
		if p, err := strconv.Atoi(v); err == nil && p > 0 {
			c.Port = p
		}
	}
	if v := os.Getenv("AGENT_CONTEXT_INSIGHTS_DB"); v != "" {
		c.DBPath = expandHome(v)
	}
	if v := os.Getenv("AGENT_CONTEXT_INSIGHTS_PRICING"); v != "" {
		c.PricingPath = expandHome(v)
	}
	if v := os.Getenv("AGENT_CONTEXT_INSIGHTS_HERMES_PATH"); v != "" {
		c.Hermes.Path = expandHome(v)
	}
	if v := os.Getenv("AGENT_CONTEXT_INSIGHTS_OPENCODE_PATH"); v != "" {
		c.OpenCode.Path = expandHome(v)
	}
	if v := os.Getenv("AGENT_CONTEXT_INSIGHTS_CLAUDE_PATH"); v != "" {
		c.Claude.Path = expandHome(v)
	}
	if v := os.Getenv("AGENT_CONTEXT_INSIGHTS_DEEPSEEK_PATH"); v != "" {
		c.DeepSeek.Path = expandHome(v)
	}
	if v := os.Getenv("AGENT_CONTEXT_INSIGHTS_DEBOUNCE_MS"); v != "" {
		if d, err := strconv.Atoi(v); err == nil && d > 0 {
			c.DebounceMS = d
		}
	}
}

func expandHome(p string) string {
	if !strings.HasPrefix(p, "~") {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return p
	}
	if p == "~" {
		return home
	}
	return filepath.Join(home, p[2:])
}

// ConfigPath is useful for diagnostics/logs.
func ConfigPath() string {
	if v := os.Getenv("AGENT_CONTEXT_INSIGHTS_CONFIG"); v != "" {
		return expandHome(v)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, defaultConfig)
}
