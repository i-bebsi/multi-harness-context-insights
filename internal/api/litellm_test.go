package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// fakeLiteLLM starts an httptest server that serves the given routes for the
// LiteLLM endpoints, temporarily pointing litellmBase at it.
func fakeLiteLLM(t *testing.T, spendPages [][]struct {
	Spend float64 `json:"spend"`
}, keyInfo string) string {
	t.Helper()
	var page int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/spend/logs/v2" {
			if page >= len(spendPages) {
				http.Error(w, "no more pages", http.StatusInternalServerError)
				return
			}
			data := spendPages[page]
			page++
			json.NewEncoder(w).Encode(map[string]any{
				"data":        data,
				"total_pages": len(spendPages),
			})
			return
		}
		if r.URL.Path == "/key/info" {
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(keyInfo))
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	old := litellmBase
	litellmBase = srv.URL
	t.Cleanup(func() { litellmBase = old })
	return srv.URL
}

func TestLitellmDate(t *testing.T) {
	cases := []struct {
		sec      float64
		endOfDay bool
		want     string
	}{
		{1702497600, false, "2023-12-13 00:00:00"},
		{1702497600, true, "2023-12-13 23:59:59"},
		{0, false, "1970-01-01 00:00:00"},
	}
	for _, c := range cases {
		if got := litellmDate(c.sec, c.endOfDay); got != c.want {
			t.Errorf("litellmDate(%v,%v)=%q want %q", c.sec, c.endOfDay, got, c.want)
		}
	}
}

func TestLitellmSpendSum(t *testing.T) {
	fakeLiteLLM(t, [][]struct {
		Spend float64 `json:"spend"`
	}{
		{{1.25}, {2.5}},
	}, `{}`)
	got, err := litellmSpend(context.Background(), "sk-test", 1000, 2000)
	if err != nil {
		t.Fatalf("litellmSpend: %v", err)
	}
	if got != 3.75 {
		t.Errorf("sum=%v want 3.75", got)
	}
}

func TestLitellmSpendPagination(t *testing.T) {
	fakeLiteLLM(t, [][]struct {
		Spend float64 `json:"spend"`
	}{
		{{1.0}},
		{{2.0}},
	}, `{}`)
	got, err := litellmSpend(context.Background(), "sk-test", 1000, 2000)
	if err != nil {
		t.Fatalf("litellmSpend: %v", err)
	}
	if got != 3.0 {
		t.Errorf("sum=%v want 3.0 (across 2 pages)", got)
	}
}

func TestLitellmNon200(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte("forbidden"))
	}))
	t.Cleanup(srv.Close)
	old := litellmBase
	litellmBase = srv.URL
	t.Cleanup(func() { litellmBase = old })
	if _, err := litellmSpend(context.Background(), "sk-bad", 1000, 2000); err == nil {
		t.Fatal("expected error for non-200 response")
	}
}

func TestLitellmKeyAlias(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{"flat alias", `{"key_name":"user-k","key_alias":"my-alias"}`, "my-alias"},
		{"flat name only", `{"key_name":"user-k"}`, "user-k"},
		{"wrapped alias", `{"key":"sk-x","info":{"key_name":"user-k","key_alias":"prod-key"}}`, "prod-key"},
		{"wrapped name only", `{"key":"sk-x","info":{"key_name":"user-k"}}`, "user-k"},
		{"empty", `{}`, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Write([]byte(c.body))
			}))
			t.Cleanup(srv.Close)
			old := litellmBase
			litellmBase = srv.URL
			t.Cleanup(func() { litellmBase = old })
			got, err := litellmKeyAlias(context.Background(), "sk-test")
			if err != nil {
				t.Fatalf("litellmKeyAlias: %v", err)
			}
			if got != c.want {
				t.Errorf("alias=%q want %q", got, c.want)
			}
		})
	}
}

func TestHandleLiteLLMStatusNoKey(t *testing.T) {
	s := &Server{}
	req := httptest.NewRequest(http.MethodGet, "/api/litellm/status?range=7d", nil)
	rec := httptest.NewRecorder()
	s.handleLiteLLMStatus(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d want 200", rec.Code)
	}
	var out litellmStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out.Configured {
		t.Errorf("configured=true want false when no key")
	}
}

func TestHandleLiteLLMStatusKeySet(t *testing.T) {
	fakeLiteLLM(t, [][]struct {
		Spend float64 `json:"spend"`
	}{
		{{0.5}},
	}, `{"key":"k","info":{"key_name":"user-k","key_alias":"my-alias"}}`)
	s := &Server{}
	req := httptest.NewRequest(http.MethodGet, "/api/litellm/status?range=7d", nil)
	req.Header.Set("Authorization", "Bearer sk-test")
	rec := httptest.NewRecorder()
	s.handleLiteLLMStatus(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d want 200", rec.Code)
	}
	var out litellmStatus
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
