# Make Harness Insights maintainable across its three run modes

## Goal
Satuakan/ kecilkan duplikasi build di ketiga mode keluaran (script `.sh`/`.ps1`, Docker,
dan installer standalone Tauri), perkenalkan sumber versi tunggal + pipeline release otomatis,
dan tambah gate lint/test + smoke test per mode, supaya maintenance & pengembangan lanjutan
mudah dan konsisten.

## Current context / assumptions
Tiga cara menjalankan/mendistribusikan (sudah ada):
1. **Script** (mac/Linux & Windows): `build.sh`/`run.sh` (bash) dan `build.ps1`/`run.ps1`
   (PowerShell). Build frontend (`npm ci && npm run build` di `web/`) + Go binary
   (`CGO_ENABLED=0 go build ... ./cmd/auditd`) ke `bin/agent-context-insights[.exe]`.
   Juga `sync.sh` (sinkron DB snapshot ke `./data` untuk docker) dan
   `desktop/download-artifacts.sh` (unduh artefak CI ke `dist/`).
2. **Docker**: `Dockerfile` (multi-stage: node build frontend → golang build binary → runtime
   alpine non-root, `--no-watch`, data di `/data`), `docker-compose.yml` (mount `./data`,
   port 9120, healthcheck), target `make docker/docker-run/docker-down`. `sync.sh` memasok data.
3. **Installer standalone** (Tauri, lokal-per-user): `desktop/` (`package.json`, `src-tauri/`).
   `desktop/src-tauri/build-engine.sh` build frontend + Go sidecar (naming Tauri
   `auditd-<triple>[.exe]`) lalu `tauri build` → `.dmg` (mac) / `.exe` NSIS (win).
   CI `.github/workflows/desktop.yml` (matrix macos-arm64 + windows-amd64) upload artefak.

Temuan yang membuat maintenance masih perlu work:
- **Build flag tidak seragam** di 3 jalur: `build.sh` build Go tanpa `-ldflags="-s -w"`,
  sedangkan Dockerfile & `build-engine.sh` memakai `-ldflags="-s -w"`. Frontend build diulang
  3x (`build.sh`/`build.ps1`, Dockerfile stage1, `build-engine.sh`).
- **Versi tidak satu sumber**: `internal/api/api.go` `const Version = "1.0.0"`; `desktop/package.json`
  dan `desktop/src-tauri/Cargo.toml` = `0.1.0`; tidak ada tag/CHANGELOG; image docker tanpa tag versi.
- **Tidak ada pipeline release**: tidak ada workflow yang, saat tag, membangun ketiga artefak
  (docker image + installer + binari) dan meng-attachnya ke GitHub Release.
- **Gate minimum**: hanya `make test` (`go test ./...`); belum ada `go vet`/gofmt, `cargo fmt`/
  `clippy`, `shellcheck`, atau smoke test per mode.
- **Data per mode berbeda**: script → `~/.agent-context-insights/insights.db`; docker → `./data/`;
  desktop → app-data dir user. `sync.sh` hanya menjembusani mode docker. Perlu dokumentasi & ops
  sinkron yang jelas.
- README menyebut ketiga mode tapi terpisah; bagian Development tidak merujuk release/versioning.

Asumsi: tujuan "maintainable" = (a) satu jalur build kanonik untuk langkah yang sama, (b) versi
satu sumber + injeksi ke semua artefak **dan ditampilkan di modal About/Info**, (c) pipeline release
otomatis per tag yang **meng-push image ke ghcr** dan memakai **CHANGELOG** (gagal bila entri belum
ada), (d) gate kualitas + smoke test per mode, (e) docs terpusat. Desktop version **diselaraskan**
ke versi aplikasi (1.0.0+) bersamaan. Code-signing = **placeholder** (opsional, aktif bila secret
diset). Release ke GitHub Release dianggap accepted (butuh otorisasi user saat eksekusi).

## Architecture / proposed approach
1. **Satu jalur build kanonik** untuk langkah yang sama: buat `scripts/build-app.sh` (bash)
   yang melakukan (a) `npm ci` + `npm run build` di `web/`, (b) `CGO_ENABLED=0 go build` dengan
   flag seragam (`-trimpath -ldflags="-s -w"`) dan injeksi versi via `-ldflags -X internal/api.Version=...`.
   `build.sh`, `build-engine.sh` (desktop), dan Dockerfile memanggil/seragamkan flag yang sama
   (Dockerfile bisa memanggil logika yang sama atau menyalin flag yang disepakati; dokumentasikan
   perbedaan yang wajar (isolation container) agar tidak bocor).
2. **Sumber versi tunggal**: file `VERSION` (mis. `1.0.0`). Script `scripts/bump-version.sh <ver>`
   menulis `VERSION`, memperbarui `const Version` (ubah `const` → `var` agar bisa di-inject via
   `-ldflags -X`), `desktop/package.json` version, dan `desktop/src-tauri/Cargo.toml` version.
   Build membaca `VERSION` dan menginjeksi ke binary (`-X internal/api.Version`) dan label docker.
3. **Pipeline release** (`.github/workflows/release.yml`, trigger `push` tag `v*`): job build
   (a) linux/darwin/windows binari (`make cross` style + versi), (b) docker image (build & optional
   push ghcr, tag `vX`/`X`), (c) installer Tauri mac/win (reuse logika `desktop.yml`), lalu
   `gh release create` dengan asset (dmg, exe, binari, checksum) + CHANGELOG entry. Jalankan
   via `workflow_dispatch` dulu (draft/dry-run) sebelum auto-publish.
4. **Gate kualitas**: `make lint` = `go vet ./...` + `gofmt -l` (kosong) + `shellcheck scripts/*.sh`
   + `cargo fmt --check` + `cargo clippy` (di `desktop/src-tauri`) + tsc (sudah di build). CI job
   `lint` di `desktop.yml`/baru `ci.yml`. Smoke test per mode (`scripts/smoke-test.sh`): build &
   `--version`; docker build+run+`/api/health`; (desktop build di CI). 
5. **Docs**: README bagian "Tiga mode keluaran" (tabel: cara pakai, output, data dir, kapan pakai),
   bagian Release/versioning, dan `CHANGELOG.md` (Keep a Changelog). Ringkas duplikasi referensi.

Prinsip: DRY di langkah build yang identik; YAGNI (jangan abstraksi berlebih; terima perbedaan
wajar antar-mode: container isolation, Tauri native sidecar); frekuen commit per task.

---

## Task 1 (TDD-ish) — Build kanonik + flag seragam
Buat `scripts/build-app.sh` (bash) yang menjalankan langkah kanonik:
```bash
#!/usr/bin/env bash
# Build frontend + Go binary dengan flag seragam. Usage: build-app.sh <out-binary>
set -euo pipefail
ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
OUT="${1:-$ROOT/bin/agent-context-insights}"
cd "$ROOT"
command -v go >/dev/null || { echo "go required" >&2; exit 1; }
command -v npm >/dev/null || { echo "npm required" >&2; exit 1; }
(cd web && npm ci && npm run build)
mkdir -p "$(dirname "$OUT")"
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "$OUT" ./cmd/auditd
echo "built $OUT"
```
- `build.sh`: ganti blok build-nya dengan pemanggil `scripts/build-app.sh "$BIN"` (pertahankan
  cek tool & pesan error).
- `build-engine.sh` (desktop): panggil `scripts/build-app.sh` untuk Go sidecar? Karena sidecar butuh
  nama triple & di-stage, keep go build di sana tapi **pakai flag `-ldflags="-s -w"` yang sama** &
  panggil frontend build via helper (atau dokumentasikan). Minimal: samakan flag.
- Dockerfile stage2: samakan `-ldflags="-s -w"` (sudah) & dokumentasikan.
- `build.ps1`: tambah `-ldflags "-s -w"` (PowerShell) agar setara.

Verifikasi (red→green): jalankan `./build.sh` lama sebenarnya sudah build; buat tes seragam:
```
bash -n scripts/build-app.sh && echo "syntax ok"
./scripts/build-app.sh /tmp/aci-test && /tmp/aci-test --version
# expected: prints version, exit 0
```
Commit: `build: canonical build script with consistent flags`.

## Task 2 — Sumber versi tunggal + injeksi + tampilan versi + bump script
- Ubah `internal/api/api.go`: `const Version = "1.0.0"` → `var Version = "1.0.0"` (bisa di-inject).
- Tambah `VERSION` berisi `1.0.0`.
- `scripts/bump-version.sh <x.y.z>`: tulis `VERSION`, `sed` update var `Version` di api.go,
  **selaraskan** `desktop/package.json` version & `desktop/src-tauri/Cargo.toml` version ke `x.y.z`
  (dari `0.1.0` ke `1.0.0+`, satu sumber), lalu tambah entri CHANGELOG (Task 6/5b). Validasi 5
  lokasi sama (`VERSION`, api.go, package.json, Cargo.toml, CHANGELOG entri).
- Build: `go build -ldflags "-X internal/api.Version=$(cat VERSION)"` (di build-app.sh & Dockerfile/engine).
- **Tampilan versi (display side)**: versi ditampilkan ke user di **modal "About/Info"** (reuse
  gaya modal info ⓘ yang sudah ada) di ketiga mode (SPA sama + field `version` backend). Tambah
  endpoint ringkas `/api/version` (JSON `{version}`) sebagai sumber tegas (bisa fallback `/api/health`;
  `/api/health` sudah punya `version`). Frontend ambil versi saat buka modal About/Info (dan/atau saat
  app start) dari `/api/version`, tampilkan di sana.
  Teste: set versi (Task 2) → `curl /api/version` = versi baru; buka modal About/Info → tampilkan
  versi itu (verifikasi minimal di dev; konsep identik di docker/desktop).
  (Sebelum change, `--version`/health tetap `1.0.0` = red untuk kasus injeksi+display; setelah = green.)
Commit: `version: single source + inject via ldflags + show in UI + bump script`.

## Task 3 — Gate kualitas (`make lint` + CI)
- `make lint`: `go vet ./...`, test `gofmt -l cmd internal web` (kosong), `shellcheck scripts/*.sh
  desktop/*.sh desktop/src-tauri/*.sh`, `cargo fmt --check` & `cargo clippy -- -D warnings` di
  `desktop/src-tauri`, dan `cd web && npx tsc --noEmit`.
- Tambah job `lint` di `.github/workflows/desktop.yml` (atau `ci.yml`) yang jalan tiap push/PR.
Verifikasi: `make lint` pass (atau fix temuan); di CI job lint success. Commit: `ci: lint/format gate`.

## Task 4 — Smoke test per mode (`scripts/smoke-test.sh`)
- (a) script: `./build.sh` lalu `bin/agent-context-insights --version` (exit 0).
- (b) docker: `docker build -t hi-smoke .` lalu `docker run --rm -d` di port, `curl /api/health` = ok, stop.
- (c) desktop: di CI (tidak di lokal mac window) — verifikasi `tauri build` menghasilkan `.dmg`/`.exe`
  (sudah ada di desktop.yml). Untuk lokal, cek `bash -n`/build engine.
- `make smoke` memanggilnya; CI jalankan untuk mode yg bisa (script+docker; desktop via build job).
Verifikasi: `./scripts/smoke-test.sh` exit 0 (mode yang tersedia di mesin). Commit: `test: smoke test per mode`.

## Task 5 — Pipeline release per tag (+ pakai CHANGELOG)
- Tambah `.github/workflows/release.yml` (`on: push: tags: ['v*']`, plus `workflow_dispatch` dry-run):
  job `build-binaries` (`make cross` + versi),  job `docker` (build & tag `vX`/`X`, **push ke ghcr** bila login/secret ada — mis.
  `ghcr.io/<owner>/<repo>` dengan tag versi & `latest`, login via `GITHUB_TOKEN`/secrets),
  job `desktop` (reuse logika build installer),
  job `release` (`gh release create "$GITHUB_REF_NAME" <assets> --notes-file CHANGELOG.md` untuk bagian
  versi tsb; asset: dmg, exe, binari, `SHA256SUMS`). Prioritaskan `draft` via input untuk review
  sebelum publish.
- **Changelog otomatis**: `release.yml` mengekstrak bagian CHANGELOG untuk versi tag (mis. awk di
  `## [x.y.z]`) dan memakainya sebagai release notes; bila bagian belum ada → gagal/build-warning
  memaksa update changelog (lihat Task 6b). Pastikan versi di artefak = tag (Task 2).
- **5b — Workflow changelog**: tambah `scripts/changelog-check.sh` yang (i) validasi ada entri
  `## [<versi>]` di `CHANGELOG.md` untuk versi di `VERSION`/tag, dan (ii) daftar entri `Unreleased`
  belum kosong kalau sedang prep release. Dipanggil di `release.yml` (pre-job) & opsional `make
  changelog-check`. Teste: `VERSION=9.9.9` tanpa entri → script exit non-zero (red); tambah entri
  → exit 0 (green).
- Pastikan versi di artefak = tag (Task 2). Verifikasi: `workflow_dispatch` dry-run menghasilkan
  draft release / artefak; cek `gh release list` & isi notes dari CHANGELOG. (Publish nyata butuh
  otorisasi user.)
Commit: `ci: release pipeline on tag (+ changelog-checked release notes)`.

## Task 6 — Docs & CHANGELOG (+ versi di modal About/Info)
- `CHANGELOG.md` (Keep a Changelog) dengan entry `Unreleased` + versi sekarang. Format entri:
  `## [x.y.z] - YYYY-MM-DD` dengan subsection `Added/Changed/Fixed`. `scripts/bump-version.sh`
  (Task 2) wajib menambah/memastikan entri untuk versi baru; isi bisa dari `--changelog`/editor.
- README: tambah/tinjau bagan "Tiga mode keluaran" (tabel: script/docker/desktop — perintah, output,
  data dir, kapan pakai, catatan snapshot vs live); gabungkan Development (make targets incl.
  `make lint/make smoke/make release/make changelog-check`), versioning (VERSION, injeksi, tampilan
  versi di modal About/Info), proses release (tag → changelog check → push ghcr → release draft),
  dan referensi `sync.sh` per mode.
- **Versi di tampilan**: versi ditampilkan di **modal About/Info** (diambil dari `/api/version`/`/api/health`)
  dan identik di ketiga mode; dokumentasikan cara cek versi (`--version`, `/api/version`, modal About/Info).
- Pastikan tidak ada nomor versi hardcode tersisa (cari `0.1.0`/`1.0.0` di docs); versi tunggal di
  `VERSION` + tampilan; desktop versi **diselaraskan** ke versi aplikasi (bukan `0.1.0` sendiri).
Verifikasi: grep tidak ada versi mismatch; `make lint` & smoke pass; README tautan valid;
`changelog-check` pass; modal About/Info menunjukkan versi (minimal dev).

---

## Tests / validation
- Task 1: `bash -n`, build via `./build.sh` & `scripts/build-app.sh`, `--version` exit 0; bandingkan flag di Dockerfile/engine (review manual + `grep ldflags`).
- Task 2: `bump-version.sh` mengubah 5 lokasi (`VERSION`, api.go, package.json, Cargo.toml, entri
  CHANGELOG) & menselaraskan desktop ke `1.0.0+`; `--version` cocok; `/api/version` + modal About/Info
  menampilkan versi baru; revert setelah tes (jangan tag palsu).
- Task 3: `make lint` pass; CI job lint success.
- Task 4: `./scripts/smoke-test.sh` pass (mode yang tersedia); docker health ok.
- Task 5/5b: `workflow_dispatch` dry-run → draft release/artefak + push ghcr (bila login); 
  `changelog-check` exit 0 dgn entri, non-zero bila entri belum ada (red→green); cek `gh release view`
  (draft) & notes = potongan CHANGELOG.
- Task 6: `grep` versi konsisten (desktop = aplikasi, tidak `0.1.0` sendiri); docs terjelaskan;
  `changelog-check` pass; modal About/Info menunjukkan versi (minimal dev); lint/smoke tetap pass.

## Risks, tradeoffs, and open questions
- Risiko: memaksa Dockerfile/build-engine memakai script kanonik bisa menambah kompleksitas container
  (build stage vs host). Mitigasi: kanonik untuk langkah build yang identik; terima isolasi container
  sebagai perbedaan wajar, dokumentasikan.
- Tradeoff: injeksi versi via `-X` butuh `var` bukan `const`; pastikan tidak ada lain yang mengasumsikan const.
- `make cross` menghasilkan binari mentah, bukan installer/docker — terima sebagai "bonus", jangan dianggap
  salah satu dari tiga mode utama; jelaskan di docs.
- Registry push (ghcr) & publish release = aksi eksternal/otentikasi — butuh persetujuan & secret; default draft/dry-run.
- Open questions — SEMUA ADA JAWABAN (diputuskan; plan ini sudah mengikuti keputusan ini):
  1. **Registry docker**: YA — push ke ghcr (`ghcr.io/<owner>/<repo>`, tag versi & `latest`), login via
     `GITHUB_TOKEN`/secret; build-only bila belum ada auth.
  2. **Code-signing desktop**: cukup **placeholder** (opsional, aktif bila secret diset), bukan wajib.
  3. **Versi desktop**: **diselaraskan** ke versi aplikasi (satu sumber `VERSION`), bukan `0.1.0` sendiri.
  4. **Tampilan versi**: di **modal "About/Info"** (reuse modal ⓘ), bukan footer/sidebar.
  5. **Changelog — rekomendasi**: pakai **Keep a Changelog** wajib entri per versi; `bump-version.sh`
     menambah entri (dari `--changelog`/template/editor) dan `changelog-check` **gagal release bila
     entri untuk versi/tag belum ada** (enforce, bukan best-effort); release notes = **potongan CHANGELOG**
     untuk versi tsb (curated & konsisten), bukan `--generate-notes`. Alasan: catatan yang sengaja
     dipilih pengguna lebih stabil/readable daripada auto-notes dari commit, dan `changelog-check`
     mencegah terlewat. (Jika ingin lebih longgang, bisa pakai `--generate-notes` hanya sebagai fallback.)
