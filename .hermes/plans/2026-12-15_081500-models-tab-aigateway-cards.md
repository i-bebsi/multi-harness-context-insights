# Models tab — AIGateway API key cards (info / health / usage / logs)

Goal: tambah ke tab **Models** empat kartu berbasis API key AIGateway (LiteLLM)
yang sudah tersimpan di browser (`aci-aigateway-key`): (1) info key
(alias/spend/max budget/budget duration/…), (2) health status key, (3) usage,
(4) logs — semua di-relay dari API LiteLLM di `10.30.103.19:4000`, dengan
penanganan ketika key **tidak** diizinkan akses route tertentu.

## Current context / assumptions

- Key disimpan di `localStorage['aci-aigateway-key']` (browser), **tidak pernah**
  disimpan server-side. Frontend kirim `Authorization: Bearer <key>`; Go relay
  meneruskannya ke AIGateway. Pola ini harus dipertahankan.
- Backend sudah ada di `internal/api/aigateway.go`:
  - `handleAIGatewayStatus` → `GET /key/info` (spend, max_budget, alias), bentuk
    flat (≤1.74) dan wrapped `{key,info}` (≥1.81) didukung; helper
    `aigatewayKeyInfo`, `firstNonEmpty`.
  - `handleAIGatewayModels` → `GET /v1/models` (daftar model).
  - `aigatewayBase = "http://10.30.103.19:4000"` (var; test arahkan ke httptest).
  - Route terdaftar di `internal/api/api.go` (~baris 50-51):
    `/api/aigateway/status`, `/api/aigateway/models`.
- Frontend: `web/src/ModelsView.tsx` — input key (`localStorage`), fetch
  `/api/aigateway/models`, tampilkan tabel model. Tidak ada kartu info/health/usage/logs.
- Tes: `internal/api/aigateway_test.go` — helper `fakeAIGateway` (serves
  `/key/info`) dan `fakeAIGatewayModels` (serves `/v1/models`), patten
  `httptest` + ganti `aigatewayBase`. Perlu diperluas untuk route baru.
- **Kunci keterbatasan (risiko utama):** virtual key LiteLLM umumnya dibatasi ke
  `llm_api_routes` + `/key/info` (lihat komentar di `aigateway.go` dan docs RBAC).
  `/key/health`, `/key/spend/report`, `/spend/logs`, `/key/list` BUTUH route
  ditambahkan ke `allowed_routes` key (admin gateway) atau key `proxy_admin`/master.
  Kalau key tidak diizinkan → endpoint return 403; frontend harus degrade
  per-seksi (jangan blank seluruh tab).

## Architecture / proposed approach

1. **Backend:** tambah relay di `internal/api/aigateway.go` (generic GET helper
   pakai `aigatewayBase` + Bearer key) dan registrasi route di `api.go`:
   `/api/aigateway/keyinfo` (kaya: alias/spend/max_budget/budget_duration/
   budget_reset_at/model_max_budget_usage/requests), `/api/aigateway/health`
   (`/key/health`), `/api/aigateway/spend` (`/key/spend/report`), dan
   `/api/aigateway/logs` (`/spend/logs` atau `/spend/logs/v2` dengan pagination).
   Pertahankan pola "key dari header, tak disimpan server". Perluas
   `aigatewayKeyInfo` ke struct lebih kaya (parse flat/wrapped, field hilang → 0/null).
2. **Frontend:** `web/src/ModelsView.tsx` — fetch paralel 4 endpoint saat key
   dimuat/refresh, tiap endpoint punya error sendiri; tampilkan kartu Info /
   Health / Usage / Logs. Pakai kelas existing (`.panel`, `.table-wrap`,
   `.pricing-table`, `.error-banner`, `.muted.small`); kartu kecil sederhana.
   Handle 403/404 per-seksi dengan pesan "requires gateway allowed_routes" /
   "unavailable" (jangan throw global).
3. **Tes:** perluas `aigateway_test.go` (fake per path) dengan TDD per handler.

## Proposed API surface (backend relay → LiteLLM)

| App route | LiteLLM route | Isi | Catatan auth |
| --- | --- | --- | --- |
| `/api/aigateway/keyinfo` | `GET /key/info?key=…` | alias, spend (total), max_budget, budget_duration/budget_reset_at, model_max_budget_usage, requests | key biasanya izinkan (`/key/info`) |
| `/api/aigateway/health` | `GET /key/health` | health status key | **perlu allowed_routes** (`/key/health`) atau key proxy_admin |
| `/api/aigateway/spend` | `GET /key/spend/report` (atau `/spend/llm/{key}`) | rincian spend per model/periode | **perlu allowed_routes** (`/key/spend/report`) |
| `/api/aigateway/logs` | `GET /spend/logs` & `/spend/logs/v2` (start_date/end_date/key/page) | log pemakaian (metadata; hindari isi prompt) | **perlu allowed_routes** (`/spend/logs`); cakupan team/key |

> Catatan "health status model": LiteLLM tidak punya endpoint "health per model"
> baku. Pilihan: `/key/health` (health key), `/health/readiness` (proxy ready,
> tanpa auth), dan `/model/info` (info konfigurasi model). Plan asumsikan
> `/key/health` + `/health/readiness` untuk kartu Health; /model/info hanya jika
> dibutuhkan (lihat open questions).

## Step-by-step tasks (setiap task: TDD — tulis test gagal → implement → pass → commit)

T1. **Verifikasi akses gateway (investigasi, bukan kode).**
   - Cek config/allowed_routes key di gateway (admin) atau coba langsung:
     `curl -s -H "Authorization: Bearer $KEY" http://10.30.103.19:4000/key/health`
     `curl -s -H "Authorization: Bearer $KEY" "http://10.30.103.19:4000/spend/logs?start_date=..."`
     `curl -s -H "Authorization: Bearer $KEY" "http://10.30.103.19:4000/key/spend/report?key=…"`
   - Catat mana yang 200 vs 403. Kalau 403 → butuh admin menambah ke
     `allowed_routes` (atau key proxy_admin). Output yang diharapkan: daftar
     endpoint yang berhasil + pesan 403 untuk yang tidak.
   - **Output:** tabel endpoint → status. Ini menentukan fungsi frontend (degrade).

T2. **Backend: helper generik + struct kaya (aigateway.go).**
   - Tambah `aigatewayGet(ctx, key, path, query) (body []byte, err error)`:
     GET `aigatewayBase+path` dengan `Authorization: Bearer <key>`, batasi body
     (mis 1<<20), return error jika non-200 (like `aigatewayKeyInfo`).
   - Perluas `aigatewayKeyInfo` → `aigatewayKeyInfoFull` yang juga menangkap
     `budget_duration`, `budget_reset_at`, `model_max_budget_usage`,
     `permille/.../usage` bila ada (defensif: field tak ada → zero/empty).
   - Verify: `go build ./...` & `go test ./internal/api/` (existing pass).

T3. **Backend: handler + route (api.go).**
   - `handleAIGatewayKeyInfo` (pakai `aigatewayKeyInfoFull`), 
     `handleAIGatewayKeyHealth` (`/key/health`), 
     `handleAIGatewaySpend` (`/key/spend/report`), 
     `handleAIGatewayLogs` (`/spend/logs` + query `start_date/end_date/key/page`,
     batasi limit; kembalikan rows atau `{rows,next}`).
   - Daftarkan di `api.go` mux (kelompok /api/aigateway/*). Semua: GET saja,
     `configured:false` bila tanpa key, error per-request.
   - Verify: `go build ./...` & `go vet ./...`.

T4. **Frontend: kartu (ModelsView.tsx).**
   - Fetch paralel saat key dimuat (`Promise.allSettled` per endpoint) →
     state `{info, health, spend, logs, errors}`.
   - Kartu **Info** (alias, spend, max_budget, % = spend/max_budget, budget
     duration/reset, jumlah model): baris label:value.
   - Kartu **Health**: status key (`/key/health`) + proxy readiness
     (`/health/readiness` langsung ke gateway, tanpa auth) — tampil ok/nggak.
   - Kartu **Usage**: spend per model (`model_max_budget_usage`) atau summary.
   - Kartu **Logs**: daftar baris log (time/model/tokens/cost bila ada) + paging
     (next/page); jangan tampilkan isi prompt jika tidak diizinkan/disarankan.
   - Error per-seksi: `error && <div className="error-banner">{…}</div>` spesifik
     ("gateway 403 — key perlu allowed_routes untuk /key/health").
   - Verify: `cd web && npx tsc --noEmit` (pass) & `npm run build`.

T5. **Tes backend (aigateway_test.go) — TDD per handler.**
   - Perluas fake: `fakeAIGatewayPath(t, path, body, status)` (generik).
   - `TestKeyInfoFull` (flat/wrapped, budget_duration/reset/usage ada & tak ada).
   - `TestKeyHealth` (200/403), `TestSpendReport` (200/403), 
     `TestLogs` (rows + pagination param + empty non-nil slice).
   - `TestHandleXxxNoKey` (configured false), `TestHandleXxxNon200`.
   - Verify: `go test ./internal/api/ -run AIGateway -v` (pass); commit per task.

T6. **Verifikasi manual (end-to-end).**
   - `./run.sh` (atau build+run), buka Models, simpan key.
   - Kartu Info/Health/Usage/Logs muncul; dengan key yang **tidak** diizinkan
     satu route → tampil pesan "not allowed" untuk seksi itu (jangan blank total).
   - `cd web && npx tsc --noEmit` pass; `go test ./internal/api/` pass.
   - Pastikan key tidak muncul di log server (relay hanya forward header).

## Tests / validation (ringkas)

- Backend: `go test ./internal/api/ -run AIGateway -v` — kasus flat/wrapped,
  field hilang, 403, empty non-nil, pagination logs. TDD per handler.
- Frontend: `cd web && npx tsc --noEmit` & `npm run build`.
- Manual: `./run.sh`, set key, cek 4 kartu; pakai key "terbatas" vs "diizinkan"
  untuk lihat degrade; pastikan tidak ada key di server log.

## Risks, tradeoffs, open questions

- **Akses route / allowed_routes:** paling besar. Kalau key tidak diizinkan,
  fitur sebagian tidak bisa berjalan tanpa perubahan config gateway (di luar
  repo) atau master key (JANGAN simpan master di browser). Solusi: degrade
  per-seksi + dokumentasikan kebutuhan allowed_routes; pertimbangkan opsi
  "admin memasukkan master key" hanya jika pengguna nyaman (tidak disarankan).
- **Health per model:** ambigu — pakai `/key/health` (key) + `/health/readiness`
  (proxy); `/model/info` hanya bila dibutuhkan. Konfirmasi dengan user.
- **Logs:** volume & bentuk (`/spend/logs` vs `/v2`); butuh paging/limit dan
  kepekaan privasi (jangan tampilkan prompt/completion jika tidak diizinkan).
- **Versi LiteLLM:** bentuk `/key/info` (flat/wrapped) & field berbeda versi —
  parse defensif; sebaiknya tangkap response nyata dulu.
- **aigatewayBase** hardcoded (var untuk tes). Bisa di-envkan (YAGNI untuk now).
- Keamanan: jangan simpan key/master server-side; jangan log header.

Open questions (ke user):
1. "Health status model" = health key (`/key/health`), proxy readiness
   (`/health/readiness`), atau info per model (`/model/info`)?
2. Key user itu `llm_api` (perlu allowed_routes) atau `proxy_admin`? Bisa
   admin menambah route, atau kita asumsikan degrade-403?
3. Logs: cakupan (key ini saja?), rentang waktu, dan butuh paging berapa?

## Out of scope / future
- Env-var untuk `aigatewayBase`; caching/spend real-time; chart interaktif;
  manajemen key (generate/update/delete) dari UI.

## Commit convention
Satu commit per task (T2..T5), pesan: `feat(aigateway): …` / `test(aigateway): …`.
