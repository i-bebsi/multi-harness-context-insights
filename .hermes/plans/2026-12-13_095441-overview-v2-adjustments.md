# Plan — Penyesuaian Overview v2: Harness & Paths di bawah, toolbar → topbar, lebar kartu fixed

> Mode: PLAN. Tidak ada kode repo yang diubah sampai plan ini dieksekusi.
> Setiap snippet final — salin apa adanya. FE tidak punya test runner, jadi
> verifikasi per task = `npm run build` (tsc strict) dan verifikasi akhir =
> cek DOM via ego-browser dengan expected output eksplisit.

## Goal

Menyesuaikan tab **Overview v2** yang sudah ada: (1) panel **Harness & Paths**
pindah ke bagian paling bawah, (2) `<section class="v2-toolbar">` diganti
`<header class="topbar">` bergaya header Overview existing, (3) lebar kartu
konsisten/fixed sehingga tidak melebar mengikuti konten.

## Konteks current state (sudah diverifikasi)

Repo bersih (`git status` kosong), v2 sudah diimplementasikan pada commit
`a2f7dd6`. File terkait:

| File | Isi relevan |
|---|---|
| `web/src/OverviewV2.tsx` (474 baris) | toolbar `v2-toolbar` (133–169), panel toggle `showPaths && <section className="panel v2-paths">` (171–197), fetch adapters sendiri (121–127), state `showPaths`/`adapters` (96–97) |
| `web/src/App.tsx` (997 baris) | global `<header className="topbar">` (567–598: `<div><h1>+<p>` kiri, `<div className="topbar-right">` kanan); state `adapters` milik App (sudah di-fetch untuk Overview v1 di effect yang sama, selalu jalan di semua view); render `<OverviewV2 … tick={tick} …/>` (681–692) |
| `web/src/styles.css` (921 baris) | `.topbar` (125–150: flex, space-between, h1 1.6rem, p muted; `.topbar-right` flex wrap end), `.range-group` (205), `.date-range` (318), `.field` (306), `.grid.two` sudah `minmax(0,1fr)` (366); blok v2 di 854–921 |

Akar masalah lebar kartu: grid `repeat(N, 1fr)` ≡ `minmax(auto, 1fr)` —
kolom tidak boleh lebih sempit dari *min-content*-nya, jadi nama panjang tanpa
spasi (mis. `deepseek/deepseek-v4-pro`) **melebarkan satu kolom** dan kartu
jadi tidak sama. `.rb-name` juga flex item tanpa `min-width: 0` sehingga
ellipsis-nya tidak pernah aktif. Perbaikan: `minmax(0, 1fr)` + `min-width: 0`
pada item grid + `min-width: 0` pada elemen yang di-truncate.

## Pendekatan

- **Harness & Paths** selalu dirender sebagai panel terakhir di bawah
  (konsisten dengan panel "Harness status" v1 yang memang di bawah); data
  `adapters` dikirim dari App sebagai prop (DRY — hapus fetch & state
  duplikat di v2). Tombol ⚙ jadi anchor `#v2-paths` yang melompat ke panel.
- **Toolbar** diganti `<header className="topbar v2-topbar">` dengan struktur
  interior sama dengan topbar global (blok judul kiri, `.topbar-right`
  kanan) sehingga styling-nya identik dengan header existing; `.v2-toolbar`
  dan aturan turunannya dihapus dari CSS.
- **Lebar kartu**: murni CSS — `minmax(0, 1fr)` di `.v2-kpis` dan
  `.v2-lists`, `min-width: 0` pada item, ellipsis pada `.rb-name` dan
  `.legend-label`. Tidak ada perubahan backend.

## Task 0 — Baseline (2 mnt)

```bash
cd /Users/bsi-2500011/Project/AI/multi-harness-context-insights
git status --short          # expected: kosong
make test                   # expected: semua package "ok"
cd web && npm run build     # expected: "✓ built in ..." tanpa error TS
```

## Task 1 — Harness & Paths ke bawah + `adapters` dari App (10 mnt)

Semua edit di `web/src/OverviewV2.tsx` kecuali 1f.

**1a — props + hapus state duplikat.** Ganti:

```tsx
export default function OverviewV2({
  range, from, to, harness, project, tick,
  onRange, onFrom, onTo, onHarness,
}: {
  range: string
  from: string
  to: string
  harness: string
  project: string
  tick: number
  onRange: (v: string) => void
  onFrom: (v: string) => void
  onTo: (v: string) => void
  onHarness: (v: string) => void
}) {
  const [data, setData] = useState<OverviewV2Data | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [showPaths, setShowPaths] = useState(false)
  const [adapters, setAdapters] = useState<Adapter[] | null>(null)
```

dengan:

```tsx
export default function OverviewV2({
  range, from, to, harness, project, tick, adapters,
  onRange, onFrom, onTo, onHarness,
}: {
  range: string
  from: string
  to: string
  harness: string
  project: string
  tick: number
  adapters: Adapter[]
  onRange: (v: string) => void
  onFrom: (v: string) => void
  onTo: (v: string) => void
  onHarness: (v: string) => void
}) {
  const [data, setData] = useState<OverviewV2Data | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
```

**1b — hapus effect fetch adapters** (blok berikut dihapus seluruhnya):

```tsx
  useEffect(() => {
    if (!showPaths || adapters) return
    fetch('api/adapters/status')
      .then((r) => r.json() as Promise<{ adapters: Adapter[] }>)
      .then((a) => setAdapters(a.adapters))
      .catch(() => setAdapters([]))
  }, [showPaths, adapters])

```

**1c — tombol ⚙ jadi anchor.** Ganti:

```tsx
        <button
          className={`btn-small ${showPaths ? 'active' : ''}`}
          onClick={() => setShowPaths((v) => !v)}
          aria-pressed={showPaths}
        >
          ⚙ Harness &amp; Paths
        </button>
```

dengan:

```tsx
        <a className="btn-small" href="#v2-paths" title="Jump to Harness & Paths">
          ⚙ Harness &amp; Paths
        </a>
```

**1d — hapus panel toggle di atas** (blok berikut dihapus seluruhnya,
termasuk baris kosong setelahnya):

```tsx
      {showPaths && (
        <section className="panel v2-paths">
          <div className="panel-head">
            <h2>Harness &amp; Paths</h2>
            <span className="muted">read-only sources</span>
          </div>
          {!adapters ? (
            <p className="muted">Loading…</p>
          ) : adapters.length === 0 ? (
            <p className="muted">No adapters reported.</p>
          ) : (
            <ul className="v2-path-list">
              {adapters.map((a) => (
                <li key={a.name}>
                  <span className={`dot ${a.found ? 'on' : ''}`} />
                  <strong>{a.label}</strong>
                  <code>{a.path || 'path not configured'}</code>
                  <span className="muted small">
                    {fmtInt(a.sessions)} sessions · {fmtInt(a.events)} events · {fmtInt(a.files)} files
                  </span>
                  {a.last_error && <span className="error small">{a.last_error}</span>}
                </li>
              ))}
            </ul>
          )}
        </section>
      )}
```

**1e — panel di bawah.** Ganti penutup komponen:

```tsx
        </>
      )}
    </>
  )
}

function DualChart({ days, title }: { days: Daily[]; title: string }) {
```

dengan:

```tsx
        </>
      )}

      <section className="panel v2-paths" id="v2-paths">
        <div className="panel-head">
          <h2>Harness &amp; Paths</h2>
          <span className="muted">read-only sources</span>
        </div>
        {adapters.length === 0 ? (
          <p className="muted">No adapters reported.</p>
        ) : (
          <ul className="v2-path-list">
            {adapters.map((a) => (
              <li key={a.name}>
                <span className={`dot ${a.found ? 'on' : ''}`} />
                <strong>{a.label}</strong>
                <code>{a.path || 'path not configured'}</code>
                <span className="muted small">
                  {fmtInt(a.sessions)} sessions · {fmtInt(a.events)} events · {fmtInt(a.files)} files
                </span>
                {a.last_error && <span className="error small">{a.last_error}</span>}
              </li>
            ))}
          </ul>
        )}
      </section>
    </>
  )
}

function DualChart({ days, title }: { days: Daily[]; title: string }) {
```

**1f — `web/src/App.tsx`**: kirim `adapters`. Ganti

```tsx
          project={project}
          tick={tick}
          onRange={(v) => change(setRange, v)}
```

dengan

```tsx
          project={project}
          tick={tick}
          adapters={adapters}
          onRange={(v) => change(setRange, v)}
```

(Tipe `Adapter` milik App punya field lebih (`detail?`); structurally
assignable ke tipe `Adapter` di OverviewV2 — tsc menerima.)

**1g — `web/src/styles.css`**: ganti

```css
.v2-path-list code { font-size: 12px; }
```

dengan

```css
.v2-paths { scroll-margin-top: 1rem; }
.v2-path-list code { font-size: 12px; overflow-wrap: anywhere; min-width: 0; }
```

Verifikasi: `cd web && npm run build` → expected `✓ built`.
Commit: `cd .. && git add -A && git commit -m "Move Harness & Paths to the bottom of Overview v2"`

## Task 2 — `<section class="v2-toolbar">` → `<header class="topbar v2-topbar">` (10 mnt)

**2a — `web/src/OverviewV2.tsx`**: ganti seluruh blok toolbar (sekarang
berisi anchor hasil 1c):

```tsx
      <section className="v2-toolbar">
        <strong className="v2-brand">Context Insights</strong>
        <a className="btn-small" href="#v2-paths" title="Jump to Harness & Paths">
          ⚙ Harness &amp; Paths
        </a>
        <label className="field">
          Harness
          <select value={harness} onChange={(e) => onHarness(e.target.value)}>
            <option value="all">All</option>
            <option value="hermes">Hermes</option>
            <option value="opencode">OpenCode</option>
            <option value="claude-code">Claude Code</option>
          </select>
        </label>
        <span className="v2-badge">v{data?.version ?? '…'}</span>
        <span className="spacer" />
        {RANGE_CHIPS.map(([value, label]) => (
          <button
            key={value}
            className={range === value ? 'chip active' : 'chip'}
            onClick={() => onRange(value)}
          >
            {label}
          </button>
        ))}
        {range === 'custom' && (
          <span className="date-range">
            <input type="date" value={from} onChange={(e) => onFrom(e.target.value)} />
            <span>→</span>
            <input type="date" value={to} onChange={(e) => onTo(e.target.value)} />
          </span>
        )}
      </section>
```

dengan header yang meniru struktur topbar global (judul kiri, kontrol kanan
di `.topbar-right`, chip dibungkus `.range-group`, tanggal pakai `.date-range`
existing):

```tsx
      <header className="topbar v2-topbar">
        <div>
          <h1>Context Insights</h1>
          <p>{rangeLabel(range, from, to)}</p>
        </div>
        <div className="topbar-right">
          <a className="btn-small" href="#v2-paths" title="Jump to Harness & Paths">
            ⚙ Harness &amp; Paths
          </a>
          <label className="field">
            Harness
            <select value={harness} onChange={(e) => onHarness(e.target.value)}>
              <option value="all">All</option>
              <option value="hermes">Hermes</option>
              <option value="opencode">OpenCode</option>
              <option value="claude-code">Claude Code</option>
            </select>
          </label>
          <span className="v2-badge">v{data?.version ?? '…'}</span>
          <div className="range-group" role="group" aria-label="Time range">
            {RANGE_CHIPS.map(([value, label]) => (
              <button
                key={value}
                className={range === value ? 'chip active' : 'chip'}
                onClick={() => onRange(value)}
              >
                {label}
              </button>
            ))}
          </div>
          {range === 'custom' && (
            <div className="date-range">
              <input type="date" value={from} onChange={(e) => onFrom(e.target.value)} />
              <span>→</span>
              <input type="date" value={to} onChange={(e) => onTo(e.target.value)} />
            </div>
          )}
        </div>
      </header>
```

`rangeLabel` sudah di-import di file ini (baris 3). Tidak ada override CSS
tambahan: `.topbar`, `.topbar h1/p`, `.topbar-right`, `.field`, `.range-group`,
`.chip`, `.date-range`, `.btn-small` sudah ada — hasilnya identik dengan
header global (termasuk media query `max-width: 680px` yang membuat `.topbar`
menjadi kolom).

**2b — `web/src/styles.css`**: hapus aturan toolbar lama. Ganti:

```css
.v2-toolbar { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; margin-bottom: 12px; }
.v2-brand { font-size: 15px; }
.v2-badge {
  font-size: 11px; padding: 2px 8px; border-radius: 999px;
  background: var(--accent-soft); color: var(--accent-text); border: 1px solid var(--border);
}
.v2-toolbar .spacer { flex: 1; }
.v2-toolbar .date-range { display: inline-flex; align-items: center; gap: 6px; }
```

dengan:

```css
.v2-badge {
  font-size: 11px; padding: 2px 8px; border-radius: 999px;
  background: var(--accent-soft); color: var(--accent-text); border: 1px solid var(--border);
}
```

Verifikasi: `cd web && npm run build` → expected `✓ built`; pastikan tidak
ada lagi referensi `v2-toolbar`/`v2-brand`:
`grep -n "v2-toolbar\|v2-brand" src/*.tsx src/styles.css` → expected: kosong.
Commit: `cd .. && git add -A && git commit -m "Restyle Overview v2 toolbar as the existing topbar header"`

## Task 3 — Lebar kartu fixed/konsisten (CSS saja, 10 mnt)

Semua edit di `web/src/styles.css`.

**3a — grid hero + KPI.** Ganti:

```css
.v2-hero {
  display: grid; gap: 14px; margin-bottom: 14px;
  grid-template-columns: 280px minmax(0, 1fr) 250px;
}
.v2-kpis { display: grid; grid-template-columns: repeat(2, 1fr); gap: 10px; align-content: start; }
.v2-kpi { min-height: 92px; }
@media (max-width: 1100px) {
  .v2-hero { grid-template-columns: 1fr; }
  .v2-kpis { grid-template-columns: repeat(3, 1fr); }
}
@media (max-width: 700px) {
  .v2-kpis { grid-template-columns: repeat(2, 1fr); }
}
```

dengan:

```css
.v2-hero {
  display: grid; gap: 14px; margin-bottom: 14px;
  grid-template-columns: 280px minmax(0, 1fr) 250px;
}
.v2-hero > * { min-width: 0; }
.v2-kpis { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 10px; align-content: start; }
.v2-kpi { min-height: 92px; min-width: 0; }
.v2-kpi strong, .v2-kpi .kpi-sub { overflow-wrap: anywhere; }
@media (max-width: 1100px) {
  .v2-hero { grid-template-columns: minmax(0, 1fr); }
  .v2-kpis { grid-template-columns: repeat(3, minmax(0, 1fr)); }
}
@media (max-width: 700px) {
  .v2-kpis { grid-template-columns: repeat(2, minmax(0, 1fr)); }
}
```

**3b — legend donut.** Ganti:

```css
.legend li { display: grid; grid-template-columns: 12px 1fr auto auto; gap: 8px; align-items: center; font-size: 13px; }
```

dengan:

```css
.legend li { display: grid; grid-template-columns: 12px minmax(0, 1fr) auto auto; gap: 8px; align-items: center; font-size: 13px; }
```

dan ganti:

```css
.legend-label { color: var(--text); }
```

dengan:

```css
.legend-label { color: var(--text); min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
```

**3c — grid 4 panel list.** Ganti:

```css
.v2-lists { display: grid; gap: 14px; grid-template-columns: repeat(4, 1fr); margin-bottom: 14px; }
@media (max-width: 1100px) { .v2-lists { grid-template-columns: repeat(2, 1fr); } }
@media (max-width: 700px) { .v2-lists { grid-template-columns: 1fr; } }
```

dengan:

```css
.v2-lists { display: grid; gap: 14px; grid-template-columns: repeat(4, minmax(0, 1fr)); margin-bottom: 14px; }
.v2-lists > .panel { min-width: 0; }
@media (max-width: 1100px) { .v2-lists { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
@media (max-width: 700px) { .v2-lists { grid-template-columns: minmax(0, 1fr); } }
```

**3d — nama di RankList: ellipsis aktif.** Ganti:

```css
.rb-name { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
```

dengan:

```css
.rb-name { flex: 1 1 auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
```

Catatan: `.grid.two` (panel donut) sudah `minmax(0, 1fr)` — tidak diubah.
Verifikasi: `cd web && npm run build` → expected `✓ built`.
Commit: `cd .. && git add -A && git commit -m "Fix Overview v2 card widths with minmax(0,1fr) and ellipsis"`

## Task 4 — Build penuh + verifikasi runtime (15 mnt)

1. `make test && make build` → expected: semua `ok`, `✓ built`, go build
   sukses. `git status --short` → expected kosong (dist sudah ikut commit
   Task 1–3; kalau ada diff dist, commit: `git add -A && git commit -m "Rebuild embedded bundle"`).
2. Salin DB produksi (DB asli tidak disentuh):

```bash
sqlite3 ~/.agent-context-insights/insights.db ".backup '$TMPDIR/aci-v2b-verify.db'"
```

3. Jalankan server probe sebagai proses **background** (terminal
   `background=true`; jangan pakai `&` di foreground):

```bash
/Users/bsi-2500011/Project/AI/multi-harness-context-insights/bin/agent-context-insights \
  --db-path "$TMPDIR/aci-v2b-verify.db" \
  --pricing "$HOME/.agent-context-insights/pricing.json" --port 9131 --no-watch
```

4. `for i in 1 2 3 4 5; do curl -s -m 3 http://127.0.0.1:9131/api/health && break || sleep 2; done`
   → expected JSON `"ok":true`.
5. Cek DOM dengan ego-browser (`ego-browser skill` dulu bila belum;
   `waitForSelector` harus match tepat satu elemen; tutup dengan
   `task.finish({ keep: [] })`):

```bash
ego-browser nodejs <<'EOF'
const task = await taskSpace("verify overview v2 adjustments");
const page = task.page("p1");
await page.goto("http://127.0.0.1:9131/", { timeout: 20000 });
await page.waitForSelector("loc=css:.view-switch", { state: "visible", timeout: 15000 });
await page.click("loc=role:button[name='Overview v2']");
await page.waitForSelector("loc=css:.v2-hero", { state: "visible", timeout: 15000 });
const info = await page.evaluate(() => {
  const w = (sel) => Array.from(document.querySelectorAll(sel)).map((e) => Math.round(e.getBoundingClientRect().width));
  const paths = document.querySelector("#v2-paths");
  const app = document.querySelector(".app");
  const header = document.querySelector(".v2-topbar");
  return {
    topbarCount: document.querySelectorAll("header.topbar").length,
    oldToolbar: !!document.querySelector(".v2-toolbar"),
    v2HeaderIsTopbar: header?.classList.contains("topbar") ?? false,
    v2Title: header?.querySelector("h1")?.textContent?.trim(),
    v2Subtitle: header?.querySelector("p")?.textContent?.trim(),
    v2Right: Array.from(header?.querySelectorAll(".topbar-right > *") ?? []).map((e) => e.className || e.tagName),
    chips: header?.querySelectorAll(".range-group .chip").length,
    gearHref: header?.querySelector("a.btn-small")?.getAttribute("href"),
    pathsExists: !!paths,
    pathsIsLast: app?.lastElementChild === paths,
    pathsAfterLists: !!paths && !!document.querySelector(".v2-lists") &&
      (document.querySelector(".v2-lists").compareDocumentPosition(paths) & Node.DOCUMENT_POSITION_FOLLOWING) !== 0,
    pathItems: document.querySelectorAll("#v2-paths .v2-path-list li").length,
    widths: { lists: w(".v2-lists .panel"), kpis: w(".v2-kpis .kpi"), two: w(".grid.two .panel") },
    ellipsized: Array.from(document.querySelectorAll(".rb-name")).filter((e) => e.scrollWidth > e.clientWidth).length,
  };
});
console.log(JSON.stringify(info, null, 1));
const shot = await page.screenshot();
console.log("screenshot=" + shot);
await page.click("loc=role:button[name='Overview']");
console.log("v1-intact=" + await page.evaluate(() =>
  document.querySelectorAll("header.topbar").length === 1 && !!document.querySelector(".filters") && !!document.querySelector(".kpi-grid")));
await task.finish({ keep: [] });
EOF
```

Expected:
- `topbarCount` = **2** (global + v2), `oldToolbar` = **false**, `v2HeaderIsTopbar` = **true**
- `v2Title` = `"Context Insights"`, `v2Subtitle` = `"Today"` (range default)
- `v2Right` = `["btn-small","field","v2-badge","range-group"]` (tanpa `date-range` karena range Today)
- `chips` = **5**, `gearHref` = `"#v2-paths"`
- `pathsExists` = **true** tanpa klik apa pun, `pathsIsLast` = **true**, `pathsAfterLists` = **true**, `pathItems` = **3**
- `widths.lists` 4 nilai identik, `widths.kpis` 6 nilai identik, `widths.two` 2 nilai identik (selisih ≤ 1 px)
- `ellipsized` ≥ 0 (informasional; > 0 berarti nama panjang ter-truncate, bukan melebarkan kartu)
- `v1-intact` = **true**
- Screenshot: inspeksi (`vision_analyze`) — dua header dengan gaya sama, 4 kartu list sama lebar, panel Harness & Paths di paling bawah.

6. `kill <PID server probe>`; `rm -f "$TMPDIR/aci-v2b-verify.db"`.

## Task 5 — Dokumentasi (5 mnt)

`docs/user-manual.md` baris 338–340. Ganti:

```markdown
The **Overview v2** tab is an alternative dashboard layout with its own toolbar
(range chips, harness select and a ⚙ **Harness & Paths** button that lists the
read-only source paths per harness). The global filter bar is hidden on this tab.
```

dengan:

```markdown
The **Overview v2** tab is an alternative dashboard layout. Its header uses the
same topbar style as the main Overview (title, range chips, harness select and
version badge); the global filter bar is hidden on this tab. The ⚙ **Harness &
Paths** link jumps to the **Harness & Paths** panel at the bottom of the page,
which lists the read-only source paths per harness. Card widths in the KPI,
donut and ranking grids are fixed (equal columns), so long model or project
names are truncated with an ellipsis instead of stretching a card.
```

`README.md`: `grep -n "Overview v2" -A4 README.md` — bila butirnya menyebut
tombol ⚙ yang membuka daftar path, sesuaikan menjadi "a Harness & Paths panel
at the bottom"; bila tidak menyebutnya, biarkan.
Commit: `git add -A && git commit -m "Document Overview v2 layout adjustments"`

---

## Risiko & open questions

1. **Interpretasi permintaan #2** — diterapkan sebagai *header kedua* bergaya
   topbar global (judul kiri, kontrol kanan). Alternatif: menyatukan kontrol
   v2 ke dalam `topbar-right` global dan menghapus header v2 — ditolak karena
   akan menumpuk 5 chip + select + badge + tanggal bersama view-switch/live/
   tema/refresh. Mudah diubah jika diinginkan.
2. **Dua `<h1>`** di halaman v2 (global "Agent Context Insights" + v2
   "Context Insights") — trade-off a11y; alternatif: `h2` dengan styling
   `.topbar h1` yang sama.
3. **Harness & Paths selalu tampil** (bukan toggle) — konsisten dengan v1;
   ⚙ menjadi anchor. Alternatif: toggle + `scrollIntoView` (lebih banyak
   kode). Selama `adapters` App belum termuat, panel sebentar menampilkan
   "No adapters reported."
4. **Nama panjang kini ter-truncate** (ellipsis) alih-alih melebarkan kartu.
   Jika ingin wrap, ganti `white-space: nowrap` pada `.rb-name` /
   `.legend-label` menjadi `normal`.
5. **Heatmap 365 sel** di kolom Activity 250 px tetap scroll horizontal —
   di luar scope (bukan lebarnya yang berubah mengikuti konten).
6. Build FE menulis `internal/api/static/dist` — dist ikut ter-commit per
   task (repo melacak dist).
