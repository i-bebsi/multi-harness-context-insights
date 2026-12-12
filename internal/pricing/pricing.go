// Package pricing estimates USD cost from token counts using an editable JSON
// price table. Harness-provided costs always take precedence.
package pricing

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// ModelPrice is per 1,000,000 tokens.
type ModelPrice struct {
	Input      float64 `json:"input_per_mtok"`
	Output     float64 `json:"output_per_mtok"`
	CacheRead  float64 `json:"cache_read_per_mtok"`
	CacheWrite float64 `json:"cache_write_per_mtok"`
}

// Pricing is the on-disk/on-memory price table.
type Pricing struct {
	Default ModelPrice            `json:"default"`
	Models  map[string]ModelPrice `json:"models"`

	mu sync.RWMutex
}

// DefaultPricing returns a conservative built-in table so the app works before
// the user edits pricing.json. Free/open models are zero; commercial models
// use representative published list prices (USD per MTok).
func DefaultPricing() *Pricing {
	return &Pricing{
		Default: ModelPrice{Input: 1, Output: 3, CacheRead: 0.1, CacheWrite: 1.25},
		Models: map[string]ModelPrice{
			"upstage/solar-mini-4-5:free": {Input: 0, Output: 0, CacheRead: 0, CacheWrite: 0},
			"deepseek-v4.1-flash-free":    {Input: 0, Output: 0, CacheRead: 0, CacheWrite: 0},
			"claude-sonnet-4-5":           {Input: 3, Output: 15, CacheRead: 0.3, CacheWrite: 3.75},
			"claude-opus-4-5":             {Input: 5, Output: 25, CacheRead: 0.5, CacheWrite: 6.25},
			"claude-haiku-4-5":            {Input: 1, Output: 5, CacheRead: 0.1, CacheWrite: 1.25},
			"gpt-4o":                      {Input: 2.5, Output: 10, CacheRead: 1.25, CacheWrite: 2.5},
			"gpt-4o-mini":                 {Input: 0.15, Output: 0.6, CacheRead: 0.0375, CacheWrite: 0.075},
			"deepseek-chat":               {Input: 0.27, Output: 1.15, CacheRead: 0.07, CacheWrite: 0.27},
			"qwen3-coder":                 {Input: 0.4, Output: 1.6, CacheRead: 0.08, CacheWrite: 0.4},
		},
	}
}

// Load reads a JSON pricing file. A missing file yields the built-in defaults
// (the CLI may create the user-editable file on first run).
func Load(path string) (*Pricing, error) {
	p := DefaultPricing()
	if path == "" {
		return p, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return p, nil
		}
		return nil, fmt.Errorf("read pricing %s: %w", path, err)
	}
	var cfg Pricing
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, fmt.Errorf("parse pricing %s: %w", path, err)
	}
	if cfg.Models == nil {
		cfg.Models = map[string]ModelPrice{}
	}
	// Merge: file entries override defaults, default entry from file wins if set.
	for k, v := range p.Models {
		if _, exists := cfg.Models[k]; !exists {
			cfg.Models[k] = v
		}
	}
	if cfg.Default == (ModelPrice{}) {
		cfg.Default = p.Default
	}
	return &cfg, nil
}

// EnsureDefault writes a pretty-printed default pricing file when path does not
// exist. It is best-effort and never fails startup.
func EnsureDefault(path string) {
	if path == "" {
		return
	}
	if _, err := os.Stat(path); err == nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	raw, _ := json.MarshalIndent(DefaultPricing(), "", "  ")
	_ = os.WriteFile(path, append(raw, '\n'), 0o644)
}

// Lookup returns the price for a model id. Matching is exact, then by model
// name without provider, then by substring suffix (e.g. "sonnet"), then the
// default entry. Unknown models therefore still get a deterministic estimate.
func (p *Pricing) Lookup(model string) (ModelPrice, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.lookup(model)
}

// lookup is the unsynchronized Lookup; callers must hold p.mu.
func (p *Pricing) lookup(model string) (ModelPrice, bool) {
	m := strings.TrimSpace(model)
	if m == "" {
		return p.Default, false
	}
	if v, ok := p.Models[m]; ok {
		return v, true
	}
	if i := strings.LastIndex(m, "/"); i >= 0 {
		if v, ok := p.Models[m[i+1:]]; ok {
			return v, true
		}
	}
	// Longest suffix match, so "anthropic/claude-sonnet-4-5" wins over "sonnet".
	keys := make([]string, 0, len(p.Models))
	for k := range p.Models {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return len(keys[i]) > len(keys[j]) })
	for _, k := range keys {
		if k == "" {
			continue
		}
		if strings.HasSuffix(strings.ToLower(m), strings.ToLower(k)) {
			if v, ok := p.Models[k]; ok {
				return v, true
			}
		}
	}
	return p.Default, false
}

// Cost estimates cost in USD for the given token counts.
func (p *Pricing) Cost(model string, input, output, reasoning, cacheRead, cacheWrite int) (float64, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	price, _ := p.lookup(model)
	// Lookup returns the default price for unknown models; the estimate is
	// still deterministic, so report it as available.
	cost := float64(input)*price.Input/1e6 +
		float64(output)*price.Output/1e6 +
		float64(reasoning)*price.Output/1e6 + // reasoning bills as output on most APIs
		float64(cacheRead)*price.CacheRead/1e6 +
		float64(cacheWrite)*price.CacheWrite/1e6
	return cost, true
}

// Snapshot returns a copy of the effective table. It is safe to use while an
// upload replaces the pricing.
func (p *Pricing) Snapshot() (ModelPrice, map[string]ModelPrice) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	models := make(map[string]ModelPrice, len(p.Models))
	for k, v := range p.Models {
		models[k] = v
	}
	return p.Default, models
}

// Replace swaps in a fully merged table. The *Pricing pointer stays stable so
// adapters holding it observe the new prices; the maps are replaced under lock.
func (p *Pricing) Replace(defaultPrice ModelPrice, models map[string]ModelPrice) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.Default = defaultPrice
	p.Models = models
}

// CacheHit returns cache_read / (input + cache_read). The second result is
// false when the denominator is zero (no prompt tokens to measure).
func CacheHit(input, cacheRead int) (float64, bool) {
	den := input + cacheRead
	if den <= 0 {
		return 0, false
	}
	return float64(cacheRead) / float64(den), true
}
