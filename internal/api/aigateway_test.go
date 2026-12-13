package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
		wantAlias string
	}{
		{"wrapped spend+alias", `{"key":"sk-x","info":{"key_name":"user-k","key_alias":"prod-key","spend":5.5}}`, 5.5, "prod-key"},
		{"wrapped name only", `{"key":"sk-x","info":{"key_name":"user-k","spend":1.25}}`, 1.25, "user-k"},
		{"flat spend+alias", `{"key_name":"user-k","key_alias":"my-alias","spend":0.75}`, 0.75, "my-alias"},
		{"flat name only", `{"key_name":"user-k","spend":0}`, 0, "user-k"},
		{"zero spend", `{"key":"sk-x","info":{"key_name":"u","spend":0}}`, 0, "u"},
		{"empty", `{}`, 0, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fakeAIGateway(t, c.body, http.StatusOK)
			spend, alias, err := aigatewayKeyInfo(context.Background(), "sk-test")
			if err != nil {
				t.Fatalf("aigatewayKeyInfo: %v", err)
			}
			if spend != c.wantSpend {
				t.Errorf("spend=%v want %v", spend, c.wantSpend)
			}
			if alias != c.wantAlias {
				t.Errorf("alias=%q want %q", alias, c.wantAlias)
			}
		})
	}
}

func TestAIGatewayKeyInfoNon200(t *testing.T) {
	fakeAIGateway(t, `{}`, http.StatusForbidden)
	if _, _, err := aigatewayKeyInfo(context.Background(), "sk-bad"); err == nil {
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
	fakeAIGateway(t, `{"key":"k","info":{"key_name":"user-k","key_alias":"my-alias","spend":0.5}}`, http.StatusOK)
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
	if out.Alias != "my-alias" {
		t.Errorf("alias=%q want my-alias", out.Alias)
	}
}
