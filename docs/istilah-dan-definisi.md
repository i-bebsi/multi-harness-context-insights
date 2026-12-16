# Harness Insights — Kamus Istilah & Definisi

Dokumen ini menjelaskan setiap istilah, kartu (card), panel, kolom, dan angka yang
muncul di dashboard Harness Insights. Ditulis agar bisa dipahami oleh pembaca
non-teknis maupun teknis. Jika sebuah istilah punya dua makna (awam vs teknis),
keduanya dijelaskan.

Versi dokumen ini menyelaraskan istilah dengan kode sumber (Go backend
`internal/api/`, frontend React `web/src/`) dan `docs/user-manual.md`. Bila ada
selisih antara dokumen dan tampilan, yang benar adalah tampilan + kode.

### Info & istilah (modal)

Tombol info di header membuka modal **Info & Istilah** — referensi fitur/istilah
ringkas (akses, API key, kartu KPI, konsep, tab Models & Pricing, FAQ). Konten
modal di-generate saat build dari `docs/info-istilah.md`; dokumen panjang ini
(`istilah-dan-definisi.md`) dan `docs/user-manual.md` adalah panduan lengkapnya.

---

## 1. Konsep dasar (perlu dipahami dulu)

| Istilah | Arti awam | Arti teknis / di kode |
| --- | --- | --- |
| **Harness** | "Peralatan/sarung kerja" — sebuah AI coding agent yang memakai AI untuk mengerjakan tugas di terminal. Dashboard ini memantau 4 harness: **Hermes**, **OpenCode**, **Claude Code**, **DeepSeek** (DeepSeek Harness / `dsh`). | Kategori sumber data. Disimpan di kolom `harness` tabel `unified_sessions` / `unified_events`. |
| **Session** | Satu "percakapan/layanan" AI yang dibuka user dengan sebuah harness. Contoh: "Baca plan lalu jalankan". | Satu baris `unified_sessions`; punya `started_at`, `updated_at`, `total_tokens`, dst. |
| **Event** | Satu kejadian kecil di dalam session (mis. memanggil tool, menjalankan perintah, hasil tool). | Satu baris `unified_events`; punya `event_type` (`tool_call`, dsb.). |
| **Turn** | Satu putaran pemberian instruksi dari user + jawaban AI ("giliran bicara"). | Kolom `turns_count` per session. |
| **Step** | Satu langkah kerja AI dalam menjalankan sebuah turn (sering = antar panggilan model). | Kolom `steps_count` per session; dipakai sebagai proksi jumlah "model calls". |
| **Token** | Satuan teks terkecil yang dipahami model bahasa. Kasar: 1 token ≈ 0,75 kata. Angka token biasa ditampilkan ringkas (`50.8M` = 50,8 juta). | Kolom `*_tokens` di tabel; dijumlahkan dengan SQL `SUM`. |
| **MTok / per Mtok** | "Million tokens" = per 1 juta token. Satuan harga ongkos model. | `priceRow` di kode: `input_per_mtok` = harga per 1 juta token. |

### Token: lima komponen (taxonomy nyata dari model)
Angka "tokens" di dashboard adalah jumlah lima komponen ini; yang tidak disebut
harness dianggap 0 (tidak dibuat-buat):

| Komponen | Arti |
| --- | --- |
| **Input** | Token yang dikirim ke model sebagai *isi permintaan* (system, user, isi file/context). Donut menandai ini "Input (system·user·ctx)". |
| **Output** | Token yang dihasilkan model sebagai jawaban. |
| **Reasoning** | Token "proses berpikir" model sebelum menjawab. **Dibebankan sama seperti Output** (billing-nya = tarif output). |
| **Cache read** | Token yang dibaca dari prompt-cache (model mengingat bagian percakapan yang sama, jadi tidak dihitung ulang penuh). |
| **Cache write** | Token yang disimpan ke cache agar bisa dibaca lagi. |
| **Total tokens** | Jumlah kelima komponen di atas. |

---

## 2. Filter (di bar atas Overview)

| Filter | Arti |
| --- | --- |
| **Range/Time range** | Rentang waktu data: `Today` (hari ini, sejak 00:00), `7 days`, `30 days`, `All` (semua), `Custom` (pilih tanggal). Default = `Today`. |
| **Harness** | Pilih `All`, `Hermes`, `OpenCode`, `Claude Code`, atau `DeepSeek`. |
| **Project** | Pilih satu project (diisi otomatis dari data range aktif) atau All projects. |
| **Search** | Cari berdasarkan judul/title, project, external session id, atau model. |

**Penting — cara filter ini "menghitung" sesi:** filter memakai kolom
`updated_at` sesi (kapan sesi terakhir diperbarui), bukan kapan mulai. Detail
ini penting dipahami (lihat `Active Time`).

---

## 3. Kartu KPI Overview (baris 8 kartu di atas)

| Kartu | Angka yang tampil | Definisi / cara hitung |
| --- | --- | --- |
| **Sessions** | jumlah + `incl. X archived` | Jumlah semua session dalam rentang; angka kecil adalah yang berstatus `archived` (diarsipkan). |
| **Tokens Used** | token ringkas + `Turns N` | Total seluruh token dalam rentang (jumlah 5 komponen); sub = jumlah total turn. |
| **Est. Cost** | `$X.XX` + `N of M priced` | **Estimasi ongkos** dihitung lokal: pakai tarif pricing JSON/CSV dikali pemakaian token. Sub = berapa session yang "terharga" (priced) dari total. |
| **Actual Cost** | `$spend/$max` + `X% of budget` | **Ongkos aktual** dari AIGateway (relay `/key/info`): `spend` = total pemakaian kumulatif key, `max_budget` = batas budget. `%` = spend/budget, warna hijau→kuning→merah (<70%, 70–90%, ≥90%). Bila key belum diset → `not configured`; bila API gagal → `-` + tombol ⓘ (detail error di modal). |
| **Cache Hit** | persen + `across N sessions` | Indikator pemakaian prompt-cache, BUKAN kualitas model. Rumus: `cache_read / (input + cache_read)`. |
| **Tool Calls** | jumlah + `tool runs ...` | Banyaknya event `tool_call` (panggilan tool). Sub = total lama tool benar-benar berjalan (`tool_run_seconds` via `fmtDuration`). |
| **Active Time** | durasi (`21h30m` dst.) + `N model calls` | **Total lama "hadir"/lifetime session** dalam rentang: `SUM(updated_at − started_at)` per session (dibulatkan ke ≥ 0). ⚠️ **Bukan** jam aktif bersih hari ini — karena memakai `updated_at`, sebuah sesi yang mulai kemarin tapi selesai pagi ini ikut dihitung *penuh* (termasuk lewat tengah malam). Sub = jumlah model calls. |
| **API Key** | alias key + `total spend $X` | Key AIGateway tersimpan di browser (`localStorage['aci-aigateway-key']`), dikirim sebagai header `Authorization: Bearer` — **tidak pernah disimpan server**. Sub menampilkan total spend key. Tombol 🔑 membuka modal untuk set/clear key. |

### Tentang Actual Cost vs Est. Cost
- **Est. Cost** = perhitungan lokal "kira-kira" memakai tabel harga sendiri.
- **Actual Cost** = angka "pas" dari AIGateway (proxy LLM) tempat key dipakai.
  Karena bersumber dari dua tempat berbeda, nilainya bisa berbeda.

### Format durasi (`fmtDuration`)
Durasi ditampilkan ringkas: `≥30 hari` → `3M05d` (bulan+hari, 1 bulan = 30 hari),
`≥24 jam` → `1d05h`, selain itu `1h22m` / `5m03s` / `42s`.

---

## 4. Donut (grafik lingkaran) & Activity

### Token Stats
Donut besar = komposisi lima token: Input (system·user·ctx), Output (answers),
Reasoning, Cache read, Cache write. Persen = proporsi tiap komponen terhadap
total; angka di kanan = nilai aktualnya. (Menggunakan taxonomy token nyata,
bukan perkiraan per-pesan.)

### Timing Stats
Donut kecil = pembagian **waktu** dalam sebuah "session lifetime" (durasi
lifetime sesi). Waktu tool dipecah per **kategori tool**, lalu ada sisa model:

| Segmen | Arti |
| --- | --- |
| **Kategori tool** (bash, file read/edit/write, search/grep/glob, skill, compress, todo, other) | Total waktu tool benar-benar berjalan per kategori (jumlahan durasi `tool_result` per kategori, dijaga dari nilai tak valid). |
| **Model & other** | Lifetime sesi dikurangi semua tool runs — mencakup waktu model + selisih yang tidak dilaporkan harness terpisah (mis. latency reasoning, TTFT, jeda). |

Tengah donut = `lifetime_seconds`; sub-tengah = **throughput tok/s** (lihat
bawah). Jika tidak ada data lifetime → `n/a`.

### Activity (heatmap kalender)
Peta panas 365 hari: setiap kotak = satu hari; warna menunjukkan intensitas
(sessions & tokens — hover untuk detail). Kotak kosong di awal = hari sebelum
data mulai.

---

## 5. Panel daftar ranking (4 panel)

| Panel | Isi |
| --- | --- |
| **By Project** | Peringkat project berdasarkan jumlah session; detail = token + est. cost project. |
| **Skill Loaded** | Skill (kemampuan/keahlian AI) yang dipanggil lewat tool skill harness (Hermes `skill_view`, Claude Code `Skill`); detail = berapa session memuat skill itu. Dikeluarkan dari daftar command (bukan perintah shell). |
| **Tool Calls** | Peringkat tool/nama tool terbanyak dipanggil. |
| **Command Executions** | Peringkat perintah/program shell yang dijalankan (`git`, `npm`, `python3`, …). |

Setiap panel daftar memaginasi **7 baris per halaman**; indikator halaman
(Prev/Next) hanya muncul bila ada lebih dari 7 baris.

---

## 6. Panel Recent sessions, Harness & Paths

### Recent sessions
Kartu 6 sesi terbaru (paling baru diperbarui). Setiap kartu menampilkan:
badge harness, project, judul, pratinjau pesan terakhir, `turns · steps`,
tokens, ongkos, jumlah tools & commands, dan nama model. Judul terpotong di
33 karakter + `…`; arahkan kursor ke judul untuk melihat teks penuh.

### Harness & Paths
Panel yang menggabungkan: lokasi file sumber tiap harness (path database/log,
dibaca **read-only**) + pemakaiannya dalam rentang aktif (sessions, tokens,
cost). Harness yang tidak ditemukan tidak menggagalkan dashboard — hanya tak
ada baris pemakaian.

---

## 7. Tab Models & Pricing

### Susunan tab
Header besar tab = "Models & Pricing" + tombol Refresh. Urutan tampil: baris 3
card (**Models** | **Model Usage** | **Key info**, sejajar & tinggi sama) →
**Spend logs** → hint token `p`/`c` → bagian **Pricing**, **Formula**,
**Notes**. Tanpa API key, tab hanya menampilkan form input key. Bila AIGateway
tidak terjangkau, satu banner generik muncul di atas tab ("Could not reach
AIGateway — …"); detail teknis (HTTP/host) tidak ditampilkan di UI.

### Card Models (cek kesehatan model)
- Daftar model yang BISA diakses key tersebut, dari endpoint `/v1/models`
  AIGateway (format OpenAI-compatible). Ini model yang tersedia **untuk key
  yang dipakai**, bukan semua model di proxy.
- **Check** per baris & **Check all**: menguji kesehatan model lewat relay
  `/health?model_id=<id>`. Hasil per baris ditampilkan sebagai ikon SVG:
  centang (sehat), tanda silang (gagal), atau dash (belum dicek).
- Ikon itu bisa diklik untuk membuka **modal detail** berisi JSON respons
  health. Saat pemeriksaan berjalan tombol menjadi "Checking…" (nonaktif).
- **Check all** menampilkan ringkasan `X/Y healthy` di samping tombol.
- Daftar model dipaginasi, **7 model per halaman**.
- Nama model panjang ditampilkan dengan alias (mis.
  `deepseek-ai/DeepSeek-V4-Flash-0731` → `nvidia-dgx`).

### Card Key info
| Baris | Definisi |
| --- | --- |
| **Alias key** | Nama/alias key di AIGateway. |
| **Spend** | Total pemakaian kumulatif key (4 desimal). |
| **Max budget** | Batas budget key. |
| **Budget used** | spend/budget dalam % + bar berwarna: hijau <70%, kuning 70–90%, merah ≥90%. |
| **Remaining** | budget − spend (dibulatkan minimal 0). |
| **Budget reset** | Waktu reset budget dalam WIB (Asia/Jakarta) + "(in Xd Xh)" atau "(telah lewat)". |

### Card Model Usage (rekap mini)
Agregat dari **seluruh riwayat** spend logs (semua halaman ditarik — maks 200 —
bukan hanya halaman aktif). Susunan 2 kolom × 4 baris; tiap tile = label + nilai
+ keterangan kecil:

| Tile | Nilai | Keterangan |
| --- | --- | --- |
| **Most-used model** | Model dengan request terbanyak | most requests |
| **Avg tokens/request** | Total token ÷ jumlah request | average usage |
| **Top model by tokens** | Model dengan token terbanyak | most tokens |
| **Total tokens** | Jumlah seluruh token | N requests |
| **Top model by spend** | Model dengan spend terbesar | $X spend |
| **Total spend** | Jumlah seluruh spend | avg $X/request |
| **Prompt vs completion tokens** | prompt / completion | prompt / completion tokens |
| **Model count** | Banyaknya model berbeda | N total requests |

Footer card: `N requests · all logs · dd/mm/yyyy → dd/mm/yyyy` (rentang min–max
waktu request, format tanggal dd/mm/yyyy). Saat data diambil, panel menampilkan
"Loading…" dan tile berisi `—`.

### Spend logs
Log pemakaian per request, 10 baris/halaman (tombol Prev/Next di kanan bawah,
indikator `page N/M`). Kolom: No., Time, Model, Tokens, Spend, Duration, Call type,
Request ID. Format Tokens: `total (p prompt / c completion)` — p = prompt
tokens, c = completion tokens (hint di bawah tabel). Filter **model** dan
**rentang tanggal** ada di kanan atas (tanpa label); keduanya juga memengaruhi
Card Model Usage. Sumber: relay `/spend/logs/v2` dengan Bearer key — log yang
tampil hanya milik key pemanggil.

### Hak akses pricing (Download/Upload CSV)
Tombol Download/Upload CSV pada bagian Pricing hanya muncul untuk key alias
yang berhak mengelola pricing. Validasi dilakukan **server-side** (perbandingan
hash alias), bukan dari browser — key lain tidak melihat tombolnya.

### Bagian Pricing (di bawah card)
Kolom tabel harga:

| Kolom | Definisi |
| --- | --- |
| **No.** | Nomor urut baris. |
| **Model** | Nama model; `code`-style. Bila bukan dari tabel harga sendiri, ditandai `default fallback` (memakai harga default). |
| **Sessions** | Berapa session memakai model ini (0 + tidak ditampilkan → `—`). |
| **Input** | Harga per 1 juta token *input* (USD, dengan simbol `$`). |
| **Output** | Harga per 1 juta token *output* (termasuk reasoning — reasoning dibebankan sebagai output). |
| **Cache read** | Harga per 1 juta token yang dibaca dari cache. |
| **Cache write** | Harga per 1 juta token yang ditulis ke cache. |

**Tentang sumber harga:**
- Tarif bawaan dari `docs/pricing - pricing.csv` (ditanam/inline di binary).
- `pricing.json` (di `~/.agent-context-insights/`) **menimpa** bawaan; entri
  file menang, sisanya diisi bawaan.
- **Default row** dipakai untuk model yang tidak dikenal.
- Model dikenal dicocokkan: nama persis → nama tanpa provider → akhiran
  terpanjang. Contoh `deepseek/deepseek-v4-pro` cocok ke `deepseek-v4-pro`.
- Rumus ongkos: `(input×in_price + output×out_price + reasoning×out_price +
  cache_read×cache_read_price + cache_write×cache_write_price) / 1.000.000`,
  dalam USD.
- Upload CSV menambah/memperbarui baris lalu menulis ulang `pricing.json` dan
  menghitung ulang estimasi; edit manual butuh restart server.
- Jika harness memberikan ongkos sendiri, nilai itu menang (`cost_source:
  harness`); selain itu `estimated`.

---

## 8. Istilah kunci lain

| Istilah | Definisi |
| --- | --- |
| **Priced vs fallback** | `priced` = model punya harga eksplisit (dari tabel); `fallback` = memakai harga `default`. |
| **Est. cost / est_cost_usd** | Estimasi ongkos per session hasil hitung lokal. |
| **Cost_source** | Penanda asal ongkos: `harness` (dari harness, menang) vs `estimated` (hitung lokal). Di praktik banyak `estimated`. |
| **Throughput tok/s** | Kecepatan: token non-cache (input+output+reasoning) dibagi total active seconds. Hanya tampil saat active time ≠ 0. |
| **Cache hit %** | `cache_read / (input + cache_read)`. |
| **Tool name normalization** | Nama tool dinormalisasi (awalan `__`/`.`/`:` dipisah); tool tak dikenal → `other`. |
| **Command head** | Nama program utama dari sebuah perintah shell (`git`, `npm`, dsb.). |
| **AIGateway** | (dulu/proxy LLM) server proxy LLM di `http://10.30.103.19:4000`. Endpoint spend/key & `/v1/models` ada di root-nya; dipakai untuk Actual Cost + daftar Models. Nama dalam UI & kode = "AIGateway", bukan LiteLLM. |
| **localStorage** `aci-aigateway-key` | Tempat key tersimpan di browser; dikirim ke Go sebagai `Authorization: Bearer`, tidak pernah dipersist server. |
| **SSE / Live vs Polling** | `Live` = server push update real-time via `/api/events`; `Polling` = koneksi putus/SSE tak ada, butuh tombol Refresh manual. |
| **Export PDF** | Merender seluruh Overview (KPI, chart, heatmap, donut, panel, recent sessions, Harness & Paths) menjadi **satu** halaman A4-landscape; nama file memuat range + timestamp. |
| **Theme (Light/Dark)** | Tampilan terang/gelap; tombol ikon bulan/matahari di bar atas (icon-only). Pilihan disimpan di browser, kunjungan pertama mengikuti setelan OS. |

---

## 9. FAQ singkat (menjawab kebingungan umum)

**"Ini baru jam 11 pagi, kenapa Active Time sudah 21h30m?"**
Karena Active Time = total lifetime sesi yang `updated_at`-nya hari ini. Sesi
yang mulai kemarin siang dan selesai pagi ini dihitung penuh (termasuk lewat
tengah malam). Jadi bukan "jam aktif bersih hari ini", melainkan agregat durasi
sesi yang tersentuh hari ini. (Lihat kartu **Active Time** & catatan filter.)

**"Kenapa Est. Cost dan Actual Cost beda?"**
Dua sumber berbeda: Est. = hitung lokal pakai tabel harga sendiri; Actual = dari
AIGateway tempat key dipakai. (Lihat §3.)

**"Kenapa ada model bertanda `default fallback`?"**
Model itu belum punya harga sendiri di tabel, jadi dipakai harga `default`. (Lihat §7.)

**"Kenapa ada baris model `(blank)` jika diunduh CSV?"**
Export `pricing.csv` menulis `(blank)` untuk model kosong; jika di-upload ulang
ia jadi entri mati. Tidak perlu menambah `(blank)` secara manual — model kosong
otomatis pakai fallback. (Referensi kode/internal.)

**"Apakah app mengubah data harness saya?"**
Tidak. Sumber harness dibuka `mode=ro` + `query_only` dan tidak pernah ditulis.
Perubahan skema/data hanya boleh via barang-barang sendiri pengguna.

**"Kenapa tombol Download/Upload CSV tidak muncul di bagian Pricing?"**
Hanya alias key "pricing manager" yang berhak; validasi dilakukan server-side
(hash alias), bukan dari browser. Key lain tidak melihat tombolnya. (Lihat §7.)

**"Kenapa card Model Usage masih `—` atau bertuliskan Loading…?"**
Card menarik seluruh halaman spend logs untuk agregasi — bila riwayat panjang,
proses ini bisa beberapa detik. Bila AIGateway tidak terjangkau, tile tetap
`—`. (Lihat §7.)

**"Kenapa judul session di Recent sessions terpotong?"**
Judul dipotong 33 karakter + `…` agar kartu rapi; arahkan kursor ke judul
untuk melihat teks penuh. (Lihat §6.)

---

## 10. Catatan istilah terkait kebijakan database

Sebagai lingkungan kerja: **tidak boleh menjalankan DDL/DML (CREATE/ALTER/DROP/
INSERT/UPDATE/DELETE) langsung ke database mana pun** tanpa izin eksplisit.
Untuk pekerjaan yang butuh perubahan data/skema, cukup buat draft
query/migration/script lalu tunggu izin. Query `SELECT`/read-only selalu boleh.

---

_Berakhirnya dokumen. Untuk langkah-langkah instalasi/konfigurasi, lihat_
_`docs/user-manual.md`; untuk detail teknis, lihat kode sumber `internal/api/`_
_dan `web/src/`._
