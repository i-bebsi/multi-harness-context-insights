
# Product Requirements Document (PRD): Multi-Harness Context Insights (`agent-context-insights`)

**Document Status:** Ready for Agentic Execution  
**Target Harnesses:** Hermes Agent, OpenCode, Claude Code  
**Target OS:** macOS (`darwin`), Windows (`windows`), Linux (`linux`)  
**Architecture Style:** Local-First Single Binary (Go + SQLite + Embedded Web UI)

---

## 1. Ringkasan Produk & Tujuan

### 1.1 Masalah
Saat menggunakan berbagai *AI coding agent / harness* (Hermes Agent, OpenCode, Claude Code), informasi pemakaian konteks, token, *cache hit*, estimasi biaya, pemanggilan *tool*, dan eksekusi perintah terminal tersebar dalam format penyimpanan dan struktur data yang berbeda-beda[span_0](start_span)[span_0](end_span). Akibatnya, sulit membandingkan efisiensi sesi, mendeteksi kebocoran token, atau memantau *cache hit* secara visual dari satu tempat[span_1](start_span)[span_1](end_span).

### 1.2 Solusi
Membangun **Agent Context Insights**, sebuah aplikasi pemantau lokal lintas OS yang membaca data sesi milik **Hermes Agent**, **OpenCode**, dan **Claude Code** secara *read-only*, menormalisasinya ke dalam satu skema data terpadu di SQLite, dan menyajikannya melalui *Web Dashboard* lokal (serta dapat diakses via SSH *port forwarding* untuk *setup* *headless* / *remote*).

### 1.3 Prinsip Utama
* **Zero-Disruption (*Read-Only*):** Tidak boleh mengubah, mengunci (*lock*), atau merusak database/log asli milik *harness* yang sedang aktif berjalan
* **Cross-Platform Native:** Dapat dikompilasi menjadi *single binary* untuk macOS, Windows, dan Linux tanpa ketergantungan *runtime* eksternal atau CGO
* **Graceful Degradation:** Jika satu *harness* tidak terpasang atau tidak memiliki metrik tertentu (misalnya *cache write* atau *TTFT*), bagian lain tetap berjalan normal dan metrik yang tidak tersedia ditandai jelas (`estimated` / `unavailable`)

---

## 2. Ruang Lingkup Harness & Sumber Data

| Harness | Sumber Data Utama | Lokasi Default Lintas OS | Catatan Parsing |
| :--- | :--- | :--- | :--- |
| **Hermes Agent** | SQLite WAL (`state.db`) | • macOS/Linux: `~/.hermes/state.db` atau `$HERMES_HOME/state.db` (termasuk profil di `<HERMES_HOME>/profiles/*/state.db`)<br>• Windows: `%LOCALAPPDATA%\hermes\state.db` | Buka mode *read-only* (`?mode=ro&_busy_timeout=5000`); baca tabel sesi & pesan/tool calls/kompresi |
| **OpenCode** | SQLite WAL (`opencode.db`) | • Linux: `~/.local/share/opencode/opencode.db` atau `$XDG_DATA_HOME/opencode/opencode.db`<br>• macOS: `~/Library/Application Support/opencode/opencode.db` (atau `~/.local/share/opencode/opencode.db`)<br>• Windows: `%USERPROFILE%\.local\share\opencode\opencode.db` | Dukung skema v2 (`session_v2`, `session_message`) serta *fallback* skema *legacy* bila ada |
| **Claude Code** | File JSONL sesi / proyek | • macOS/Linux: `~/.claude/projects/` (dan `$CLAUDE_CONFIG_DIR/projects/` bila diset)<br>• Windows: `%USERPROFILE%\.claude\projects\` | *Stream* baris per baris (`bufio.Scanner` dengan buffer besar) pada file `.jsonl` sesi; ekstrak *usage*, *cache_creation/read*, *tool_use*, dan *thinking* |

---

## 3. Tech Stack Rekomendasi

* **Backend / Collector / Watcher:** Go (`golang` 1.22+), `modernc.org/sqlite` (pure-Go SQLite tanpa CGO), `fsnotify` (pemantau perubahan file/WAL), `cobra` atau `flag` standar untuk CLI
* **Penyimpanan Data Terpadu:** SQLite lokal milik aplikasi (`~/.agent-context-insights/insights.db` / `%LOCALAPPDATA%\agent-context-insights\insights.db`) dengan mode `WAL` dan `busy_timeout`
* **Frontend Dashboard:** SPA Web (React / Angular / Vue + Tailwind CSS + komponen chart/heatmap) yang di-*embed* ke *binary* Go menggunakan `//go:embed`, berjalan di `http://127.0.0.1:9120` (port dapat dikonfigurasi)
* **Sinkronisasi Real-Time:** Server-Sent Events (SSE) atau *polling* ringan berbasis versi/hash perubahan data

---

## 4. Fitur Utama & Metrik Dashboard

1. **Filter & Kontrol Global:**
   * Filter rentang waktu (`Today`, `Last 7 days`, `Last 30 days`, atau rentang tanggal kustom)
   * Filter *Harness* (`All`, `Hermes`, `OpenCode`, `Claude Code`) dan filter *Project*
   * Status *watcher* per *harness* (menunjukkan *path* yang ditemukan, jumlah sesi, dan status *online/not found/error*)
2. **Kartu Ringkasan KPI:**
   * *Sessions* (jumlah sesi & status *archived* jika ada)
   * *Tokens Used* (total token + breakdown *input*, *output*, *reasoning*, *cache read/write*)
   * *Est. Cost* (biaya dari *harness* jika tersedia, atau dihitung otomatis dari *pricing table* lokal dengan label `est.`)
   * *Cache Hit %* (`cache_read_tokens / total_prompt_or_cacheable_tokens`, jelas perhitungannya)
   * *Tool Calls* & *Active Time* / *Throughput* (`tok/s` bila *timestamp* tersedia)
3. **Visualisasi Tren & Aktivitas:**
   * Grafik batang harian (*Last 7 / 30 Days*) untuk volume token dan estimasi biaya
   * *Activity Heatmap* harian untuk memantau kepadatan sesi atau token
4. **Rincian Komposisi & Eksekusi:**
   * **Token Stats:** Proporsi token (*Tool Calls / Tool Outputs*, *Reasoning*, *System/Schemas*, *User/Context*, *Answers*)
   * **By Project:** Agregasi token & sesi per proyek
   * **Tool Calls:** Frekuensi pemanggilan *tool* ternormalisasi (`bash`, `read`, `edit`, `write`, `grep`, `glob`, `compress`, dll.)
   * **Command Executions:** Ekstraksi perintah utama dari argumen *shell/bash* (`grep`, `sed`, `python3`, `node`, `git`, `ls`, dll.)
5. **Daftar Kartu Sesi (*Session Cards*):**
   * Menampilkan judul/ringkasan sesi, *harness badge*, proyek, waktu update terakhir, *turns* & *steps*, *total tokens*, *est. cost*, dan cuplikan pesan terakhir

---

## 5. Step-by-Step Pelaksanaan (Untuk Agentic AI)

Agentic AI harus mengeksekusi pembangunan secara berurutan per fase. Jangan melompat ke fase berikutnya sebelum **Checkpoint** fase aktif dinyatakan lulus.

### Step 1: Inisialisasi Proyek & Skema Database Terpadu
* Buat struktur repositori Go + Frontend (misalnya `cmd/server`, `internal/config`, `internal/db`, `internal/adapters/hermes`, `internal/adapters/opencode`, `internal/adapters/claudecode`, `internal/pricing`, `internal/api`, `web/`, dan `docs/`)
* Definisikan skema SQLite internal (`insights.db`) dengan tabel:
  * `ingest_cursors` (menyimpan *byte offset*, *line number*, *row cursor*, atau *file mtime/size* per sumber agar inkremental)
  * `unified_sessions` (`id`, `harness`, `external_session_id`, `project_name`, `title`, `model`, `started_at`, `updated_at`, `turns_count`, `steps_count`, `input_tokens`, `output_tokens`, `reasoning_tokens`, `cache_read_tokens`, `cache_write_tokens`, `total_tokens`, `est_cost_usd`, `cost_source`, `last_message_preview`)
  * `unified_events` (`id`, `session_id`, `harness`, `event_type`, `tool_name`, `command_head`, `tokens_delta`, `duration_ms`, `occurred_at`)
  * `daily_rollups` (agregat harian per *harness* & *project* untuk render grafik dan *heatmap* cepat)
* Buat modul resolusi *path* lintas OS untuk Hermes, OpenCode, dan Claude Code, termasuk dukungan *override* via *environment variable* / file konfigurasi JSON

### Step 2: Implementasi Adapter Hermes Agent
* Deteksi lokasi `state.db` (termasuk profil jika ada)
* Buka koneksi SQLite *read-only* (`?mode=ro&_busy_timeout=5000`) dan inspeksi *schema* tabel yang tersedia secara defensif (`PRAGMA table_info(...)`) agar tahan terhadap perbedaan versi Hermes
* Petakan sesi, pesan, *reasoning*, kompresi konteks, *tool calls*, dan perintah *shell* ke `unified_sessions` dan `unified_events`

### Step 3: Implementasi Adapter OpenCode
* Deteksi lokasi `opencode.db` lintas OS (`darwin`, `windows`, `linux`)
* Buka koneksi *read-only* dan dukung skema v2 (`session_v2`, `session_message`) dengan *fallback* ke struktur *legacy* bila tabel v2 belum ada
* Petakan *tokens input/output/reasoning/cache*, *cost*, *tool calls*, dan perintah *shell* ke skema terpadu

### Step 4: Implementasi Adapter Claude Code
* *Scan* direktori proyek Claude Code (`~/.claude/projects/` atau `$CLAUDE_CONFIG_DIR/projects/`) secara rekursif untuk file `.jsonl`
* Implementasikan *incremental reader* berbasis *byte offset* + deteksi *file truncation/rotation* (jika ukuran file mengecil, reset *offset* ke `0` dan bersihkan data lama dari file tersebut)
* Parse entri *assistant / user / tool_use / tool_result / thinking* serta *usage* (`input_tokens`, `output_tokens`, `cache_creation_input_tokens`, `cache_read_input_tokens`), lalu normalisasi nama *tool* (`Bash`, `Read`, `Edit`, `Write`, `Grep`, `Glob`, dll.) dan perintah *shell*

### Step 5: Kalkulator Biaya (*Pricing Engine*) & *File Watcher*
* Buat modul *pricing lookup* berbasis file JSON konfigurasi yang bisa diedit pengguna (dengan *default* harga per 1M token *input/output/cache_read/cache_write* untuk model umum)
* Jika sesi/event sudah punya *cost* eksplisit dari *harness*, gunakan nilai tersebut (`source = "harness"`); jika kosong, hitung estimasi (`source = "estimated"`)
* Pasang `fsnotify` untuk memantau perubahan pada file/WAL dari ketiga *harness* dan memicu *incremental sync* dengan *debounce* (misalnya 300–500 ms)

### Step 6: REST API / SSE & Embedded Web Dashboard
* Sediakan *endpoint* HTTP lokal di `127.0.0.1:9120`:
  * `GET /api/overview` (KPI, *cache hit*, *token stats*, *top tools*, *top commands*, *daily series*, *heatmap*)
  * `GET /api/sessions` (filter berdasarkan `harness`, `project`, `from`, `to`, `q`, sorting)
  * `GET /api/adapters/status` (status tiap *harness*, *path*, jumlah *file/db* terdeteksi, *last sync*, *last error*)
  * `GET /api/events` (SSE stream saat ada data baru masuk)
* Bangun antarmuka web responsif dengan tema gelap bersih, mendukung filter *Today / Last 7 days / Last 30 days*, filter *Harness*, kartu sesi, grafik token & biaya, *heatmap*, serta tabel *Tool Calls* & *Command Executions*
* *Embed* hasil *build* *frontend* ke dalam *binary* Go (`//go:embed`)

### Step 7: Pengujian Lintas OS, Fixture, Dokumentasi & Manual User
* Buat *test fixtures* sintetis/anonim untuk masing-masing *harness* (SQLite Hermes, SQLite OpenCode, Claude Code JSONL) agar *unit test* dan *integration test* dapat dijalankan di CI tanpa bergantung pada data asli mesin
* Uji *cross-compilation* (`GOOS=linux`, `GOOS=darwin`, `GOOS=windows`) dan verifikasi *race detector* (`go test -race ./...`)
* Tulis `README.md` serta dokumentasi lengkap di `docs/user-manual.md` yang mencakup:
  * **Manual Instalasi:** Cara menjalankan *binary* siap pakai per OS (Linux, macOS, Windows), cara *build* dari *source*, serta cara menjalankan sebagai *background service* / *daemon* (`systemd` di Linux, `launchd` di macOS, atau *service / scheduled task* di Windows)
  * **Manual Konfigurasi:** Penjelasan struktur file konfigurasi (`config.json` / `pricing.json`), *environment variables* (`HERMES_HOME`, `XDG_DATA_HOME`, `CLAUDE_CONFIG_DIR`, port server, *path* database/log kustom), dan cara menambahkan atau mengubah harga model
  * **Manual Penggunaan & Troubleshooting:** Cara membuka *dashboard* lokal (`http://127.0.0.1:9120`), cara akses dari perangkat lain / *server headless* lewat SSH *port forwarding* (`ssh -L 9120:127.0.0.1:9120 ...`), pembacaan metrik (*Cache Hit %*, *Est. Cost*, *Token Stats*, *Tool Calls*, *Command Executions*, dan *Session Cards*), serta *troubleshooting* umum (misalnya *path* tidak terdeteksi, database terkunci/WAL, atau data masih kosong)

---

## 6. Checkpoint & Kriteria Lolos Tiap Fase

* **Checkpoint 1 — Schema & Path Resolver:** `insights.db` berhasil dibuat secara otomatis; *path resolver* mengembalikan *path* yang valid untuk Linux, macOS, dan Windows tanpa *panic* saat direktori *harness* belum ada
* **Checkpoint 2 — Hermes Adapter:** Mampu membaca fixture `state.db` *read-only* saat file `*-wal` eksis, menghasilkan sesi, token, *tool calls*, dan perintah *shell* yang akurat, serta tidak memodifikasi file sumber
* **Checkpoint 3 — OpenCode Adapter:** Mampu membaca fixture `opencode.db` *read-only*, mengekstrak *input/output/cache/reasoning* dan *tool calls* tanpa error pada skema v2 maupun *legacy*
* **Checkpoint 4 — Claude Code Adapter:** Mampu mem-*parsing* file `.jsonl` multi-line/besar, menangani pembaruan inkremental (*append*) dan *file truncate*, serta mengekstrak *cache tokens*, *tool_use*, dan *command head*
* **Checkpoint 5 — Pricing & Live Watcher:** Perubahan pada file/DB memicu pembaruan data inkremental dalam `< 2 detik` tanpa menduplikasi sesi atau *event*; estimasi biaya muncul saat *cost* bawaan tidak tersedia
* **Checkpoint 6 — API & Web UI:** Binary tunggal dapat dijalankan, membuka UI di browser, menampilkan KPI, grafik, *heatmap*, *tool calls*, *commands*, dan daftar sesi dengan filter *harness* & rentang waktu berfungsi
* **Checkpoint 7 — Build, Test Gate & Manual:** `go test -race ./...` lulus 100%, *frontend build* sukses, *cross-compile* untuk `linux/amd64`, `linux/arm64`, `darwin/amd64`, `darwin/arm64`, dan `windows/amd64` berhasil tanpa error, serta manual instalasi, konfigurasi, dan penggunaan tersedia dan selaras dengan implementasi kode aktual

---

## 7. Daftar Task Granular untuk Agentic AI

Gunakan daftar task berikut sebagai *checklist* eksekusi berurutan:

- [ ] **T-01:** Inisialisasi modul Go (`go.mod`), struktur direktori proyek, dan *config loader* (`--port`, `--db-path`, `--config`, *env overrides*)
- [ ] **T-02:** Implementasi skema SQLite terpadu (`insights.db`), migrasi otomatis, dan helper koneksi *WAL + busy_timeout*
- [ ] **T-03:** Implementasi `path_resolver` lintas OS untuk Hermes, OpenCode, dan Claude Code
- [ ] **T-04:** Implementasi Hermes `state.db` *read-only adapter* (deteksi tabel dinamis, ekstraksi sesi, pesan, *reasoning*, *tool calls*, *bash commands*)
- [ ] **T-05:** Implementasi OpenCode `opencode.db` *read-only adapter* (skema v2 + *legacy fallback*, ekstraksi *tokens*, *cost*, *tool calls*, *bash commands*)
- [ ] **T-06:** Implementasi Claude Code `.jsonl` adapter (incremental *offset* tracking, *truncate* handling, ekstraksi *usage*, *cache*, *thinking*, *tool_use*, *bash commands*)
- [ ] **T-07:** Implementasi normalizer *tool names* (`bash`, `read`, `edit`, `write`, `grep`, `glob`, `compress`, `other`) dan ekstraktor *command execution* (`grep`, `sed`, `python3`, `node`, `git`, dll.)
- [ ] **T-08:** Implementasi `pricing.json` *loader* dan kalkulator estimasi biaya *fallback* + kalkulator *cache hit %*
- [ ] **T-09:** Implementasi *file watcher* (`fsnotify`) + *debouncer* + *incremental sync coordinator* + *daily rollup* aggregator
- [ ] **T-10:** Implementasi HTTP server (`127.0.0.1:9120`), REST API (`/api/overview`, `/api/sessions`, `/api/adapters/status`), dan SSE `/api/events`
- [ ] **T-11:** Implementasi *Web Dashboard* (KPI cards, *filter harness & time range*, *daily bar chart*, *activity heatmap*, *token stats*, *tool calls*, *command executions*, *session cards*)
- [ ] **T-12:** Integrasi `//go:embed` agar *Web Dashboard* ter-*bundle* di dalam *binary* Go
- [ ] **T-13:** Pembuatan *test fixtures* (Hermes SQLite, OpenCode SQLite, Claude Code JSONL) dan *unit/integration tests* (`go test -race ./...`)
- [ ] **T-14:** Verifikasi *cross-compilation* untuk Linux, macOS, dan Windows serta penulisan ringkasan proyek di `README.md`
- [ ] **T-15:** Buat **Manual Instalasi** (`docs/user-manual.md` bagian instalasi: *binary* per OS, *build* dari *source*, dan *background service* `systemd` / `launchd` / Windows service)
- [ ] **T-16:** Buat **Manual Konfigurasi** (`docs/user-manual.md` bagian konfigurasi: struktur `config.json`, *override path* Hermes/OpenCode/Claude Code, *environment variables*, dan pengaturan `pricing.json`)
- [ ] **T-17:** Buat **Manual Penggunaan & Troubleshooting** (`docs/user-manual.md` bagian penggunaan: menjalankan server, akses lokal & SSH *port forwarding*, membaca metrik *cache/cost/sessions*, serta *troubleshooting* umum)

---

## 8. Aturan Kerja Agentic AI Selama Implementasi

1. **Verifikasi Skema Sebelum Query:** Saat membaca `state.db` atau `opencode.db`, selalu periksa nama kolom/tabel yang ada terlebih dahulu agar tidak gagal jika ada perbedaan versi antar rilis *harness*
2. **Jangan Ubah File Sumber:** Seluruh *adapter* wajib beroperasi *read-only* terhadap data *harness*
3. **Tangani Data Kosong & *Partial*:** Banyak sesi agen terputus, belum selesai, atau tidak menyertakan *cost*/*reasoning*/*cache_write*. Pastikan *parser* tidak *panic* pada nilai `NULL` atau *missing field*
4. **Laporkan Asumsi:** Setiap kali menemukan format *field* yang ambigu pada *fixture* atau log, catat asumsi tersebut di komentar kode / *changelog* singkat saat menyelesaikan *task*
