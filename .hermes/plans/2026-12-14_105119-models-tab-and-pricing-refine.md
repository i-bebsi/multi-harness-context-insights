# Models tab (AIGateway) + Pricing table refinements

## Goal
Tambah kolom 'No.' dan prefix `$` pada 4 kolom harga di tab Pricing, lalu tambah tab baru
'Models' yang menampilkan daftar model dari endpoint `/v1/models` AIGateway (pakai API key
yang tersimpan), dengan form input key bila belum ada.

## Current context / assumptions
- Backend Go: `internal/api/api.go` (routes), `internal/api/aigateway.go` (relay AIGateway).
- FE React/TS: `web/src/App.tsx` (state `view`, komponen `PricingView` inline, view-switch
  tombol Overview/Pricing), `web/src/OverviewV2.tsx` (pola modal set-key + `localStorage`),
  `web/src/format.ts` (`fmtPrice`, `fmtCost2`).
- API key AIGateway disimpan di browser `localStorage['aci-aigateway-key']`, dikirim ke Go
  backend sbg header `Authorization: Bearer`, TIDAK pernah dipersist server-side. Pola
  existing: `internal/api/aigateway.go` memakai var `aigatewayBase = "http://10.30.103.19:4000"`
  dan helper `aigatewayKeyInfo` memanggil `GET /key/info`.
- Route relay existing sudah terdaftar: `api.go:48` → `/api/aigateway/status`.
- Endpoint `/v1/models` (OpenAI-compatible, response `{"object":"list","data":[{"id":...},...]}`)
  — aksesibel untuk key virtual (ada di `llm_api_routes`), KONFIRMASI user: pakai `/v1/models`,
  bukan `/model/info` admin.
- Tampilan harga tab Pricing dirender `fmtPrice(...)` tanpa simbol (mis. `20`, `2.5`).
  KONFIRMASI user: `$` diletakkan SEBELUM angka → `$20` / `$2.5` (konsisten dgn `fmtCost2`
  yang prefix `$`, lihat `OverviewV2` Actual Cost).
- Extract `id` dari `data[].id` pada `/v1/models`; dedupe + sort. Key virtual tidak
  dijamin punya akses ke metadata tambahan — hanya render `id` (YAGNI: tanpa
  `owned_by`/`created` kecuali user minta).
- View state saat ini `view: 'overview' | 'pricing'` (`App.tsx:245`). Filters + Export PDF
  hanya relevan untuk overview.
- Makefile gates: `make test` = `go test ./...`; `make build` = `npm install`+`npm run build`
  (tsc --noEmit + vite, menulis `internal/api/static/dist`) + `go build`.
- static/dist di-track git — commit ikut FE.
- JANGAN pernah jalankan DDL/DML/db:query buat perubahan — semua data read-only.

## Architecture / proposed approach
1. Backend: tambah helper `aigatewayModelsList(ctx, key)` + handler `handleAIGatewayModels`
   di `aigateway.go` (pola identik `handleAIGatewayStatus`), return
   `{configured, models:[...], error?}`; daftarkan route `/api/aigateway/models`.
2. FE Pricing: di `PricingView` tambah kolom `No.` (index 1-based di `.map((r,i) => …)`) dan
   prefix `$` pada 4 sel harga.
3. FE Models: file baru `web/src/ModelsView.tsx` (self-contained, tanpa props); tambah
   `'models'` ke union `view`, tombol tab "Models", render kondisional Views; tampilkan form
   passkey bila key kosong, selain itu fetch `api/aigateway/models` dan render tabel.
4. Verifikasi: build + test + probe server (copy DB) + browser.

---

## Task 1 (TDD) — backend: `aigatewayModelsList` + handler + route
Files: `internal/api/aigateway.go`, `internal/api/aigateway_test.go`, `internal/api/api.go`

RED — tambah test di `aigateway_test.go`. Tambah import `reflect` dan helper fake khusus
`/v1/models`, lalu 3 test:

```go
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
```

Jalankan → PASTIKAN GAGAL (RED, `aigatewayModelsList`/`aigatewayModels`/handler belum ada):
```
go test ./internal/api/ -run 'TestAIGatewayModelsList|TestHandleAIGatewayModelsNoKey'
# expected: FAIL (undefined: aigatewayModelsList / aigatewayModels)
```

GREEN — tambah ke `internal/api/aigateway.go` (setelah `firstNonEmpty`, akhir file). Tambah
import `sort` di blok import. Struct + helper + handler:

```go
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
```

Daftarkan route di `api.go` (baris 48, setelah baris status):
```go
	mux.HandleFunc("/api/aigateway/models", s.handleAIGatewayModels)
```

Jalankan → PASTIKAN PASS + regresi:
```
go test ./internal/api/ -run 'TestAIGatewayModelsList|TestHandleAIGatewayModelsNoKey'
# expected: ok
go test ./internal/api/
# expected: ok (semua pass)
gofmt -l internal/api/aigateway.go internal/api/api.go internal/api/aigateway_test.go   # harus kosong utk file ini
```

Commit (pipa vue: redirect ke file, branch `$?`; jangan chaining commit di belakang piped test):
```
git add internal/api/aigateway.go internal/api/aigateway_test.go internal/api/api.go
git commit -m "api: add /api/aigateway/models relay to /v1/models"
```

## Task 2 (FE) — Pricing: kolom No. + prefix $ pada 4 kolom harga
File: `web/src/App.tsx` (fungsi `PricingView`, sekitar baris 160-186)

Ubah thead (baris 161-169) — tambah `<th>No.</th>` paling awal:
```tsx
            <thead>
              <tr>
                <th>No.</th>
                <th>Model</th>
                <th className="num">Sessions</th>
                <th className="num">Input</th>
                <th className="num">Output</th>
                <th className="num">Cache read</th>
                <th className="num">Cache write</th>
              </tr>
            </thead>
```

Ubah tbody (baris 172-183) — `.map((r) =>` → `.map((r, i) =>`, tambah sel `No.` index,
dan prefix `$` pada 4 harga:
```tsx
            <tbody>
              {table.table.map((r, i) => (
                <tr key={r.model} className={r.priced ? '' : 'fallback'}>
                  <td className="num">{i + 1}</td>
                  <td>
                    <code>{r.model}</code>
                    {!r.priced && <span className="tiny"> default fallback</span>}
                  </td>
                  <td className="num">{r.sessions > 0 ? fmtInt(r.sessions) : '—'}</td>
                  <td className="num">{'$' + fmtPrice(r.input_per_mtok)}</td>
                  <td className="num">{'$' + fmtPrice(r.output_per_mtok)}</td>
                  <td className="num">{'$' + fmtPrice(r.cache_read_per_mtok)}</td>
                  <td className="num">{'$' + fmtPrice(r.cache_write_per_mtok)}</td>
                </tr>
              ))}
            </tbody>
```

Verifikasi (harus tetap `Loading pricing…` terlewati; hanya tsc type-check — tak ada test FE):
```
cd web && npm run build
# expected: tsc --noEmit clean, vite build ✓ built
```

Commit:
```
git add web/src/App.tsx
git commit -m "pricing: add No. index column and \$ prefix on rate columns"
```

## Task 3 (FE) — tab 'Models' baru
Files: `web/src/ModelsView.tsx` (BARU), `web/src/App.tsx`

3a. Buat `web/src/ModelsView.tsx` — komponen self-contained (tanpa props), reuse class
CSS existing (`.panel`, `.panel-head`, `.table-wrap`, `.pricing-table`, `.error-banner`,
`.btn-small`, `.modal-actions`, `.num`):

```tsx
import { useEffect, useState } from 'react'

type ModelsResponse = {
  configured: boolean
  models: string[]
  error?: string
}

export default function ModelsView() {
  const [key, setKey] = useState(() => localStorage.getItem('aci-aigateway-key') ?? '')
  const [keyInput, setKeyInput] = useState('')
  const [models, setModels] = useState<string[] | null>(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')
  const [keyVer, setKeyVer] = useState(0)

  useEffect(() => {
    const controller = new AbortController()
    const stored = localStorage.getItem('aci-aigateway-key') ?? ''
    setKey(stored)
    if (!stored) {
      setModels(null)
      setError('')
      setLoading(false)
      return () => controller.abort()
    }
    setLoading(true)
    fetch('api/aigateway/models', {
      signal: controller.signal,
      headers: { Authorization: 'Bearer ' + stored },
    })
      .then((r) => {
        if (!r.ok) throw new Error(`aigateway models: HTTP ${r.status}`)
        return r.json() as Promise<ModelsResponse>
      })
      .then((d) => {
        setModels(d.models ?? [])
        setError(d.error ?? '')
      })
      .catch((e: Error) => {
        if (e.name !== 'AbortError') setError(e.message)
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false)
      })
    return () => controller.abort()
  }, [keyVer])

  function saveKey() {
    const v = keyInput.trim()
    if (v) localStorage.setItem('aci-aigateway-key', v)
    else localStorage.removeItem('aci-aigateway-key')
    setKeyInput('')
    setKeyVer((n) => n + 1)
  }

  if (!key) {
    return (
      <section className="panel">
        <div className="panel-head"><h2>Models</h2></div>
        <p className="muted small">
          Enter your AIGateway API key to list the models it can access. Stored locally in your browser.
        </p>
        <div className="modal-actions" style={{ marginTop: 8 }}>
          <input
            type="password"
            placeholder="sk-…"
            value={keyInput}
            onChange={(e) => setKeyInput(e.target.value)}
            onKeyDown={(e) => { if (e.key === 'Enter') saveKey() }}
          />
          <button className="btn-small" onClick={saveKey}>Save</button>
        </div>
      </section>
    )
  }

  return (
    <section className="panel">
      <div className="panel-head">
        <h2>Models</h2>
        <span className="muted">{loading ? 'Loading…' : `${models?.length ?? 0} models`}</span>
      </div>
      {error && <div className="error-banner">Could not load models: {error}</div>}
      {!error && (
        <div className="table-wrap">
          <table className="pricing-table">
            <thead>
              <tr><th>No.</th><th>Model</th></tr>
            </thead>
            <tbody>
              {(models ?? []).map((m, i) => (
                <tr key={m}>
                  <td className="num">{i + 1}</td>
                  <td><code>{m}</code></td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <p className="muted small pricing-hint">
        Models the AIGateway returns for the stored key via <code>/v1/models</code> (OpenAI-compatible).
      </p>
    </section>
  )
}
```

3b. `App.tsx` — import + ubah state view + tombol tab + render + sembunyikan filters utk Models.
- baris 3 area instalasi: `import ModelsView from './ModelsView'`
- baris 245: `const [view, setView] = useState<'overview' | 'pricing' | 'models'>('overview')`
- view-switch (baris 479-481) tambah tombol Models sebelum Pricing:
```tsx
            <button className={view === 'overview' ? 'active' : ''} onClick={() => setView('overview')}>Overview</button>
            <button className={view === 'models' ? 'active' : ''} onClick={() => setView('models')}>Models</button>
            <button className={view === 'pricing' ? 'active' : ''} onClick={() => setView('pricing')}>Pricing</button>
```
- Filters (baris 507): ganti `{view !== 'pricing' && (` → `{view === 'overview' && (` (filters + Export
  hanya utk overview; Export PDF sudah benar-gated `view === 'overview'` di baris 483).
- render utama (baris 569-590) → 3-way:
```tsx
      {view === 'pricing' ? (
        <PricingView
          table={pricing}
          loading={pricingLoading}
          error={pricingError}
          onRetry={() => setPricingRetry((n) => n + 1)}
          uploading={pricingUploading}
          onUploadFile={uploadPricingFile}
        />
      ) : view === 'models' ? (
        <ModelsView />
      ) : (
        <OverviewV2
          range={range}
          from={from}
          to={to}
          harness={harness}
          project={project}
          tick={tick}
          manual={manual}
          adapters={adapters}
          exportRef={overviewV2Ref}
        />
      )}
```

Verifikasi:
```
cd web && npm run build
# expected: tsc --noEmit clean, vite ✓ built into ../internal/api/static/dist
```

Commit:
```
git add web/src/ModelsView.tsx web/src/App.tsx
git commit -m "models: add Models tab listing /v1/models via AIGateway key"
```

## Task 4 — build FE + binary + full test
```
make build   # npm install + npm run build + go build; PATH internal/api/static/dist/assets/... + bin/agent-context-insights
make test    # go test ./...
# expected: ok utk semua && internal/api pass (Task 1 test ikut)
```
Commit dist:
```
git add -A
git commit -m "overview: rebuild dist for Models tab + pricing $"
```

## Task 5 — verifikasi end-to-end (probe server + browser)
1. Confirm `make test`/`make build` pass dari Task 4.
2. Grep: `grep -o 'aigateway/models' internal/api/static/dist/assets/index-*.js | head -1` → harus ada.
3. Probe server (jangan sentuh DB/live server user):
   ```
   sqlite3 ~/.agent-context-insights/insights.db ".backup '$TMPDIR/aci-verify.db'"
   bin/agent-context-insights --db-path "$TMPDIR/aci-verify.db" --pricing ~/.agent-context-insights/pricing.json --port 9131 --no-watch   # background=true
   curl -s http://127.0.0.1:9131/api/health   # hingga {"ok":true}
   ```
4. Browser (ego-browser): buka `http://127.0.0.1:9131/`; reload; klik tab Pricing → pastikan
   ada kolom "No." bernomor 1..N dan nilai harga seperti `$20`/`$2.5`. Klik tab Models →
   tanpa key: form input key tampil; lalu `localStorage['aci-aigateway-key']=sk-test` + reload →
   tabel model render dari `/v1/models`. (Bila AIGateway tak reachable di env, verifikasi fallback
   error banner tampil — bukan blank.) Catat apex bug: tidak ada blank page / TypeError.
5. Kill probe PID + `rm "$TMPDIR/aci-verify.db"` + hapus script verify. Beri tahu user untuk
   me-restart server foreground mereka agar memakai bundle binary baru.
6. Push (Task optional/atas persetujuan — user kelola): `git push origin main`; verifikasi
   `git log --oneline -1`, `git status` clean.

---

## Tests / validation
- Backend TDD: Task 1 RED→GREEN; `go test ./internal/api/` penuh (Termasuk
  `TestAIGatewayModelsList` + `TestHandleAIGatewayModelsNoKey`).
- FE tsc: `npm run build` tiap task FE; `make build`; `make test` (Task 4).
- Manual/probe: Pricing punya No. + `$`; Models tab form→list (Task 5).

## Risks, tradeoffs, and open questions
- Risk: key virtual mungkin TIDAK punya izin `/v1/models` (jika ACL key lebih ketat). Fallback
  sudah ada: handler balas `{configured:true, error}` dan FE render "Could not load models: …"
  (bukan blank). Jika blokir 403 di env nyata, bukan bug kode — dokumentasikan.
- Tradeoff: `data[].id` saja (tanpa `owned_by`/`created`) — YAGNI; tambah kolom bila user minta.
- Tradeoff: `/v1/models` mengembalikan model yang BOLEH diakses key (bukan semua model proxy).
  Itu sesuai maksud user ("model dari api key").
- Konfirmasi user: `$` SEBELUM angka (prefix), konsisten dgn Actual Cost.
- Konfirmasi user: sumber daftar = `/v1/models` (OpenAI-compatible), bukan `/model/info` admin.
- Review: pastikan render utama 3-way urut pricing→models→overview dan filters hanya muncul di
  overview (Model/Pricing tak pakai filter range).
