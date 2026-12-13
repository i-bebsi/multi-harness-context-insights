# Overview: Actual Cost (LiteLLM) + Alias Key cards

## Goal
Add two new KPI cards to the Overview v2 screen — **Actual Cost** (real spend fetched
from the LiteLLM / AIGateway at `http://10.30.103.19:4000`) and **Alias Key** (the
LiteLLM virtual key's alias, with a UI to set the API key) — and rearrange the 8 KPIs
into two rows of four.

## Current context / assumptions
- Frontend: `web/src/OverviewV2.tsx` renders the KPI row inside `<div className="v2-kpis">`
  (currently a 2-column grid, lines 137-156). `Kpi` is defined at the bottom (lines 443-450)
  with only `{label, value, sub}` — no children/action slot.
- `web/src/styles.css` `.v2-kpis` is `repeat(2, minmax(0,1fr))` (line 704); responsive
  overrides at 1100px→3 cols (709) and 700px→2 cols (712).
- Backend: routes registered in `internal/api/api.go` `NewAPI` (lines 40-50). `Server` is
  struct at lines 30-36. `parseFilter(r, now)` (api.go:468) already turns `range/from/to`
  query params into `filt{from,to}` = **unix float seconds** — reuse it so the LiteLLM
  window exactly matches the dashboard's range.
- No existing LiteLLM code in the repo (grep confirmed). Skill rule: gofmt only files we
  touch; don't reformat the repo. `web` builds via `npm run build` (tsc+vite) with **no
  frontend test runner** — verify FE via build + browser probe.
- LiteLLM (verified against docs):
  - Spend: `GET <base>/spend/logs/v2?start_date=YYYY-MM-DD HH:MM:SS&end_date=YYYY-MM-DD HH:MM:SS&page=N&page_size=1000`
    with `Authorization: Bearer <key>` → `{ "data":[{ "spend": <float>, ... }], "total_pages":N }`.
    Sum `data[].spend`. Date format uses a space `YYYY-MM-DD HH:MM:SS`.
  - Alias: `GET <base>/key/info?key=<key>` with `Authorization: Bearer <key>` → response
    is either flat `{ key_name, key_alias }` (≤1.74) or wrapped
    `{ key, info: { key_name, key_alias } }` (≥1.81). Parse both shapes.
  - Spend/key endpoints live at the **root** of the gateway, NOT under `/v1`. The
    `<base>` = `http://10.30.103.19:4000` (strip a trailing `/v1` if present).

## Architecture / proposed approach
1. **Backend proxy (CORS-free relay):** new `internal/api/litellm.go` adds one endpoint
   `GET /api/litellm/status`. The browser sends the stored LiteLLM key as an
   `Authorization: Bearer <key>` header; Go validates it, reuses `parseFilter` for the
   time window, calls `/spend/logs/v2` (summing spend) and `/key/info` (alias), and
   returns `{ configured, spend, alias, error }`. The key is never persisted server-side;
   the backend is only a relay because a direct browser→LiteLLM call would hit CORS.
2. **Frontend state:** store the key in `localStorage['aci-litellm-key']` (same pattern as
   the existing `aci-theme`). OverviewV2 reads it, fetches `/api/litellm/status` on load
   and on range/key change, and renders two new `Kpi` cards. The Alias Key card shows a
   🔑 button that toggles a small password input to set/clear the key.
3. **Layout:** change `.v2-kpis` to a 4-column grid and order the 8 `Kpi` elements
   Sessions · Tokens Used · Est. Cost · **Actual Cost** · Cache Hit · Tool Calls · Active
   Time · **Alias Key** (row-major fills two rows of four).

### Why localStorage over sqlite (recommendation)
Use browser localStorage, not sqlite. Reasons: matches the existing `aci-theme` precedent,
no DB schema migration / no `user_version` bump, no secret written to a disk file that the
server reads, per-browser isolation, and the key stays client-side (still relayed through
Go per request but never stored there). sqlite would only be worth it if you need the same
key shared across multiple browsers/machines centrally — not the case for a local
single-user dashboard. Decided: localStorage (open question below).

## Step-by-step tasks (TDD; commit at the end of each task)

### Task 1 — Backend: `internal/api/litellm.go` (pure helpers first, TDD)
File: `internal/api/litellm.go` (new).

1. Write a failing test `internal/api/litellm_test.go` with helper tests:
   - `TestLitellmDate` — assert `litellmDate(1734048000,false)=="2024-12-13 00:00:00"` style
     formatting (UTC) and `endOfDay=true` yields `"… 23:59:59"`.
   - `TestLitellmSpendSum` — given a fake `httptest.Server` returning
     `{"data":[{"spend":1.25},{"spend":2.5}],"total_pages":1}`, assert `litellmSpend`→3.75.
   - `TestLitellmSpendPagination` — fake server returns page 1 `{"data":[{"spend":1}],"total_pages":2}`
     then page 2 `{"data":[{"spend":2}],"total_pages":2}`; assert sum 3 and that it stopped.
   - `TestLitellmNon200` — fake server returns `401`; assert error returned.
   - `TestLitellmKeyAlias` — table test over flat `{key_name, key_alias}` and wrapped
     `{key, info:{key_alias}}` JSON; assert the alias string extracted (alias wins over
     key_name).
   Run `go test ./internal/api/ -run TestLitellm -v` → expect the compile/test FAIL (no
   functions yet). This is the RED.
2. Implement `internal/api/litellm.go`. Make `litellmBase` a **package var** (not const)
   so tests can point it at an httptest server; restore after each test.
3. Re-run the same test → expect PASS (GREEN).
4. `git add -A && git commit -m "litellm: spend-log sum and key-alias helpers with tests"`

Copy-pasteable implementation (`internal/api/litellm.go`):

```go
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

// litellmBase is the LiteLLM / AIGateway root (spend/key endpoints live at the
// root, NOT under /v1). It is a var so tests can point it at an httptest server.
var litellmBase = "http://10.30.103.19:4000"

type litellmStatus struct {
	Configured bool    `json:"configured"`
	Spend      float64 `json:"spend"`
	Alias      string  `json:"alias"`
	Error      string  `json:"error,omitempty"`
}

// litellmDate renders a unix-seconds instant as the LiteLLM date literal used by
// /spend/logs/v2 (UTC, YYYY-MM-DD with a space separator). endOfDay pins to the
// last second of that calendar date.
func litellmDate(sec float64, endOfDay bool) string {
	t := time.Unix(int64(sec), 0).UTC()
	s := t.Format("2006-01-02")
	if endOfDay {
		return s + " 23:59:59"
	}
	return s + " 00:00:00"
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
			Data       []struct {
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
		if pl.TotalPages <= 1 || len(pl.Data) == 0 {
			break
		}
		if page >= pl.TotalPages {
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
```

### Task 2 — Backend: wire the route + handler
File: `internal/api/api.go` (edit lines 40-50).

Add to `NewAPI` (after line 46):
```go
	mux.HandleFunc("/api/litellm/status", s.handleLiteLLMStatus)
```

Add handler to `internal/api/litellm.go`:
```go
// handleLiteLLMStatus is a CORS-free relay to the LiteLLM spend/key endpoints.
// The browser sends the stored key as an Authorization Bearer header; it is never
// persisted server-side.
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
```

Tests for Task 2 (`internal/api/litellm_test.go`, add):
- `TestHandleLiteLLMStatusNoKey` — request with no Authorization header → 200,
  `configured == false` (does not touch DB).
- `TestHandleLiteLLMStatusKeySet` — set `litellmBase = fake.URL` (fake serving
  `/spend/logs/v2` → `{"data":[{"spend":0.5}],"total_pages":1}` and `/key/info` →
  `{"key":"k","info":{"key_alias":"my-alias"}}`), request `GET /api/litellm/status?range=7d`
  with `Authorization: Bearer sk-test` → 200, `configured==true`, `spend==0.5`,
  `alias=="my-alias"`.
Run `go test ./internal/api/` → PASS, then `make test` → PASS, then
`git add -A && git commit -m "api: add /api/litellm/status relay for actual cost and key alias"`

### Task 3 — Frontend: state + fetch + key-set UI in OverviewV2.tsx
File: `web/src/OverviewV2.tsx`.

1. Add a type after the `OverviewV2Data` type (near line 59):
```tsx
type LiteLLMStatus = {
  configured: boolean
  spend: number
  alias: string
  error?: string
}
```
2. Inside `OverviewV2`, add state (after line 90):
```tsx
  const [ll, setLl] = useState<LiteLLMStatus | null>(null)
  const [keyVer, setKeyVer] = useState(0)
  const [showKeyInput, setShowKeyInput] = useState(false)
  const [keyInput, setKeyInput] = useState('')
```
3. Add a fetch effect (after the existing `useEffect` block ending line 121):
```tsx
  useEffect(() => {
    const controller = new AbortController()
    const key = localStorage.getItem('aci-litellm-key') ?? ''
    if (!key) {
      setLl({ configured: false, spend: 0, alias: '' })
      return () => controller.abort()
    }
    const qs = rangeQuery(range, from, to, harness, project).toString()
    fetch('api/litellm/status?' + qs, {
      signal: controller.signal,
      headers: { Authorization: 'Bearer ' + key },
    })
      .then((r) => {
        if (!r.ok) throw new Error(`litellm: HTTP ${r.status}`)
        return r.json() as Promise<LiteLLMStatus>
      })
      .then(setLl)
      .catch((err: Error) => {
        if (err.name !== 'AbortError')
          setLl({ configured: true, spend: 0, alias: '', error: err.message })
      })
    return () => controller.abort()
  }, [range, from, to, harness, project, keyVer])
```
4. Add a save handler after the effect block (before `const k = …` at line 123):
```tsx
  function saveLitellmKey() {
    const v = keyInput.trim()
    if (v) localStorage.setItem('aci-litellm-key', v)
    else localStorage.removeItem('aci-litellm-key')
    setKeyInput('')
    setShowKeyInput(false)
    setKeyVer((n) => n + 1)
  }
```
5. Reorder the KPI row (lines 137-156) to the 8-card order and insert the two new cards.
   **After** the existing `Est. Cost` card (line 144), insert the Actual Cost card:
```tsx
            <Kpi
              label="Actual Cost"
              value={!ll ? '—' : ll.configured ? fmtCost2(ll.spend) : 'not configured'}
              sub={!ll ? 'LiteLLM' : ll.error ? 'LiteLLM: ' + ll.error : ll.configured ? 'LiteLLM (usage)' : 'set key via Alias Key card'}
            />
```
   **After** the existing `Active Time` card (line 155), append the Alias Key card:
```tsx
            <Kpi
              label="Alias Key"
              value={!ll ? '—' : ll.configured ? ll.alias || '(no alias)' : 'not configured'}
              sub={ll?.configured ? (ll.alias ? 'LiteLLM key' : 'no alias set on key') : 'LiteLLM API key'}
            >
              <button
                className="kpi-action"
                title="Set LiteLLM API key"
                aria-label="Set LiteLLM API key"
                onClick={() => setShowKeyInput((v) => !v)}
              >
                🔑
              </button>
              {showKeyInput && (
                <div className="kpi-key-input">
                  <input
                    type="password"
                    placeholder="sk-…"
                    value={keyInput}
                    onChange={(e) => setKeyInput(e.target.value)}
                    onKeyDown={(e) => { if (e.key === 'Enter') saveLitellmKey() }}
                    autoFocus
                  />
                  <button className="btn-small" onClick={saveLitellmKey}>Save</button>
                  <button className="btn-small" onClick={() => setShowKeyInput(false)}>Cancel</button>
                </div>
              )}
            </Kpi>
```
6. Extend `Kpi` (lines 443-450) to accept `children`:
```tsx
function Kpi({ label, value, sub, children }: { label: string; value: string; sub: string; children?: React.ReactNode }) {
  return (
    <div className="kpi v2-kpi">
      <span className="kpi-label">{label}</span>
      <strong>{value}</strong>
      <span className="kpi-sub">{sub}</span>
      {children}
    </div>
  )
}
```
Import `React.ReactNode`: the file imports `type Ref` already; add `ReactNode` to the
`react` type import on line 1: `import { useEffect, useRef, useState, type ReactNode, type Ref } from 'react'`.

### Task 4 — CSS: 4-column KPI grid + key input styles
File: `web/src/styles.css`.

- Line 704: change `.v2-kpis` to 4 columns:
```css
.v2-kpis { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 10px; align-content: start; }
```
- Line 333-337: give `.kpi` `position: relative;` so the floating button anchors:
```css
.kpi { display: flex; flex-direction: column; gap: 0.3rem; position: relative; }
```
- Add after line 337 (`.kpi { … }` block):
```css
.kpi-action {
  position: absolute; top: 10px; right: 10px; cursor: pointer;
  background: none; border: none; font-size: 15px; opacity: 0.7; padding: 2px;
}
.kpi-action:hover { opacity: 1; }
.kpi-key-input { display: flex; gap: 6px; margin-top: 8px; align-items: center; flex-wrap: wrap; }
.kpi-key-input input { flex: 1; min-width: 120px; padding: 4px 6px; }
```
The existing responsive rules still behave sanely: ≤1100px single-column hero keeps 3
inner cols; ≤700px → 2 cols. No change needed there.

### Task 5 — Frontend build + end-to-end verification
- `cd web && npm run build` → must exit 0 (tsc --noEmit + vite), writing
  `internal/api/static/dist`. If tsc complains, fix before proceeding.
- Rebuild binary: `make build`.
- Follow the skill's probe flow (do this exactly; never touch the live DB/server):
  1. `sqlite3 ~/.agent-context-insights/insights.db ".backup '$TMPDIR/aci-verify.db'"`
  2. `bin/agent-context-insights --db-path "$TMPDIR/aci-verify.db" --pricing ~/.agent-context-insights/pricing.json --port 9131 --no-watch` (background=true)
  3. `curl -s http://127.0.0.1:9131/api/health` until `"ok":true`.
  4. `curl -s http://127.0.0.1:9131/api/litellm/status` (no key) → assert
     `{"configured":false,...}`.
  5. Browser probe (ego-browser) on fresh session (no localStorage key): reload, wait for
     the `.v2-kpis` wrapper, `page.evaluate` asserting the two `.v2-kpi` post-Est.Cost
     cards render "not configured" and the Alias Key card shows a 🔑 button. The 8 cards
     must be ordered Sessions, Tokens Used, Est. Cost, Actual Cost, Cache Hit, Tool Calls,
     Active Time, Alias Key.
  6. Kill probe PID, `rm` the DB copy, delete any `$TMPDIR/hermes-verify-*` scripts.
- Real-number verification (requires your actual LiteLLM key): set it via the Alias Key
  card and confirm Actual Cost > 0 and the alias shows. This part needs the user's key and
  is a manual check — the automated probe only asserts the "not configured" and layout path.
- `git add -A && git commit -m "overview: add LiteLLM Actual Cost and Alias Key KPI cards"`

## Tests / validation summary
- Backend: `make test` (go test ./...) green after Tasks 1-2; new focused tests in
  `internal/api/litellm_test.go` (date fmt, spend sum, pagination, non-200, alias parse,
  handler no-key + key-set). TDD: RED first, then GREEN, then commit each task.
- Frontend: `cd web && npm run build` (tsc + vite) exit 0; no FE test runner exists, so
  verify layout + "not configured" path via the ego-browser probe in Task 5.
- Rebuild binary before probing (go:embed bakes `static/dist` into the binary).

## Risks, tradeoffs, and open questions
- **LiteLLM endpoint shape may vary by version.** The plan parses both flat and wrapped
  `/key/info` responses and tolerates `spend` absence. If the live gateway returns
  non-200 or a different field for spend, the Actual Cost card shows `ll.error` in its
  sub text so it fails visibly, not silently. Confirm exact fields against the live proxy's
  `/docs` (Swagger) on first real run.
- **Filter mismatch:** Actual Cost is per-key and whole-window; when the Harness or Project
  filter is active, Actual Cost still shows the full key spend over the time range (it
  cannot be sliced by harness/project). Acceptable; the sub text says "LiteLLM (usage)".
- **Key exposure:** the key is stored in browser localStorage (XSS-exposed) and relayed via
  the Go backend as an Authorization header (not in the URL, so it won't land in access
  logs as querystring). Acceptable for a local single-user dashboard.
- **Pagination cap:** 100 pages × 1000 rows max; effectively 100k rows/range, far beyond
  realistic usage. No action needed.
- **Gateway base is hardcoded** as a `var` in `litellm.go`. If the gateway URL ever changes
  per environment, promote it to `config.Config` + env var.
- **Open question — storage:** plan defaults to browser **localStorage**. If you instead
  want the key shared centrally in **sqlite**, that changes Tasks 1-3 (backend would read
  the key from a new table instead of the browser); confirm before execution.
- **Open question — key re-set UX:** the 🔑 button is always shown, so a configured key can
  be changed/cleared (Save with empty input clears it). If you'd rather hide the button once
  configured, it's a 1-line conditional in Task 3.
