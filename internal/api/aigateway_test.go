package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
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
