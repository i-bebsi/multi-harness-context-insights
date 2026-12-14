# Fix OpenCode blank page + API Key card refinements

## Goal
Perbaiki crash halaman kosong saat filter harness = OpenCode (dan harden terhadap `null` JSON), lalu terapkan 3 penyempurnaan card: rename "Alias Key"→"API Key", tambah `$` pada `/max_budget`, dan tampilkan total_spend di bawah API key.

## Current context / assumptions
- Backend Go: `internal/api/api.go` & `internal/api/overview_v2.go`; FE React/TS: `web/src/OverviewV2.tsx`, `web/src/format.ts`.
- Root cause blank page (TERKONFIRMASI): `queryGroups` (`internal/api/api.go:724`) memakai `var out []groupStat` → bila filter (mis. `harness=opencode`) menghasilkan 0 baris, return **nil slice** → JSON `by_project: null`. `OverviewV2.tsx:328` menulis `data?.by_project.length ?? 0` — optional chaining hanya melindungi `data`, bukan `data.by_project`, jadi `null.length` → `TypeError`, React unmount → layar putih.
- Semua helper query lain sudah memakai `make([]xxx, 0, n)` (non-nil) kecuali `queryGroups` (satu-satunya pengecualian).
- `fmtPrice` (`web/src/format.ts:8-11`) TIDAK menambahkan `$` (hanya `fmtCost`/`fmtCost2` yang `$`). Jadi baris Actual Cost kini `$4.84/20` — max_budget kurang `$`. User minta `$4.84/$20`.
- `ll.spend` (AIGateway `/key/info`) = spend total kumulatif key; dipakai untuk total_spend.
- Security Error `"Content at http://127.0.0.1:9120/ may not load or link to file:///."` — TIDAK ada referensi `file://` di manapun di `web/src`/`index.html` (sudah digrep; 0 hit). Kemungkinan konsol noise dari DevTools/export html2canvas, bukan dari kode dashboard. Setelah crash fix, verifikasi ulang; jika masih muncul, klasifikasikan sebagai noise benign (dokumentasikan saja).

## Architecture / proposed approach
1. Fix akar bug di backend: `queryGroups` kembalikan `[]` (bukan `null`) → `by_project`/`by_harness` selalu array. Ini perbaikan kelas (query kueri lain sudah benar).
2. Hardening FE: semua akses `.length` pada `data.*` memakai `?? []` agar tak ada field lain yang bisa crash.
3. UI: rename label card, tambah `$` pada max_budget, dan sub card API Key menampilkan total spend.

---

## Step-by-step tasks

### Task 1 (TDD) — backend: queryGroups return non-nil slice
File: `internal/api/api.go`, `internal/api/overview_v2_test.go`

RED — tulis test dulu. Tambah ke `overview_v2_test.go`:
```go
// queryGroups must return an empty, non-nil slice (JSON []) when the filter
// matches no rows. A nil slice would marshal to "null" and crash the
// frontend (e.g. Overview).length access (blank page on harness=opencode).
func TestQueryGroupsEmptyNonNull(t *testing.T) {
	f := filt{harness: "opencode-that-does-not-exist", from: 0, to: 1700000000}
	got, err := queryGroups(v2Handler(t).db, f, true, 20)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil {
		t.Fatal("queryGroups returned nil slice; want empty non-nil [] so JSON stays []")
	}
	if len(got) != 0 {
		t.Fatalf("queryGroups = %d rows, want 0", len(got))
	}
}
```
(Cek bahwa `v2Handler(t)` / `filt` struct tersedia — sudah dipakai oleh test lain di file yang sama; sesuaikan nama helper bila `db` diakses lewat getter.)

Jalankan → PASTIKAN GAGAL (RED):
```
go test ./internal/api/ -run TestQueryGroupsEmptyNonNull
# expected: FAIL (queryGroups returned nil slice ...)
```

GREEN — ubah `internal/api/api.go:724`:
```go
var out []groupStat
```
menjadi:
```go
out := make([]groupStat, 0, limit)
```

Jalankan → PASTIKAN PASS:
```
go test ./internal/api/ -run TestQueryGroupsEmptyNonNull
# expected: ok
```

Regresi penuh:
```
go test ./internal/api/
# expected: ok (semua pass, termasuk TestOverviewV2Sections yang memeriksa by_project/by_harness)
```

Commit:
```
git add internal/api/api.go internal/api/overview_v2_test.go
git commit -m "api: queryGroups returns empty [] (not null) so overview JSON never crashes the FE"
```

### Task 2 (FE) — harden by_project.length
File: `web/src/OverviewV2.tsx:328`

Ubah:
```tsx
sub={`${data?.by_project.length ?? 0} proj · ${fmtTokens(k.total_tokens)}`}
```
menjadi:
```tsx
sub={`${(data?.by_project ?? []).length} proj · ${fmtTokens(k.total_tokens)}`}
```
(Guard ini penting walau Task 1 sudah fix backend — mencegah crash bila ada field lain sejenis.)

Verifikasi: `cd web && npm run build` (tsc clean). Commit:
```
git add web/src/OverviewV2.tsx
git commit -m "overview: guard by_project.length with ?? []"
```

### Task 3 (FE) — tambah '$' pada max_budget
File: `web/src/OverviewV2.tsx:243`

Ubah:
```tsx
<>{fmtCost2(ll.spend)}<span className="kpi-budget">/{fmtPrice(ll.max_budget)}</span></>
```
menjadi:
```tsx
<>{fmtCost2(ll.spend)}<span className="kpi-budget">/{'$' + fmtPrice(ll.max_budget)}</span></>
```
Efek: `$4.84` + `/ $20` → tampil `"$4.84/$20"`.

Verifikasi cepat (format):
```
node -e "
const fmtCost2=n=>'\$'+(n||0).toFixed(2);
const fmtPrice=n=>{if(!n)return'0';return n.toFixed(4).replace(/0+\$/,'').replace(/\.\$/,'')};
console.log(fmtCost2(4.8352)+'/'+('\$'+fmtPrice(20))); // expect $4.84/$20
"
```
Commit:
```
git add web/src/OverviewV2.tsx
git commit -m "overview: show $ on max_budget in Actual Cost (e.g. \$4.84/\$20)"
```

### Task 4 (FE) — rename 'Alias Key' → 'API Key' + total_spend di bawahnya
File: `web/src/OverviewV2.tsx:271-285`

Ubah card Alias Key menjadi:
```tsx
<Kpi
  label="API Key"
  value={!ll ? '—' : ll.configured ? ll.alias || '(no alias)' : 'not configured'}
  valueClass={ll && !ll.configured ? 'kpi-sm' : undefined}
  sub={ll?.configured ? `total spend ${fmtCost2(ll.spend)}` : 'AIGateway API key'}
>
  <button
    className="kpi-action"
    title="Set AIGateway API key"
    aria-label="Set AIGateway API key"
    onClick={() => setShowKeyInput(true)}
  >
    🔑
  </button>
</Kpi>
```
- Label card: "API Key".
- value tetap menampilkan alias key (atau `(no alias)`).
- Sub (baris di bawah value alias) menjadi "total spend $X" saat key ter-set → inilah total_spend di bawah alias key.
- Saat belum dikonfigurasi, sub tetap hint "AIGateway API key".

Verifikasi: `cd web && npm run build` (tsc clean). Commit:
```
git add web/src/OverviewV2.tsx
git commit -m "overview: rename Alias Key -> API Key, show total spend under the key"
```

### Task 5 (compile + render) — build FE & binary
```
cd web && npm run build && cd .. && make build
```
PATH keluar: `internal/api/static/dist/assets/...` + binary ter-rebuild. Lalu:
```
make test   # backend + (jika ada FE test) semua pass
```

### Task 6 (verifikasi end-to-end — bug blank + UI)
1. Grep hasil build untuk memastikan guard ikut:
   ```
   grep -o 'by_project' internal/api/static/dist/assets/index-*.js | head -1   # still present; guard baked in via rebuild
   ```
2. Probe browser (taskSpace), jalankan ulang server lokal (contoh port 9131, DB backup dari `~/.agent-context-insights/insights.db`):
   - Set `localStorage['aci-aigateway-key']` ke nilai asli/sample.
   - Pilih filter harness = **opencode** → pastikan halaman TIDAK blank, card Overview v2 tampil, section "By Project" render "0 proj".
   - Buka console → tidak ada `TypeError: can't access property "length"`.
   - Periksa card: label "API Key", sub "total spend $X"; card Actual Cost tampil `$4.84/$20` (nilai sample).
   - Catat apakah Security Error `file://` masih muncul di console. Jika masih & tidak dari kode app: dokumentasikan sebagai noise DevTools (bukan blocker), beri tahu user.

### Task 7 — commit & push
```
git add -A
git commit -m "overview: fix OpenCode blank page, API Key card, max-budget \$"
git push origin main
```
Verifikasi push: `git log --oneline -1` → hash terbaru; `git status` clean; push output `origin main`.

---

## Tests / validation
- Backend TDD: `TestQueryGroupsEmptyNonNull` RED→GREEN (Task 1), lalu `go test ./internal/api/` penuh.
- FE: `npm run build` (tsc type-check) tiap task FE; `make build`; `make test`.
- Manual/probe: filter harness=opencode tidak blank, none `by_project` TypeError di console, card API Key + Actual Cost sesuai (Task 6).

## Risks, tradeoffs, and open questions
- Risk: bila helper test `v2Handler(t).db` tidak ber-nama `db`, sesuaikan akses (cek struct `Server`) — minor.
- Risk: `filt` field harness mungkin perlu format persis; gunakan nilai yang dijamin tidak match (prefix tidak ada di fixture).
- Open question (klaim ke user): Security Error `file://` — setelah Task 2/6, pastikan apakah itu noise DevTools (tidak berasal dari kode app; tidak ada referensi file:// di FE). Tidak ada perbaikan kode yang diperlukan untuk itu kecuali muncul konsisten dari fitur (mis. Export PDF) — jika begitu, tangani terpisah setelah repro.
- Tradeoff: total_spend menggunakan `ll.spend` (kumulatif lifetime key), identik dengan pembilang Actual Cost; tidak ada field terpisah di `/key/info` untuk "total spend" selain `spend`.
