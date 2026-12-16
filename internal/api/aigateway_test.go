package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

// fakeAIGateway starts an httptest server serving GET /key/info with the given
// body, temporarily pointing aigatewayBase at it.
func fakeAIGateway(t *testing.T, keyInfo string, status int) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/key/info" {
			http.NotFound(w, r)
			return
		}
		if status != http.StatusOK {
			w.WriteHeader(status)
			w.Write([]byte(`{"detail":"forbidden"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(keyInfo))
	}))
	t.Cleanup(srv.Close)
	old := aigatewayBase
	aigatewayBase = srv.URL
	t.Cleanup(func() { aigatewayBase = old })
}

func TestAIGatewayKeyInfo(t *testing.T) {
	cases := []struct {
		name      string
		body      string
		wantSpend float64
		wantMax   float64
		wantAlias string
	}{
		{"wrapped spend+alias+budget", `{"key":"sk-x","info":{"key_name":"user-k","key_alias":"prod-key","spend":5.5,"max_budget":30}}`, 5.5, 30, "prod-key"},
		{"wrapped budget zero", `{"key":"sk-x","info":{"key_name":"user-k","spend":1.25,"max_budget":0}}`, 1.25, 0, "user-k"},
		{"flat spend+alias+budget", `{"key_name":"user-k","key_alias":"my-alias","spend":0.75,"max_budget":10}`, 0.75, 10, "my-alias"},
		{"flat no budget", `{"key_name":"user-k","spend":0}`, 0, 0, "user-k"},
		{"empty", `{}`, 0, 0, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fakeAIGateway(t, c.body, http.StatusOK)
			spend, alias, max, err := aigatewayKeyInfo(context.Background(), "sk-test")
			if err != nil {
				t.Fatalf("aigatewayKeyInfo: %v", err)
			}
			if spend != c.wantSpend {
				t.Errorf("spend=%v want %v", spend, c.wantSpend)
			}
			if max != c.wantMax {
				t.Errorf("max_budget=%v want %v", max, c.wantMax)
			}
			if alias != c.wantAlias {
				t.Errorf("alias=%q want %q", alias, c.wantAlias)
			}
		})
	}
}

func TestAIGatewayKeyInfoNon200(t *testing.T) {
	fakeAIGateway(t, `{}`, http.StatusForbidden)
	if _, _, _, err := aigatewayKeyInfo(context.Background(), "sk-bad"); err == nil {
		t.Fatal("expected error for non-200 /key/info response")
	}
}

func TestHandleAIGatewayStatusNoKey(t *testing.T) {
	s := &Server{}
	req := httptest.NewRequest(http.MethodGet, "/api/aigateway/status?range=7d", nil)
	rec := httptest.NewRecorder()
	s.handleAIGatewayStatus(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d want 200", rec.Code)
	}
	var out aigatewayStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out.Configured {
		t.Errorf("configured=true want false when no key")
	}
}

func TestHandleAIGatewayStatusKeySet(t *testing.T) {
	fakeAIGateway(t, `{"key":"k","info":{"key_name":"user-k","key_alias":"my-alias","spend":0.5,"max_budget":30}}`, http.StatusOK)
	s := &Server{}
	req := httptest.NewRequest(http.MethodGet, "/api/aigateway/status?range=7d", nil)
	req.Header.Set("Authorization", "Bearer sk-test")
	rec := httptest.NewRecorder()
	s.handleAIGatewayStatus(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d want 200", rec.Code)
	}
	var out aigatewayStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !out.Configured {
		t.Fatal("configured=false want true")
	}
	if out.Spend != 0.5 {
		t.Errorf("spend=%v want 0.5", out.Spend)
	}
	if out.MaxBudget != 30 {
		t.Errorf("max_budget=%v want 30", out.MaxBudget)
	}
	if out.Alias != "my-alias" {
		t.Errorf("alias=%q want my-alias", out.Alias)
	}
}

// fakeAIGatewayModels serves GET /v1/models with the given body/status,
// pointing aigatewayBase at it, like fakeAIGateway does for /key/info.
func fakeAIGatewayModels(t *testing.T, body string, status int) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	old := aigatewayBase
	aigatewayBase = srv.URL
	t.Cleanup(func() { aigatewayBase = old })
}

func TestAIGatewayModelsList(t *testing.T) {
	cases := []struct {
		name string
		body string
		want []string
	}{
		{"openai shape", `{"object":"list","data":[{"id":"gpt-4o","object":"model"},{"id":"claude-opus"}]}`, []string{"claude-opus", "gpt-4o"}},
		{"empty", `{"object":"list","data":[]}`, []string{}},
		{"dedupe and blank skipped", `{"data":[{"id":"a"},{"id":"a"},{"id":""}]}`, []string{"a"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fakeAIGatewayModels(t, c.body, http.StatusOK)
			got, err := aigatewayModelsList(context.Background(), "sk-test")
			if err != nil {
				t.Fatalf("aigatewayModelsList: %v", err)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %v want %v", got, c.want)
			}
		})
	}
}

func TestHandleAIGatewayModelsNoKey(t *testing.T) {
	s := &Server{}
	req := httptest.NewRequest(http.MethodGet, "/api/aigateway/models", nil)
	rec := httptest.NewRecorder()
	s.handleAIGatewayModels(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d want 200", rec.Code)
	}
	var out aigatewayModels
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out.Configured {
		t.Error("configured=true want false when no key")
	}
	if out.Models == nil {
		t.Error("models is nil; want empty non-nil []")
	}
}

// fakeAIGatewayRoute serves one path with a fixed body/status and points
// aigatewayBase at it (generic helper for the new proxies).
func fakeAIGatewayRoute(t *testing.T, path string, body string, status int) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != path {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	old := aigatewayBase
	aigatewayBase = srv.URL
	t.Cleanup(func() { aigatewayBase = old })
}

func TestKeyInfoFullShapes(t *testing.T) {
	cases := []struct {
		name      string
		body      string
		wantAlias string
		wantSpend float64
		wantMax   float64
		wantDur   string
		wantReset string
	}{
		{"wrapped budget fields", `{"info":{"key_name":"k","key_alias":"a","spend":3.5,"max_budget":50,"budget_duration":"30d","budget_reset_at":"2026-12-31T00:00:00Z","requests":42}}`, "a", 3.5, 50, "30d", "2026-12-31T00:00:00Z"},
		{"flat budget fields", `{"key_name":"k","key_alias":"b","spend":1,"max_budget":100,"budget_duration":"7d","budget_reset_at":"2026-12-20T00:00:00Z"}`, "b", 1, 100, "7d", "2026-12-20T00:00:00Z"},
		{"missing budget fields", `{"key_name":"k","spend":2,"max_budget":0}`, "k", 2, 0, "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fakeAIGatewayRoute(t, "/key/info", c.body, http.StatusOK)
			info, status, err := fetchKeyInfoFull(context.Background(), "sk-test")
			if err != nil {
				t.Fatalf("fetchKeyInfoFull: %v", err)
			}
			if status != http.StatusOK || !info.Configured {
				t.Fatalf("status=%d configured=%v want 200/true", status, info.Configured)
			}
			if info.KeyAlias != c.wantAlias || info.Spend != c.wantSpend || info.MaxBudget != c.wantMax || info.BudgetDuration != c.wantDur || info.BudgetResetAt != c.wantReset {
				t.Errorf("got alias=%q spend=%v max=%v dur=%q reset=%q; want alias=%q spend=%v max=%v dur=%q reset=%q", info.KeyAlias, info.Spend, info.MaxBudget, info.BudgetDuration, info.BudgetResetAt, c.wantAlias, c.wantSpend, c.wantMax, c.wantDur, c.wantReset)
			}
		})
	}
}

func TestHandleAIGatewayKeyInfoNoKeyAndKeySet(t *testing.T) {
	s := &Server{}
	// no key -> configured false
	req := httptest.NewRequest(http.MethodGet, "/api/aigateway/keyinfo", nil)
	rec := httptest.NewRecorder()
	s.handleAIGatewayKeyInfo(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("no-key status=%d want 200", rec.Code)
	}
	var empty aigatewayKeyInfoFull
	if err := json.Unmarshal(rec.Body.Bytes(), &empty); err != nil || empty.Configured {
		t.Fatalf("no-key: want configured=false, got %v (%v)", empty.Configured, rec.Body.String())
	}
	// key set -> enriched from /key/info
	fakeAIGatewayRoute(t, "/key/info", `{"info":{"key_name":"k","key_alias":"prod","spend":4,"max_budget":40,"budget_duration":"30d"}}`, http.StatusOK)
	req2 := httptest.NewRequest(http.MethodGet, "/api/aigateway/keyinfo", nil)
	req2.Header.Set("Authorization", "Bearer sk-test")
	rec2 := httptest.NewRecorder()
	s.handleAIGatewayKeyInfo(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("key status=%d want 200", rec2.Code)
	}
	var full aigatewayKeyInfoFull
	if err := json.Unmarshal(rec2.Body.Bytes(), &full); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !full.Configured || full.KeyAlias != "prod" || full.Spend != 4 || full.MaxBudget != 40 || full.BudgetDuration != "30d" {
		t.Errorf("full=%+v", full)
	}
	// pricing-manager alias -> can_manage_pricing true; other alias -> false
	fakeAIGatewayRoute(t, "/key/info", `{"key_name":"adm","key_alias":"121005119","spend":0}`, http.StatusOK)
	req3 := httptest.NewRequest(http.MethodGet, "/api/aigateway/keyinfo", nil)
	req3.Header.Set("Authorization", "Bearer sk-test")
	rec3 := httptest.NewRecorder()
	s.handleAIGatewayKeyInfo(rec3, req3)
	var adm aigatewayKeyInfoFull
	if err := json.Unmarshal(rec3.Body.Bytes(), &adm); err != nil {
		t.Fatalf("decode admin: %v", err)
	}
	if !adm.CanManagePricing {
		t.Errorf("pricing manager alias: can_manage_pricing=false want true")
	}

	fakeAIGatewayRoute(t, "/key/info", `{"key_name":"u","key_alias":"nvidia-dgx","spend":0}`, http.StatusOK)
	req4 := httptest.NewRequest(http.MethodGet, "/api/aigateway/keyinfo", nil)
	req4.Header.Set("Authorization", "Bearer sk-test")
	rec4 := httptest.NewRecorder()
	s.handleAIGatewayKeyInfo(rec4, req4)
	var other aigatewayKeyInfoFull
	if err := json.Unmarshal(rec4.Body.Bytes(), &other); err != nil {
		t.Fatalf("decode other: %v", err)
	}
	if other.CanManagePricing {
		t.Errorf("non-manager alias: can_manage_pricing=true want false")
	}
}

func TestAIGatewayIsPricingManager(t *testing.T) {
	if !aigatewayIsPricingManager("121005119") {
		t.Errorf("pricing manager alias should match")
	}
	for _, a := range []string{"", "nvidia-dgx", "prod", "12100511"} {
		if aigatewayIsPricingManager(a) {
			t.Errorf("alias %q should NOT be a pricing manager", a)
		}
	}
}

func TestHandleAIGatewayProxyPassthroughAnd403(t *testing.T) {
	s := &Server{}
	// /key/spend/report (GET) 200 passthrough
	fakeAIGatewayRoute(t, "/key/spend/report", `{"spend":0}`, http.StatusOK)
	req := httptest.NewRequest(http.MethodGet, "/api/aigateway/spend", nil)
	req.Header.Set("Authorization", "Bearer sk-test")
	rec := httptest.NewRecorder()
	s.handleAIGatewaySpend(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != `{"spend":0}` {
		t.Errorf("spend 200: code=%d body=%q", rec.Code, rec.Body.String())
	}
	// /key/spend/report 403 propagated
	fakeAIGatewayRoute(t, "/key/spend/report", `{"detail":"forbidden"}`, http.StatusForbidden)
	rec2 := httptest.NewRecorder()
	s.handleAIGatewaySpend(rec2, req)
	if rec2.Code != http.StatusForbidden {
		t.Errorf("spend 403: code=%d want 403", rec2.Code)
	}
	var errBody map[string]string
	if err := json.Unmarshal(rec2.Body.Bytes(), &errBody); err != nil {
		t.Fatalf("decode error: %v", err)
	}
	// spend/logs no key -> configured false, no gateway call
	req3 := httptest.NewRequest(http.MethodGet, "/api/aigateway/spend", nil)
	rec3 := httptest.NewRecorder()
	s.handleAIGatewaySpend(rec3, req3)
	if rec3.Code != http.StatusOK {
		t.Errorf("spend no-key code=%d want 200", rec3.Code)
	}
	req4 := httptest.NewRequest(http.MethodGet, "/api/aigateway/logs?limit=20&page=1", nil)
	rec4 := httptest.NewRecorder()
	s.handleAIGatewayLogs(rec4, req4)
	if rec4.Code != http.StatusOK {
		t.Errorf("logs no-key code=%d want 200", rec4.Code)
	}
}

func TestHandleAIGatewayKeyHealthPost(t *testing.T) {
	// LiteLLM exposes /key/health as POST (GET returns 405); the app GETs
	// /api/aigateway/health and the backend forwards POST. Fake is path-based.
	fakeAIGatewayRoute(t, "/key/health", `{"status":"ok"}`, http.StatusOK)
	s := &Server{}
	req := httptest.NewRequest(http.MethodGet, "/api/aigateway/health", nil)
	req.Header.Set("Authorization", "Bearer sk-test")
	rec := httptest.NewRecorder()
	s.handleAIGatewayKeyHealth(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != `{"status":"ok"}` {
		t.Errorf("keyhealth 200: code=%d body=%q", rec.Code, rec.Body.String())
	}
	fakeAIGatewayRoute(t, "/key/health", `{"detail":"forbidden"}`, http.StatusForbidden)
	rec2 := httptest.NewRecorder()
	s.handleAIGatewayKeyHealth(rec2, req)
	if rec2.Code != http.StatusForbidden {
		t.Errorf("keyhealth 403: code=%d want 403", rec2.Code)
	}
}

func TestHandleAIGatewayLogsV2(t *testing.T) {
	var got url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/spend/logs/v2" {
			http.NotFound(w, r)
			return
		}
		got = r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":[{"model":"gpt-4o","cost":0.1,"total_tokens":100}],"total":1,"page":2,"page_size":5,"total_pages":3}`))
	}))
	t.Cleanup(srv.Close)
	old := aigatewayBase
	aigatewayBase = srv.URL
	t.Cleanup(func() { aigatewayBase = old })

	s := &Server{}
	req := httptest.NewRequest(http.MethodGet, "/api/aigateway/logs?page=2&page_size=5", nil)
	req.Header.Set("Authorization", "Bearer sk-test-key")
	rec := httptest.NewRecorder()
	s.handleAIGatewayLogs(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("logs code=%d want 200", rec.Code)
	}
	if got.Get("page") != "2" || got.Get("page_size") != "5" {
		t.Errorf("page/page_size not forwarded: %v", got)
	}
	sum := sha256.Sum256([]byte("sk-test-key"))
	wantHash := hex.EncodeToString(sum[:])
	if got.Get("api_key") != wantHash {
		t.Errorf("api_key=%q want sha256 hex %q (scope to caller)", got.Get("api_key"), wantHash)
	}
	if got.Get("start_date") == "" || got.Get("end_date") == "" {
		t.Errorf("start_date/end_date defaults not set: %v", got)
	}
	if !strings.Contains(rec.Body.String(), "gpt-4o") {
		t.Errorf("body=%q", rec.Body.String())
	}
}

func TestHandleAIGatewayLogsForwardsModelFilter(t *testing.T) {
	var got url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/spend/logs/v2" {
			http.NotFound(w, r)
			return
		}
		got = r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":[],"total":0,"page":1,"page_size":20,"total_pages":1}`))
	}))
	t.Cleanup(srv.Close)
	old := aigatewayBase
	aigatewayBase = srv.URL
	t.Cleanup(func() { aigatewayBase = old })

	s := &Server{}
	req := httptest.NewRequest(http.MethodGet, "/api/aigateway/logs?model=deepseek-ai%2FDeepSeek-V4-Flash-0731&start_date=2026-01-01&end_date=2026-12-31", nil)
	req.Header.Set("Authorization", "Bearer sk-test-key")
	rec := httptest.NewRecorder()
	s.handleAIGatewayLogs(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("logs code=%d want 200", rec.Code)
	}
	// The client's model filter and explicit date window must reach the gateway.
	if got.Get("model") != "deepseek-ai/DeepSeek-V4-Flash-0731" {
		t.Errorf("model not forwarded: %v", got)
	}
	if got.Get("start_date") != "2026-01-01" || got.Get("end_date") != "2026-12-31" {
		t.Errorf("client dates not forwarded: %v", got)
	}
}

func TestHandleAIGatewayProxyHealth(t *testing.T) {
	fakeAIGatewayRoute(t, "/health/readiness", `{"status":"ok"}`, http.StatusOK)
	s := &Server{}
	req := httptest.NewRequest(http.MethodGet, "/api/aigateway/proxyhealth", nil)
	rec := httptest.NewRecorder()
	s.handleAIGatewayProxyHealth(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != `{"status":"ok"}` {
		t.Errorf("proxyhealth: code=%d body=%q", rec.Code, rec.Body.String())
	}
}

func TestHandleAIGatewayModelHealth(t *testing.T) {
	var gotPath, gotModelID, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotModelID = r.URL.Query().Get("model")
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"ok"}`))
	}))
	t.Cleanup(srv.Close)
	old := aigatewayBase
	aigatewayBase = srv.URL
	t.Cleanup(func() { aigatewayBase = old })
	s := &Server{}
	req := httptest.NewRequest(http.MethodGet, "/api/aigateway/modelhealth?model=test-123", nil)
	req.Header.Set("Authorization", "Bearer sk-test-key")
	rec := httptest.NewRecorder()
	s.handleAIGatewayModelHealth(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("code=%d want 200", rec.Code)
	}
	if gotPath != "/health" {
		t.Errorf("path=%q want /health", gotPath)
	}
	if gotModelID != "test-123" {
		t.Errorf("model=%q want test-123", gotModelID)
	}
	if gotAuth != "Bearer sk-test-key" {
		t.Errorf("auth=%q want Bearer sk-test-key", gotAuth)
	}
	if rec.Body.String() != `{"status":"ok"}` {
		t.Errorf("body=%q", rec.Body.String())
	}
}
