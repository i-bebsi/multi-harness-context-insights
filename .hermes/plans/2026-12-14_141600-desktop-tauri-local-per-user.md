# Desktop app (Tauri, local-per-user) — Harness Insights

## Goal
Bungkus Harness Insights menjadi aplikasi desktop standalone (target macOS & Windows)
memakai **Tauri**, model **lokal-per-user**: tiap user menginstal app di laptopnya sendiri,
app membaca data harness LOKAL di laptop itu (Hermes/OpenCode/Claude), dan menampilkan
dashboard miliknya sendiri — tanpa server, tanpa multi-user, tanpa kendala browser.

## Current context / assumptions
- Project ini sudah berbentuk 1 binary Go (`cmd/auditd`) yang: membaca file harness lokal
  (state.db / opencode.db / *.jsonl) secara **native** (proses Go, punya akses filesystem —
  tidak diblokir browser), mengingest ke SQLite `insights.db`, dan menyajikan dashboard
  React yang di-`go:embed` di `internal/api/static/dist` via HTTP di `localhost:9120`.
- KEPUTUSAN MODEL: karena klarifikasi timeout, plan ini mengambil model **lokal-per-user**
  (rekomendasi): tiap user pakai app di laptopnya, data tinggal di laptopnya. Ini MENYELESAIKAN
  masalah "browser tidak bisa baca file harness user" yang kita diskusikan — karena data dibaca
  oleh proses native (Go binary), bukan oleh browser. Tidak perlu server/multi-user/upload.
- REKOMENDASI TEKNOLOGI: **Tauri v2** (bukan Electron). Alasan: ukuran binary kecil (~10–30 MB
  vs Electron ~150–200 MB), RAM rendah, memakai WebView sistem (rendering lebih ringan), backend
  Rust yang aman; cocok karena kita TIDAK butuh runtime Node yang berat — engine-nya sudah Go.
  Electron hanya relevan bila butuh ekosistem JS penuh di main-process, yang tidak kita pakai.
- Arsitektur yang DIUSULKAN (minimal-rewrite, DRY): simpan binary Go sebagai **sidecar engine**
  yang membaca data + serve HTTP; Tauri (Rust) men-SPAWN sidecar saat app start dan menampilkan
  window WebView yang mengarah ke `http://127.0.0.1:<port>`. SEMUA logika parsing/schema/pricing/
  UI di-reuse 100% — tidak menulis ulang apa pun.
- Build frontend tetap `npm run build` → `internal/api/static/dist` (di-embed Go). Sidecar binary
  dibangun `CGO_ENABLED=0` (cross-compile mudah untuk Windows dari macOS: `GOOS=windows`).
- AIGateway key (`Actual Cost`/`Models`): tetap `localStorage['aci-aigateway-key']` di WebView
  (per-user, per-app). Tak perlu perubahan.
- Kebijakan DB: tidak ada DDL/DML oleh agent; seluruh kerja = scaffold Tauri + bundling + build
  script + docs.

## Architecture / proposed approach
1. **Tauri v2 shell** di subdir `desktop/` (Rust). Window WebView menampilkan SPA milik sidecar.
2. **Go binary = sidecar engine**: app men-SPAWN binary pada port tertentu (jangan bentrok dgn
   9120 live; pakai port default 9120 jika bebas, atau biarkan user set via window/flag).
3. **Bundling**: `tauri.conf.json` sidecar = binary Go per-platform (macOS = binari `auditd`,
   Windows = `auditd.exe`); Tauri menjalankan dan `beforeDevCommand`/hook build menyiapkannya.
4. Model per-user: tiap laptop punya data harness sendiri → tiap app otomatis menyajikan data
   milik laptop itu. `data/` & `insights.db` dibuat di lokasi per-user app (mis. app data dir).

---

## Task 1 — Scaffold Tauri v2 shell (desktop/)
Tujuan: kerangka Tauri minimal yang nanti memuat window WebView ke URL sidecar.

Jalankan (bukan langkah manual — comandosnya):
```
cd /Users/bsi-2500011/Project/AI/multi-harness-context-insights
mkdir -p desktop/src-tauri/src desktop/src-tauri/icons
```
Persyaratan: Rust toolchain (`rustup`) + Tauri CLI (`cargo install tauri-cli --version ^2` atau
`npm i -D @tauri-apps/cli@^2`). Verification: `cargo --version`, `rustc --version`, `tauri --version`.

File minimal `desktop/package.json`:
```json
{
  "name": "harness-insights-desktop",
  "private": true,
  "version": "0.1.0",
  "scripts": {
    "dev": "tauri dev",
    "build": "tauri build"
  },
  "devDependencies": {
    "@tauri-apps/cli": "^2.0.0"
  }
}
```
File `desktop/src-tauri/Cargo.toml`:
```toml
[package]
name = "harness-insights-desktop"
version = "0.1.0"
edition = "2021"

[build-dependencies]
tauri-build = { version = "2", features = [] }

[dependencies]
tauri = { version = "2", features = [] }
serde = { version = "1", features = ["derive"] }
serde_json = "1"
```
File `desktop/src-tauri/build.rs`:
```rust
fn main() { tauri_build::build() }
```
File `desktop/src-tauri/src/main.rs` (window menuju sidecar di langkah berikut; `null` dulu):
```rust
#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]
fn main() {
    tauri::Builder::default()
        .run(tauri::generate_context!())
        .expect("error while running tauri application");
}
```
`desktop/src-tauri/tauri.conf.json` (placeholder — URL diubah Task 3):
```json
{
  "$schema": "https://schema.tauri.app/config/2",
  "productName": "Harness Insights",
  "version": "0.1.0",
  "identifier": "com.harnessinsights.desktop",
  "build": {
    "beforeDevCommand": "",
    "devUrl": "http://127.0.0.1:9120",
    "beforeBuildCommand": "",
    "frontendDist": "http://127.0.0.1:9120"
  },
  "app": {
    "windows": [{ "title": "Harness Insights", "width": 1280, "height": 860 }],
    "security": { "csp": null }
  },
  "bundle": {
    "active": true,
    "targets": ["dmg", "nsis"],
    "icons": ["icons/icon.ico", "icons/icon.icns"]
  }
}
```
Catatan: di versi final, `frontendDist`/`devUrl` menunjuk URL sidecar agar tdk perlu meng-hosting
file statis (`http://127.0.0.1:9120/...`). Icon harus disediakan (generate `icon.icns`/`icon.ico`;
untuk validasi awal bisa pakai placeholder dari `tauri icon` dengan PNG 1024).

Verify:
```
cd desktop && npm install && npm run dev
# terlihat jendela Tauri kosong (belum ada data), tanpa error kompilasi Rust.
```
Commit:
```
git add desktop
git commit -m "desktop: scaffold Tauri v2 shell (placeholder window)"
```

## Task 2 — Sidecar: jalankan Go binary dari Rust saat app start
Tujuan: Rust men-SPAWN binary Go pada port bebas, lalu window memuat `http://127.0.0.1:<port>/`.

Tambah dependensi `tauri-plugin-shell` di `desktop/src-tauri/Cargo.toml` dan daftarkan plugin di
`main.rs`. `main.rs` diperbarui:
```rust
#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]
use std::process::{Child, Command, Stdio};
use tauri::Manager;

fn main() {
    let port = std::env::var("ACI_PORT").unwrap_or_else(|_| "9120".into());
    tauri::Builder::default()
        .plugin(tauri_plugin_shell::init())
        .setup(|app| {
            // sidecar binary named `binaries/auditd` (Go engine)
            let engine = Command::new("binaries/auditd")
                .args(["--host", "127.0.0.1", "--port", &port, "--no-watch"])
                .stdout(Stdio::inherit())
                .stderr(Stdio::inherit())
                .spawn();
            if let Err(e) = engine {
                eprintln!("failed to start engine: {e}");
            }
            Ok(())
        })
        .run(tauri::generate_context!())
        .expect("error while running tauri application");
}
```
Tujuan pendekatan: pakai **sidecar Tauri** (bukan `.args` polos) supaya binary dibundle &
dieksekusi lintas-platform dengan benar. Implementasi sidecar resmi Tauri memakai
`tauri_plugin_shell::ShellExt` + `app.shell().sidecar("auditd")`; path `binaries/auditd` diatur di
`tauri.conf.json` (`bundle.externalBin`). Tambahkan di `tauri.conf.json`:
```json
"bundle": { "externalBin": ["binaries/auditd"] }
```
dan pindahkan sisi spawn ke:
```rust
use tauri_plugin_shell::ShellExt;
let sidecar = app.shell().sidecar("auditd").unwrap();
let (mut rx, _child) = sidecar
    .args(["--host","127.0.0.1","--port",&port,"--no-watch"]).spawn().unwrap();
```
Verify: compile pass `cd desktop && npm run dev`; engine Go ter-SPAWN (log `dashboard:  http://…`),
window memuat halaman. Atur window URL ke `http://127.0.0.1:{port}/` di `main.rs` (mis.
`webview_url` di `tauri.conf.json` → `"http://127.0.0.1:9120/"`).
Commit:
```
git add desktop/src-tauri
git commit -m "desktop: spawn Go engine sidecar and point window at it"
```

## Task 3 — Build/bundling sidecar per platform (macOS & Windows)
Tujuan: CI/hook menghasilkan binary engine untuk platform target lalu Tauri membundlenya.

Sesuatu di `desktop/src-tauri/tauri.conf.json` `build.beforeBuildCommand` menjalankan build frontend
+ binary engine untuk platform aktif:
```
"beforeBuildCommand": "bash ../desktop/build-engine.sh"
```
File `desktop/build-engine.sh` (BARU):
```bash
#!/usr/bin/env bash
# Build frontend + Go engine for the CURRENT platform, copy to src-tauri/binaries/
set -euo pipefail
ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"
(cd web && npm ci && npm run build)          # -> ../internal/api/static/dist (embedded)
mkdir -p binary_work
CGO_ENABLED=0 go build -trimpath -o binary_work/auditd ./cmd/auditd
# keep a naming Tauri expects (externalBin 'binaries/auditd'); on Windows add .exe
cp binary_work/auditd src-tauri/binaries/auditd
rm -rf binary_work
echo "engine built"
```
Verifikasi lokal: `bash desktop/build-engine.sh` → `src-tauri/binaries/auditd` ada & bisa `--version`.
Verifikasi Windows cross-build (dari macOS, engine saja; GUI Windows dibangun di CI):
```
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -o /tmp/auditd.exe ./cmd/auditd && file /tmp/auditd.exe
# expected: PE32+ executable (Windows)
```
Commit:
```
git add desktop/build-engine.sh desktop/src-tauri/tauri.conf.json
git commit -m "desktop: build-engine hook + externalBin sidecar per platform"
```

## Task 4 — Cross-platform bundling + install
Tujuan: menghasilkan artefak installer macOS (dmg) & Windows (nsis) dari CI/perintah.

- macOS: `cd desktop && npm run build` → `src-tauri/target/release/bundle/dmg/*.dmg`.
- Windows: di CI GitHub Actions (matrix `windows-latest`) jalankan `npm run build` → `.msi`/`.exe`
  (NSIS) di `bundle/nsis/`.
- Buat `.github/workflows/desktop.yml` (BARU) minimal matrix:
```yaml
name: Desktop build
on: workflow_dispatch
jobs:
  build:
    strategy:
      matrix:
        include:
          - os: macos-latest
            args: --target aarch64-apple-darwin
          - os: windows-latest
            args: ""
    runs-on: ${{ matrix.os }}
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-node@v4 with: { node-version: 20 }
      - uses: dtolnay/rust-toolchain@stable with: { targets: "aarch64-apple-darwin" }
      - uses: Swatinem/rust-cache@v2
      - run: bash desktop/build-engine.sh
        env: { GOOS: "", GOARCH: "" }
      - uses: tauri-apps/tauri-action@v0 with: { args: ${{ matrix.args }} }
```
Verify: workflow selesai di kedua OS; artefak `.dmg` & `.exe` ter-upload.
Commit:
```
git add .github/workflows/desktop.yml
git commit -m "ci: desktop build matrix (macOS + Windows)"
```

## Task 5 — App data dir & per-user path
Tujuan: pastikan `insights.db`/`pricing.json` dibuat di folder data app (per-user), bukan cwd.
Engine sidecar dipanggil dgn flag `--db-path` menuju `dirs::data_dir()/...` (Tauri):
```rust
let data = app.path().app_data_dir().expect("app data dir");
std::fs::create_dir_all(&data).ok();
let sidecar = app.shell().sidecar("auditd")
    .args(["--host","127.0.0.1","--port",&port,"--db-path",
           format!("{}/insights.db",data.as_path().display()).as_str(),
           "--pricing", format!("{}/pricing.json",data.as_path().display()).as_str(),
           "--no-watch"]).spawn().unwrap();
```
Verify: setelah app pertama dijalankan, folder data app berisi `insights.db` (read-only harness,
engine menulisi DB sendiri). Log menunjukkan `db:` ke path app data.
Commit:
```
git add desktop/src-tauri/src/main.rs
git commit -m "desktop: point engine DB/Pricing into per-user app data dir"
```

## Task 6 — Dokumentasi + README
Tambah di `README.md` bagian "Desktop app (Tauri)": prasyarat (Rust, Node, Go), perintah
`cd desktop && npm install && npm run dev`, dan build installer `npm run build`; jelaskan model
lokal-per-user (data di laptop user, tak ada server), dan perbedaan dgn mode Docker/server.
Tambahkan referensi satu-baris di `docs/user-manual.md`. Verify: baca hasilnya; `git diff --stat`.
Commit:
```
git add README.md docs/user-manual.md
git commit -m "docs: desktop app (Tauri) section + user-manual note"
```

## Task 7 — Verifikasi end-to-end
1. `make test` (`go test ./...`) → ok (tidak regresi; Tauri tidak menyentuh backend logic).
2. `cd desktop && bash ../desktop/build-engine.sh` → `src-tauri/binaries/auditd` ada.
3. `cd desktop && npm run dev` → jendela Tauri terbuka, dashboard render (Overview, Models, ⓘ,
   Pricing), data = milik laptop saat ini (per-user). Manual probe: buka dev window, cek tidak blank.
4. Cross-build Windows engine: `GOOS=windows go build` → `file` menunjukkan PE32+.
5. CI (opsional): jalankan workflow desktop manual → lintah `.dmg` & `.exe`.
6. Cleanup probe (kill engine saat dev berhenti; Tauri men-SPAWN engine — pastikan tidak ada proses
   `auditd` tersisa saat app ditutup: sidecar Tauri menghentikan child saat app exit).
7. Commit/push dibawah persetujuan: `git add -A && git commit -m "desktop: tauri app (mac+win)"`.

---

## Tests / validation
- Task 1–3: compile Rust (`npm run dev`), sidecar ter-spawn, window render.
- Task 3/5: build-engine.sh menghasilkan binary; cross-build Windows memberikan PE32+; `make test` ok.
- Task 7: manual E2E di dev window (Overview + Models + ⓘ + Pricing tidak blank), data per-user.

## Risks, tradeoffs, and open questions
- Risk tinggi–reward: **Rust/Tauri toolchain** & `tauri-action` butuh setup; pada macOS perlu Xcode
  CLI + signing (untuk distribusi perlu Developer ID + notarisasi; di luar scope awal). Windows CI
  perlu Rust MSVC toolchain. Mitigasi: dev-mode tanpa signing dulu; CI dokumentasikan.
- Tradeoff vs Electron: Tauri jauh lebih ringan & aman, tapi toolchain Rust lebih niche; hanya
  dipilih karena engine sudah Go (tidak butuh Node main-process). Jika tim tak nyaman Rust,
  Electron adalah fallback (architecturally sama: spawn Go engine + webview ke localhost).
- Open question (tidak menghalangi eksekusi): apakah desktop app ini GANTI mode Docker/server
  (rekomendasi: ya — model lokal-per-user), atau TETAP kirim ke server sentral di masa depan
  (out of scope sekarang). Model yang di-plan = lokal-per-user.
- Open question: ikon/identitas resmi & signing cert (baru butuh saat distribusi publik).
- Tradeoff: `tauri.conf.json` menunjuk `frontendDist` ke live localhost — untuk rilis produksi ide
  membundel static file via custom protocol; untuk MVP arah localhost sudah cukup. Jika ingin window
  tetap berfungsi setelah engine mati, perlu fallback, tapi untuk MVP tak perlu.
- Verifikasi CI adalah nilai tambah; eksekusi lokal (dev/build) tidak wajib CI.
