package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// litellmBase is the LiteLLM / AIGateway root. Spend and key-info endpoints
// live at the ROOT of the proxy, not under /v1. It is a var so tests can point
// it at an httptest server.
var litellmBase = "http://10.30.103.19:4000"

type litellmStatus struct {
	Configured bool    `json:"configured"`
	Spend      float64 `json:"spend"`
	Alias      string  `json:"alias"`
	Error      string  `json:"error,omitempty"`
}

// litellmDate renders a unix-seconds instant as the LiteLLM date literal used
// by /spend/logs/v2 (UTC, YYYY-MM-DD with a space separator). endOfDay pins to
// the last second of that calendar date.
func litellmDate(sec float64, endOfDay bool) string {
	t := time.Unix(int64(sec), 0).UTC()
	s := t.Format("2006-01-02")
	if endOfDay {
		return s + " 23:59:59"
	}
	return s + " 00:00:00"
}

// handleLiteLLMStatus is a CORS-free relay to the LiteLLM spend/key endpoints.
// The browser sends the stored key as an Authorization Bearer header; it is
// never persisted server-side.
func (s *Server) handleLiteLLMStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	key := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	if key == "" {
		writeJSON(w, http.StatusOK, litellmStatus{Configured: false})
		return
	}
	f, err := parseFilter(r, float64(time.Now().Unix()))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	spend, spendErr := litellmSpend(r.Context(), key, f.from, f.to)
	alias, _ := litellmKeyAlias(r.Context(), key)
	out := litellmStatus{Configured: true, Spend: spend, Alias: alias}
	if spendErr != nil {
		out.Error = spendErr.Error()
	}
	writeJSON(w, http.StatusOK, out)
}

// litellmSpend sums the spend field across every page of /spend/logs/v2 in the
// window [from,to] (unix seconds) for the given key.
func litellmSpend(ctx context.Context, key string, from, to float64) (float64, error) {
	var sum float64
	for page := 1; page <= 100; page++ {
		u := litellmBase + "/spend/logs/v2?" + url.Values{
			"start_date": {litellmDate(from, false)},
			"end_date":   {litellmDate(to, true)},
			"page":       {fmt.Sprint(page)},
			"page_size":  {"1000"},
		}.Encode()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return sum, err
		}
		req.Header.Set("Authorization", "Bearer "+key)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return sum, err
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return sum, fmt.Errorf("litellm spend logs HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
		}
		var pl struct {
			Data []struct {
				Spend float64 `json:"spend"`
			} `json:"data"`
			TotalPages int `json:"total_pages"`
		}
		if err := json.Unmarshal(body, &pl); err != nil {
			return sum, err
		}
		for _, l := range pl.Data {
			sum += l.Spend
		}
		if pl.TotalPages <= 1 || len(pl.Data) == 0 || page >= pl.TotalPages {
			break
		}
	}
	return sum, nil
}

// litellmKeyAlias returns the alias (falling back to key_name) of the given key.
// Handles both the flat (<=1.74) and wrapped {key,info} (>=1.81) response shapes.
func litellmKeyAlias(ctx context.Context, key string) (string, error) {
	u := litellmBase + "/key/info?" + url.Values{"key": {key}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("litellm key info HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var flat struct {
		KeyName  string `json:"key_name"`
		KeyAlias string `json:"key_alias"`
	}
	var wrapped struct {
		Info struct {
			KeyName  string `json:"key_name"`
			KeyAlias string `json:"key_alias"`
		} `json:"info"`
	}
	_ = json.Unmarshal(body, &flat)
	_ = json.Unmarshal(body, &wrapped)
	if flat.KeyAlias != "" {
		return flat.KeyAlias, nil
	}
	if flat.KeyName != "" {
		return flat.KeyName, nil
	}
	if wrapped.Info.KeyAlias != "" {
		return wrapped.Info.KeyAlias, nil
	}
	return wrapped.Info.KeyName, nil
}
