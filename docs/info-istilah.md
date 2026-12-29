# Harness Insights — Info & Istilah

Local-first observability untuk AI coding agent (Hermes, OpenCode, Claude Code, DeepSeek). Ringkasan fitur, cara pakai, dan kamus istilah. · Versi {{version}}

## Cara mengakses

Dashboard membaca data dari harness secara **read-only** dan menyajikan visibilitas pemakaian AI. Data tidak pernah diubah/ditulis;

### Akses server
Cukup akses server, pastikan terhubung VPN. Buka `http://10.30.101.69:9120/` di browser.

### Akses lokal
Perlu clone project dulu, kemudian jalankan, lalu akses. Di mesin kamu: `git clone https://gitlab-cloud.uii.ac.id/core/harness-insights.git`, masuk ke folder project, jalankan `./run.sh` (atau `make build` lalu `./bin/agent-context-insights`), lalu buka `http://127.0.0.1:9120/` di browser. Cocok untuk pengembangan/pengujian di mesin sendiri.

### Deploy docker
Clone project dulu (`git clone https://gitlab-cloud.uii.ac.id/core/harness-insights.git`), lalu jalankan `docker compose up` (ikuti README → "Deployment (Docker)"), lalu akses `http://localhost:9120/` (atau IP host) di browser. Cukup satu URL, tanpa clone manual saat runtime — dependency dikontainerisasi.

### Download macOS
Download aplikasi macOS ([Unduh aplikasi macOS](/public/HarnessInsights-macos.dmg)), lalu jalankan. Catatan: app .dmg belum ditandatangani/notarisasi, jadi saat pertama dibuka bisa muncul "… is damaged and can't be opened" (Gatekeeper). Kalau begitu, pindahkan app ke `/Applications`, lalu di Terminal jalankan `xattr -dr com.apple.quarantine "/Applications/Harness Insights.app"`, lalu buka lagi. (Alternatif: klik kanan → Open, atau System Settings → Privacy & Security → Open Anyway.)

## Cara menginputkan API key

API key AIGateway diperlukan untuk kartu **Actual Cost** dan tab **Models** (daftar model). Key disimpan di browser (localStorage), dikirim ke backend sebagai header `Authorization: ***` dan **tidak pernah disimpan di server**.

1. Klik kartu **API Key** (tombol 🔑) di baris KPI, atau buka tab **Models** → form *API key*.
2. Masukkan key dengan awalan `sk-…` dari AIGateway (`http://10.30.103.19:4000/v1`).
3. Klik **Save**. Untuk menghapus/clear, simpan dengan field kosong.
4. Bila key salah/tidak valid, kartu Actual Cost menampilkan `-` + tombol ⓘ (detail error di modal).

## Konsep dasar

Silakan merujuk tabel definisi berikut untuk seluruh istilah di dashboard.

| Istilah | Penjelasan |
| --- | --- |
| Harness | AI coding agent di terminal yang dipantau: Hermes, OpenCode, Claude Code, DeepSeek. |
| Session | Satu percakapan/layanan AI antara user dan harness. |
| Event | Satu kejadian di dalam session (memanggil tool, menjalankan perintah, hasil tool). |
| Turn | Satu putaran instruksi user + jawaban AI. |
| Step | Satu langkah kerja AI dalam sebuah turn (sering = antar panggilan model). |
| Token | Satuan teks terkecil yang dipahami model (≈ 0,75 kata). Ditampilkan ringkas (50.8M). |
| MTok / per Mtok | Per 1 juta token; satuan harga ongkos model. |

## Token — lima komponen

| Istilah | Penjelasan |
| --- | --- |
| Input | Token isi permintaan (system · user · isi file/context). |
| Output | Token jawaban yang dihasilkan model. |
| Reasoning | Token proses berpikir; dibebankan sama seperti Output. |
| Cache read | Token dibaca dari prompt-cache. |
| Cache write | Token disimpan ke cache. |
| Total tokens | Jumlah kelima komponen di atas. |

## Kartu KPI Overview

| Istilah | Penjelasan |
| --- | --- |
| Sessions | Jumlah session AI dalam rentang; angka kecil = yang diarsipkan (archived). |
| Tokens Used | Total seluruh token (jumlah 5 komponen); sub "Turns N" = jumlah turn. |
| Est. Cost | Estimasi ongkos hitung lokal memakai tabel harga × pemakaian token. Sub = berapa session yang terharga. |
| Actual Cost | Ongkos aktual dari AIGateway (relay /key/info): spend / max budget + % pemakaian. Perlu API key. |
| Cache Hit | Indikator pemakaian prompt-cache, bukan kualitas model. Rumus: cache_read / (input + cache_read). |
| Tool Calls | Banyaknya panggilan tool; sub = total lama tool berjalan. |
| Active Time | Total lama "hadir"/lifetime session: SUM(updated_at − started_at). Bukan jam aktif bersih hari ini — sesi lintas tengah malam dihitung penuh. |
| API Key | Key AIGateway (localStorage) + sub total spend key. Tombol 🔑 membuka modal set/clear key. |

## Panel ranking & section

| Istilah | Penjelasan |
| --- | --- |
| By Project | Peringkat project berdasarkan jumlah session; detail token + est. cost. |
| Skill Loaded | Skill (keahlian AI) yang dipanggil; dikeluarkan dari daftar command. |
| Tool Calls | Peringkat tool/nama tool terbanyak dipanggil. |
| Command Executions | Peringkat perintah/program shell yang dijalankan (git, npm, python3, …). |

**Recent sessions** = kartu 6 sesi terbaru (badge harness, judul — dipotong 33 karakter + …, hover untuk judul penuh — preview, turns/steps, token, ongkos, tool/command, model). **Harness & Paths** = lokasi file sumber tiap harness (read-only) + pemakaiannya dalam rentang; harness yang tidak tersedia tampil "not found" tanpa menggagalkan dashboard.

## Tab Models — card & health check

Setelah API key disimpan, tab Models menampilkan baris 3 card (Models | Model Usage | Key info) diikuti Spend logs dan bagian Pricing. Bila AIGateway tidak terjangkau, satu banner generik muncul di atas tab — detail teknis tidak ditampilkan di UI.

| Istilah | Penjelasan |
| --- | --- |
| Models | Daftar model yang bisa dijangkau key (AIGateway /v1/models, OpenAI-compatible). Check per baris & Check all menguji kesehatan; hasil per baris ditampilkan ikon SVG — centang (sehat) / silang (gagal) — dan belum dicek berarti tanpa ikon. Klik ikon untuk modal detail JSON. Check all = ringkasan "X/Y healthy"; saat memeriksa tombol jadi "Checking…". |
| Model Usage | Rekap mini SELURUH riwayat spend logs (2 kolom × 4 baris): Most-used model, Avg tokens/request, Top model by tokens, Total tokens, Top model by spend, Total spend, Prompt vs completion tokens, Model count — tiap tile ada keterangan kecil. Footer: "N requests · all logs · dd/mm/yyyy → dd/mm/yyyy". Saat data diambil tampil label "Loading…" dan spinner di tiap tile (bukan "—"). |
| Key info | Alias key, Spend (kumulatif, 4 desimal), Max budget, Budget used % + bar warna (hijau <70%, kuning 70–90%, merah ≥90%), Remaining, dan Budget reset dalam WIB + "(in Xd Xh)" / "(telah lewat)". |
| Spend logs | Log per request, 10 baris/halaman (Prev/Next di kanan bawah): No., Time, Model, Tokens, Spend, Duration, Call type, Request ID. Tokens = "total (p prompt / c completion)". Filter model dan rentang tanggal ada di kanan atas (tanpa label); keduanya juga memengaruhi Card Model Usage. Log hanya milik key pemanggil. |
| Banner error | Bila AIGateway tidak terjangkau, satu banner generik muncul di atas tab; detail teknis (HTTP/host) tidak ditampilkan di UI. |
| Download/Upload CSV | Tombol di bagian Pricing hanya muncul untuk key alias "pricing manager" — divalidasi server-side (hash alias), bukan dari browser. |

## Tab Models & Pricing — tabel harga

| Istilah | Penjelasan |
| --- | --- |
| No. | Nomor urut baris. |
| Model | Nama model; bertanda "default fallback" bila memakai harga default. |
| Sessions | Berapa session memakai model ini. |
| Input | Harga per 1 juta token input (USD). |
| Output | Harga per 1 juta token output (termasuk reasoning). |
| Cache read / write | Harga per 1 juta token yang dibaca / ditulis ke cache. |

Harga bawaan dari `docs/pricing - pricing.csv`; `pricing.json` menimpanya. Model tak dikenal memakai baris `default`. Rumus ongkos per 1 juta token (USD): input×in + output×out + reasoning×out + cache_read×cr + cache_write×cw, ÷ 1.000.000.

## Istilah kunci lain

| Istilah | Penjelasan |
| --- | --- |
| Priced vs fallback | Priced = model punya harga eksplisit; fallback = pakai harga default. |
| Cost_source | harness = ongkos dari harness (menang); estimated = hitung lokal. |
| Throughput tok/s | Token non-cache dibagi total active seconds; tampil saat active time ≠ 0. |
| AIGateway | Proxy LLM di http://10.30.103.19:4000; sumber Actual Cost + daftar Models. |
| Live vs Polling | Live = update real-time via SSE; Polling = butuh Refresh manual. |
| Export PDF | Merender Overview menjadi satu halaman A4-landscape; nama file memuat range. |
| Theme | Tampilan terang/gelap; tombol ikon bulan/matahari di bar atas (icon-only). Pilihan disimpan di browser. |

## FAQ singkat

| Istilah | Penjelasan |
| --- | --- |
| Active Time > 24 jam padahal baru siang? | Active Time = total lifetime sesi yang updated_at-nya hari ini; sesi lintas tengah malam dihitung penuh. Bukan jam aktif bersih hari ini. |
| Est. Cost beda dengan Actual Cost? | Est. = hitung lokal pakai tabel harga sendiri; Actual = dari AIGateway tempat key dipakai. |
| Model bertanda "default fallback"? | Model belum punya harga sendiri, jadi memakai harga default. |
| Apakah data harness ikut diubah? | Tidak. Sumber harness dibuka read-only dan tidak pernah ditulis. |
| Kenapa tombol Download/Upload CSV tidak muncul di Pricing? | Hanya key alias "pricing manager" yang berhak; validasi server-side (hash alias). Key lain tidak melihat tombolnya. |
| Kenapa Model Usage menampilkan spinner / "—"? | Selama agregasi menarik seluruh halaman spend logs (bisa beberapa detik), tiap tile menampilkan spinner + label "Loading…"; bila data belum ada / AIGateway tak terjangkau, tile tetap "—". |
| Kenapa judul session terpotong? | Judul Recent sessions dipotong 33 karakter + …; arahkan kursor ke judul untuk teks penuh. |

%%FOOTER%%
Dok. lengkap: `docs/istilah-dan-definisi.md` · manual: `docs/user-manual.md`
