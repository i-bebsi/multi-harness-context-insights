package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
)

// aigatewayBase is the AIGateway root. Spend and key-info endpoints live at the
// ROOT of the proxy, not under /v1. It is a var so tests can point it at an
// httptest server.
var aigatewayBase = "http://10.30.103.19:4000"

type aigatewayStatus struct {
	Configured bool    `json:"configured"`
	Spend      float64 `json:"spend"`
	MaxBudget  float64 `json:"max_budget"`
	Alias      string  `json:"alias"`
	Error      string  `json:"error,omitempty"`
}

// handleAIGatewayStatus is a CORS-free relay to the AIGateway /key/info endpoint.
// The browser sends the stored key as an Authorization Bearer header; it is
// never persisted server-side.
//
// A gateway virtual key is typically allowed only llm_api_routes and /key/info,
// so the key's own tracked spend and alias both come from a single /key/info
// call (spend is the key's cumulative total, not range-filtered).
func (s *Server) handleAIGatewayStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	key := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	if key == "" {
		writeJSON(w, http.StatusOK, aigatewayStatus{Configured: false})
		return
	}
	spend, alias, maxBudget, err := aigatewayKeyInfo(r.Context(), key)
	out := aigatewayStatus{Configured: true, Spend: spend, MaxBudget: maxBudget, Alias: alias}
	if err != nil {
		out.Error = err.Error()
	}
	writeJSON(w, http.StatusOK, out)
}

// aigatewayKeyInfo fetches GET /key/info for the given key and returns its total
// tracked spend (USD), max budget (USD, 0 if unset) and its alias (falling back
// to key_name). Handles both response shapes: flat (<=1.74) and wrapped
// {key, info} (>=1.81).
func aigatewayKeyInfo(ctx context.Context, key string) (spend float64, alias string, maxBudget float64, err error) {
	u := aigatewayBase + "/key/info?" + url.Values{"key": {key}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return 0, "", 0, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, "", 0, err
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, "", 0, fmt.Errorf("aigateway key info HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var flat struct {
		KeyName   string  `json:"key_name"`
		KeyAlias  string  `json:"key_alias"`
		Spend     float64 `json:"spend"`
		MaxBudget float64 `json:"max_budget"`
	}
	var wrapped struct {
		Info struct {
			KeyName   string  `json:"key_name"`
			KeyAlias  string  `json:"key_alias"`
			Spend     float64 `json:"spend"`
			MaxBudget float64 `json:"max_budget"`
		} `json:"info"`
	}
	_ = json.Unmarshal(body, &flat)
	_ = json.Unmarshal(body, &wrapped)
	// A wrapped response carries the key fields under "info"; otherwise the
	// older flat shape was returned.
	if wrapped.Info.KeyName != "" || wrapped.Info.KeyAlias != "" {
		spend = wrapped.Info.Spend
		maxBudget = wrapped.Info.MaxBudget
		alias = firstNonEmpty(wrapped.Info.KeyAlias, wrapped.Info.KeyName)
	} else {
		spend = flat.Spend
		maxBudget = flat.MaxBudget
		alias = firstNonEmpty(flat.KeyAlias, flat.KeyName)
	}
	return spend, alias, maxBudget, nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

type aigatewayModels struct {
	Configured bool     `json:"configured"`
	Models     []string `json:"models"`
	Error      string   `json:"error,omitempty"`
}

// handleAIGatewayModels is a CORS-free relay to the AIGateway /v1/models endpoint
// (OpenAI-compatible). The browser sends the stored key as an Authorization Bearer
// header; it is never persisted server-side. Returns the model ids the key can
// access, deduped and sorted.
func (s *Server) handleAIGatewayModels(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	key := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	if key == "" {
		writeJSON(w, http.StatusOK, aigatewayModels{Configured: false, Models: []string{}})
		return
	}
	models, err := aigatewayModelsList(r.Context(), key)
	out := aigatewayModels{Configured: true, Models: models}
	if err != nil {
		out.Error = err.Error()
	}
	writeJSON(w, http.StatusOK, out)
}

// aigatewayModelsList fetches GET /v1/models for the given key and returns the
// model ids it can access, deduped and sorted. Handles the OpenAI-compatible
// response shape {object, data:[{id,...}]}.
func aigatewayModelsList(ctx context.Context, key string) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, aigatewayBase+"/v1/models", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("aigateway models HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var out struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(out.Data))
	models := make([]string, 0, len(out.Data))
	for _, m := range out.Data {
		id := strings.TrimSpace(m.ID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		models = append(models, id)
	}
	sort.Strings(models)
	return models, nil
}
