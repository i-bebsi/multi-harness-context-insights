package api

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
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
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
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
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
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

// bearerKey extracts the Bearer token from the Authorization header.
func bearerKey(r *http.Request) string {
	return strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
}

// aigatewayGet GETs aigatewayBase+path (plus query) using the user's key as a
// Bearer token. Returns the body, the gateway HTTP status, and a transport error
// (nil for non-200 so the handler/UI can surface the gateway status, e.g. 403
// when the virtual key is not allowed the route). The key is never persisted.
// aigatewayRequest issues a request to aigatewayBase+path with the user's key
// (Bearer, omitted when key is empty) and the given HTTP method. Returns body,
// HTTP status, and a transport error (non-200 is NOT an error so handlers can
// surface the gateway status, e.g. 403/405). The key is never persisted.
func aigatewayRequest(ctx context.Context, method, key, path string, query url.Values) (body []byte, status int, err error) {
	u := aigatewayBase + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, nil)
	if err != nil {
		return nil, 0, err
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, _ = io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	return body, resp.StatusCode, nil
}

func aigatewayGet(ctx context.Context, key, path string, query url.Values) (body []byte, status int, err error) {
	return aigatewayRequest(ctx, http.MethodGet, key, path, query)
}

// writeRelayError writes the gateway response: the raw body on 200 (passthrough,
// gateway-shaped JSON), or an {error} object with the gateway/transport status.
func writeRelayError(w http.ResponseWriter, status int, body []byte, err error) {
	if err != nil {
		if status == 0 {
			status = http.StatusBadGateway
		}
		writeJSON(w, status, map[string]string{"error": err.Error()})
		return
	}
	if status != http.StatusOK {
		writeJSON(w, status, map[string]string{"error": strings.TrimSpace(string(body))})
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(body)
}

// aigatewayKeyInfoFull is the enriched view of /key/info: alias, total spend,
// max budget, budget window (duration/reset), per-model budget usage, requests.
// Handles the flat (<=1.74) and wrapped {key,info} (>=1.81) shapes; absent
// fields stay zero/empty (availability varies by LiteLLM version — verify against
// a real response and adjust here if needed).
type aigatewayKeyInfoFull struct {
	Configured           bool               `json:"configured"`
	KeyName              string             `json:"key_name,omitempty"`
	KeyAlias             string             `json:"key_alias,omitempty"`
	Spend                float64            `json:"spend"`
	MaxBudget            float64            `json:"max_budget"`
	BudgetDuration       string             `json:"budget_duration,omitempty"`
	BudgetResetAt        string             `json:"budget_reset_at,omitempty"`
	ModelMaxBudgetUsage  map[string]float64 `json:"model_max_budget_usage,omitempty"`
	Requests             int                `json:"requests,omitempty"`
}

type aigatewayKeyInfoFlat struct {
	KeyName             string             `json:"key_name"`
	KeyAlias            string             `json:"key_alias"`
	Spend               float64            `json:"spend"`
	MaxBudget           float64            `json:"max_budget"`
	BudgetDuration      string             `json:"budget_duration"`
	BudgetResetAt       string             `json:"budget_reset_at"`
	Requests            int                `json:"requests"`
	ModelMaxBudgetUsage map[string]float64 `json:"model_max_budget_usage"`
}

type aigatewayKeyInfoWrapped struct {
	Info aigatewayKeyInfoFlat `json:"info"`
}

// aigatewayKeyInfoFull fetches /key/info and returns the enriched struct.
func fetchKeyInfoFull(ctx context.Context, key string) (aigatewayKeyInfoFull, int, error) {
	body, status, err := aigatewayGet(ctx, key, "/key/info", nil)
	if err != nil {
		return aigatewayKeyInfoFull{Configured: false}, status, err
	}
	if status != http.StatusOK {
		return aigatewayKeyInfoFull{Configured: false}, status, fmt.Errorf("aigateway /key/info HTTP %d: %s", status, strings.TrimSpace(string(body)))
	}
	var flat aigatewayKeyInfoFlat
	var wrapped aigatewayKeyInfoWrapped
	_ = json.Unmarshal(body, &flat)
	_ = json.Unmarshal(body, &wrapped)
	out := aigatewayKeyInfoFull{Configured: true}
	if wrapped.Info.KeyName != "" || wrapped.Info.KeyAlias != "" {
		out.KeyName = wrapped.Info.KeyName
		out.KeyAlias = wrapped.Info.KeyAlias
		out.Spend = wrapped.Info.Spend
		out.MaxBudget = wrapped.Info.MaxBudget
		out.BudgetDuration = wrapped.Info.BudgetDuration
		out.BudgetResetAt = wrapped.Info.BudgetResetAt
		out.Requests = wrapped.Info.Requests
		out.ModelMaxBudgetUsage = wrapped.Info.ModelMaxBudgetUsage
	} else {
		out.KeyName = flat.KeyName
		out.KeyAlias = flat.KeyAlias
		out.Spend = flat.Spend
		out.MaxBudget = flat.MaxBudget
		out.BudgetDuration = flat.BudgetDuration
		out.BudgetResetAt = flat.BudgetResetAt
		out.Requests = flat.Requests
		out.ModelMaxBudgetUsage = flat.ModelMaxBudgetUsage
	}
	if out.KeyAlias == "" {
		out.KeyAlias = out.KeyName
	}
	return out, status, nil
}

// handleAIGatewayKeyInfo relays /key/info and returns the enriched key view.
func (s *Server) handleAIGatewayKeyInfo(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	key := bearerKey(r)
	if key == "" {
		writeJSON(w, http.StatusOK, aigatewayKeyInfoFull{Configured: false})
		return
	}
	info, status, err := fetchKeyInfoFull(r.Context(), key)
	if err != nil {
		writeRelayError(w, status, nil, err)
		return
	}
	writeJSON(w, http.StatusOK, info)
}

// handleAIGatewayProxy relays a GET to aigatewayBase+path with the user's key and
// passes the gateway body/status through (for /key/health, /key/spend/report,
// /spend/logs). Query params (dates/page/limit) are forwarded from the client.
func (s *Server) handleAIGatewayProxy(w http.ResponseWriter, r *http.Request, path string) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	key := bearerKey(r)
	if key == "" {
		writeJSON(w, http.StatusOK, map[string]any{"configured": false})
		return
	}
	body, status, err := aigatewayGet(r.Context(), key, path, r.URL.Query())
	if err != nil || status != http.StatusOK {
		writeRelayError(w, status, body, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(body)
}

// handleAIGatewayKeyHealth relays GET /key/health (health of the virtual key).
func (s *Server) handleAIGatewayKeyHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	key := bearerKey(r)
	if key == "" {
		writeJSON(w, http.StatusOK, map[string]any{"configured": false})
		return
	}
	// LiteLLM exposes /key/health as POST (GET returns 405).
	body, status, err := aigatewayRequest(r.Context(), http.MethodPost, key, "/key/health", r.URL.Query())
	writeRelayError(w, status, body, err)
}

// handleAIGatewaySpend relays GET /key/spend/report (spend report for the key).
func (s *Server) handleAIGatewaySpend(w http.ResponseWriter, r *http.Request) {
	s.handleAIGatewayProxy(w, r, "/key/spend/report")
}

// handleAIGatewayLogs relays GET /spend/logs (spend/request logs; forwards
// start_date/end_date/key/page/limit from the client).
func (s *Server) handleAIGatewayLogs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	key := bearerKey(r)
	if key == "" {
		writeJSON(w, http.StatusOK, map[string]any{"configured": false})
		return
	}
	// LiteLLM /spend/logs/v2 (paginated). v1 /spend/logs is deprecated and
	// returns 500 for virtual keys. api_key matches the stored key HASH, so pass
	// sha256 hex of the key; without it the endpoint returns logs for all keys.
	q := url.Values{}
	page := r.URL.Query().Get("page")
	if page == "" {
		page = "1"
	}
	q.Set("page", page)
	pageSize := r.URL.Query().Get("page_size")
	if pageSize == "" {
		pageSize = "20"
	}
	q.Set("page_size", pageSize)
	keyHash := fmt.Sprintf("%x", sha256.Sum256([]byte(key)))
	q.Set("api_key", keyHash)
	if v := r.URL.Query().Get("start_date"); v != "" {
		q.Set("start_date", v)
	} else {
		// /spend/logs/v2 requires start_date & end_date; default to last 30 days.
		q.Set("start_date", time.Now().AddDate(0, 0, -30).Format("2006-01-02 15:04:05"))
	}
	if v := r.URL.Query().Get("end_date"); v != "" {
		q.Set("end_date", v)
	} else {
		q.Set("end_date", time.Now().Format("2006-01-02 15:04:05"))
	}
	body, status, err := aigatewayRequest(r.Context(), http.MethodGet, key, "/spend/logs/v2", q)
	writeRelayError(w, status, body, err)
}

// handleAIGatewayProxyHealth relays GET /health/readiness (proxy readiness; no
// auth required, so no key is sent). Surfaces "gateway/proxy up/down" in the UI.
func (s *Server) handleAIGatewayProxyHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	body, status, err := aigatewayGet(r.Context(), "", "/health/readiness", r.URL.Query())
	writeRelayError(w, status, body, err)
}

// aigatewayTracesRelay forwards a GET to the LiteLLM /v1/traces endpoints,
// scoping to the caller via api_key_hash (sha256 hex of the key).
func aigatewayTracesRelay(ctx context.Context, key, path string, query url.Values) (body []byte, status int, err error) {
	if query == nil {
		query = url.Values{}
	}
	query.Set("api_key_hash", fmt.Sprintf("%x", sha256.Sum256([]byte(key))))
	return aigatewayRequest(ctx, http.MethodGet, key, path, query)
}

// handleAIGatewayTraces relays GET /v1/traces (list).
func (s *Server) handleAIGatewayTraces(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	key := bearerKey(r)
	if key == "" {
		writeJSON(w, http.StatusOK, map[string]any{"configured": false})
		return
	}
	body, status, err := aigatewayTracesRelay(r.Context(), key, "/v1/traces", r.URL.Query())
	writeRelayError(w, status, body, err)
}

// handleAIGatewayTraceSubtree relays /v1/traces/{trace_id} (detail+spans) and
// /v1/traces/{trace_id}/conversation (conversation turns).
func (s *Server) handleAIGatewayTraceSubtree(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	key := bearerKey(r)
	if key == "" {
		writeJSON(w, http.StatusOK, map[string]any{"configured": false})
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/api/aigateway/traces/")
	if rest == "" {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	path := "/v1/traces/" + rest
	if strings.HasSuffix(rest, "/conversation") {
		path = "/v1/traces/" + strings.TrimSuffix(rest, "/conversation") + "/conversation"
	}
	body, status, err := aigatewayTracesRelay(r.Context(), key, path, r.URL.Query())
	writeRelayError(w, status, body, err)
}
