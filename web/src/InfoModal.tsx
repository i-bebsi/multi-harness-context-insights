import { useEffect, useState } from 'react'

type DefRow = { t: string; d: string }

function DefTable({ t, d, rows }: { t?: string; d?: string; rows: DefRow[] }) {
  return (
    <div className="info-block">
      {t && <h4>{t}</h4>}
      {d && <p className="info-desc">{d}</p>}
      <table className="info-table">
        <tbody>
          {rows.map((r) => (
            <tr key={r.t}>
              <th>{r.t}</th>
              <td>{r.d}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

const kpiRows: DefRow[] = [
  { t: 'Sessions', d: 'Jumlah session AI dalam rentang; angka kecil = yang diarsipkan (archived).' },
  { t: 'Tokens Used', d: 'Total seluruh token (jumlah 5 komponen); sub "Turns N" = jumlah turn.' },
  { t: 'Est. Cost', d: 'Estimasi ongkos hitung lokal memakai tabel harga × pemakaian token. Sub = berapa session yang terharga.' },
  { t: 'Actual Cost', d: 'Ongkos aktual dari AIGateway (relay /key/info): spend / max budget + % pemakaian. Perlu API key.' },
  { t: 'Cache Hit', d: 'Indikator pemakaian prompt-cache, bukan kualitas model. Rumus: cache_read / (input + cache_read).' },
  { t: 'Tool Calls', d: 'Banyaknya panggilan tool; sub = total lama tool berjalan.' },
  { t: 'Active Time', d: 'Total lama “hadir”/lifetime session: SUM(updated_at − started_at). Bukan jam aktif bersih hari ini — sesi lintas tengah malam dihitung penuh.' },
  { t: 'API Key', d: 'Key AIGateway (localStorage) + sub total spend key. Tombol 🔑 membuka modal set/clear key.' },
]

const tokenRows: DefRow[] = [
  { t: 'Input', d: 'Token isi permintaan (system · user · isi file/context).' },
  { t: 'Output', d: 'Token jawaban yang dihasilkan model.' },
  { t: 'Reasoning', d: 'Token proses berpikir; dibebankan sama seperti Output.' },
  { t: 'Cache read', d: 'Token dibaca dari prompt-cache.' },
  { t: 'Cache write', d: 'Token disimpan ke cache.' },
  { t: 'Total tokens', d: 'Jumlah kelima komponen di atas.' },
]

const conceptRows: DefRow[] = [
  { t: 'Harness', d: 'AI coding agent di terminal yang dipantau: Hermes, OpenCode, Claude Code, DeepSeek.' },
  { t: 'Session', d: 'Satu percakapan/layanan AI antara user dan harness.' },
  { t: 'Event', d: 'Satu kejadian di dalam session (memanggil tool, menjalankan perintah, hasil tool).' },
  { t: 'Turn', d: 'Satu putaran instruksi user + jawaban AI.' },
  { t: 'Step', d: 'Satu langkah kerja AI dalam sebuah turn (sering = antar panggilan model).' },
  { t: 'Token', d: 'Satuan teks terkecil yang dipahami model (≈ 0,75 kata). Ditampilkan ringkas (50.8M).' },
  { t: 'MTok / per Mtok', d: 'Per 1 juta token; satuan harga ongkos model.' },
]

const panelRows: DefRow[] = [
  { t: 'By Project', d: 'Peringkat project berdasarkan jumlah session; detail token + est. cost.' },
  { t: 'Skill Loaded', d: 'Skill (keahlian AI) yang dipanggil; dikeluarkan dari daftar command.' },
  { t: 'Tool Calls', d: 'Peringkat tool/nama tool terbanyak dipanggil.' },
  { t: 'Command Executions', d: 'Peringkat perintah/program shell yang dijalankan (git, npm, python3, …).' },
]

const modelsTabRows: DefRow[] = [
  { t: 'Models', d: 'Daftar model yang bisa dijangkau key (AIGateway /v1/models, OpenAI-compatible). Check per baris & Check all menguji kesehatan: ✓ sehat, ✗ gagal, — belum dicek; klik ikon untuk modal detail JSON. Check all = ringkasan "X/Y healthy"; saat memeriksa tombol jadi "Checking…".' },
  { t: 'Model Usage', d: 'Rekap mini SELURUH riwayat spend logs (2 kolom × 4 baris): Most-used model, Avg tokens/request, Top model by tokens, Total tokens, Top model by spend, Total spend, Prompt vs completion tokens, Model count — tiap tile ada keterangan kecil. Footer: "N requests · all logs · dd/mm/yyyy → dd/mm/yyyy". Saat data diambil tampil "Loading…" dan tile "—".' },
  { t: 'Key info', d: 'Alias key, Spend (kumulatif, 4 desimal), Max budget, Budget used % + bar warna (hijau <70%, kuning 70–90%, merah ≥90%), Remaining, dan Budget reset dalam WIB + "(in Xd Xh)" / "(telah lewat)".' },
  { t: 'Spend logs', d: 'Log per request, 10 baris/halaman (Prev/Next): No., Time, Model, Tokens, Spend, Duration, Call type, Request ID. Tokens = "total (p prompt / c completion)". Log hanya milik key pemanggil.' },
  { t: 'Banner error', d: 'Bila AIGateway tidak terjangkau, satu banner generik muncul di atas tab; detail teknis (HTTP/host) tidak ditampilkan di UI.' },
  { t: 'Download/Upload CSV', d: 'Tombol di bagian Pricing hanya muncul untuk key alias "pricing manager" — divalidasi server-side (hash alias), bukan dari browser.' },
]

const pricingRows: DefRow[] = [
  { t: 'No.', d: 'Nomor urut baris.' },
  { t: 'Model', d: 'Nama model; bertanda "default fallback" bila memakai harga default.' },
  { t: 'Sessions', d: 'Berapa session memakai model ini.' },
  { t: 'Input', d: 'Harga per 1 juta token input (USD).' },
  { t: 'Output', d: 'Harga per 1 juta token output (termasuk reasoning).' },
  { t: 'Cache read / write', d: 'Harga per 1 juta token yang dibaca / ditulis ke cache.' },
]

const otherRows: DefRow[] = [
  { t: 'Priced vs fallback', d: 'Priced = model punya harga eksplisit; fallback = pakai harga default.' },
  { t: 'Cost_source', d: 'harness = ongkos dari harness (menang); estimated = hitung lokal.' },
  { t: 'Throughput tok/s', d: 'Token non-cache dibagi total active seconds; tampil saat active time ≠ 0.' },
  { t: 'AIGateway', d: 'Proxy LLM di http://10.30.103.19:4000; sumber Actual Cost + daftar Models.' },
  { t: 'Live vs Polling', d: 'Live = update real-time via SSE; Polling = butuh Refresh manual.' },
  { t: 'Export PDF', d: 'Merender Overview menjadi satu halaman A4-landscape; nama file memuat range.' },
  { t: 'Theme', d: 'Tampilan terang/gelap; tombol ikon bulan/matahari di bar atas (icon-only). Pilihan disimpan di browser.' },
]

const faqRows: DefRow[] = [
  { t: 'Active Time > 24 jam padahal baru siang?', d: 'Active Time = total lifetime sesi yang updated_at-nya hari ini; sesi lintas tengah malam dihitung penuh. Bukan jam aktif bersih hari ini.' },
  { t: 'Est. Cost beda dengan Actual Cost?', d: 'Est. = hitung lokal pakai tabel harga sendiri; Actual = dari AIGateway tempat key dipakai.' },
  { t: 'Model bertanda "default fallback"?', d: 'Model belum punya harga sendiri, jadi memakai harga default.' },
  { t: 'Apakah data harness ikut diubah?', d: 'Tidak. Sumber harness dibuka read-only dan tidak pernah ditulis.' },
  { t: 'Kenapa tombol Download/Upload CSV tidak muncul di Pricing?', d: 'Hanya key alias "pricing manager" yang berhak; validasi server-side (hash alias). Key lain tidak melihat tombolnya.' },
  { t: 'Kenapa Model Usage masih "—" / Loading…?', d: 'Card menarik seluruh halaman spend logs untuk agregasi — bisa beberapa detik; bila AIGateway tak terjangkau tile tetap "—".' },
  { t: 'Kenapa judul session terpotong?', d: 'Judul Recent sessions dipotong 33 karakter + …; arahkan kursor ke judul untuk teks penuh.' },
]

export default function InfoModal({ onClose }: { onClose: () => void }) {
  const [version, setVersion] = useState<string | null>(null)

  useEffect(() => {
    let alive = true
    fetch('api/version')
      .then((r) => (r.ok ? r.json() : Promise.reject(new Error(`HTTP ${r.status}`))))
      .then((d: { version?: string }) => {
        if (alive) setVersion(d.version ?? null)
      })
      .catch(() => {
        if (alive) setVersion(null)
      })
    return () => {
      alive = false
    }
  }, [])

  return (
    <div className="modal-overlay" onClick={onClose}>
      <div className="modal info-modal" onClick={(e) => e.stopPropagation()}>
        <div className="info-head">
          <div>
            <h3>Harness Insights — Info &amp; Istilah</h3>
            <p className="muted small">
              Local-first observability untuk AI coding agent (Hermes, OpenCode, Claude Code, DeepSeek).
              Ringkasan fitur, cara pakai, dan kamus istilah.
              {version && <> · Versi <code>{version}</code></>}
            </p>
          </div>
          <button className="btn-small" onClick={onClose}>✕</button>
        </div>

        <div className="info-body">
          <section className="info-section">
            <h4>Apa ini? &amp; Cara mengakses</h4>
            <p className="info-desc">
              Dashboard membaca data dari harness secara <strong>read-only</strong> dan menyajikan
              visibilitas pemakaian AI. Data tidak pernah diubah/ditulis; semua angka bisa dipahami
              lewat kamus di bawah.
            </p>
            <ul className="info-list">
              <li><strong>Akses lokal:</strong> buka <code>http://127.0.0.1:9120/</code> di browser.</li>
              <li><strong>Akses dari perangkat lain</strong> (LAN): jalankan dengan <code>--host &lt;LAN_IP&gt;</code> lalu buka <code>http://&lt;LAN_IP&gt;:9120/</code>.</li>
              <li><strong>Deploy server/Docker:</strong> lihat README → "Deployment (Docker)" — cukup satu URL, tanpa clone.</li>
              <li><strong>Filter:</strong> rentang waktu (Today/7d/30d/All/Custom), Harness, Project, dan Search di bar atas.</li>
            </ul>
          </section>

          <section className="info-section">
            <h4>Cara menginputkan API key</h4>
            <p className="info-desc">
              API key AIGateway diperlukan untuk kartu <strong>Actual Cost</strong> dan tab{' '}
              <strong>Models</strong> (daftar model). Key disimpan di browser (localStorage), dikirim
              ke backend sebagai header <code>Authorization: Bearer</code>, dan{' '}
              <strong>tidak pernah disimpan di server</strong>.
            </p>
            <ol className="info-list">
              <li>Klik kartu <strong>API Key</strong> (tombol 🔑) di baris KPI, atau buka tab <strong>Models</strong> → form <em>API key</em>.</li>
              <li>Masukkan key dengan awalan <code>sk-…</code> dari AIGateway (<code>http://10.30.103.19:4000/v1</code>).</li>
              <li>Klik <strong>Save</strong>. Untuk menghapus/clear, simpan dengan field kosong.</li>
              <li>Bila key salah/tidak valid, kartu Actual Cost menampilkan <code>-</code> + tombol ⓘ (detail error di modal).</li>
            </ol>
          </section>

          <section className="info-section">
            <h4>Konsep dasar</h4>
            <p className="info-desc">Silakan merujuk tabel definisi berikut untuk seluruh istilah di dashboard.</p>
            <DefTable rows={conceptRows} />
          </section>

          <section className="info-section">
            <h4>Token — lima komponen</h4>
            <DefTable rows={tokenRows} />
          </section>

          <section className="info-section">
            <h4>Kartu KPI Overview</h4>
            <DefTable rows={kpiRows} />
          </section>

          <section className="info-section">
            <h4>Panel ranking &amp; section</h4>
            <DefTable rows={panelRows} />
            <p className="info-desc">
              <strong>Recent sessions</strong> = kartu 6 sesi terbaru (badge harness, judul — dipotong
              33 karakter + …, hover untuk judul penuh — preview,
              turns/steps, token, ongkos, tool/command, model).{' '}
              <strong>Harness &amp; Paths</strong> = lokasi file sumber tiap harness (read-only) + pemakaiannya
              dalam rentang; harness yang tidak tersedia tampil "not found" tanpa menggagalkan dashboard.
            </p>
          </section>

          <section className="info-section">
            <h4>Tab Models — card &amp; health check</h4>
            <p className="info-desc">
              Setelah API key disimpan, tab Models menampilkan baris 3 card
              (<strong>Models</strong> | <strong>Model Usage</strong> | <strong>Key info</strong>) diikuti{' '}
              <strong>Spend logs</strong> dan bagian <strong>Pricing</strong>. Bila AIGateway tidak
              terjangkau, satu banner generik muncul di atas tab — detail teknis tidak ditampilkan di UI.
            </p>
            <DefTable rows={modelsTabRows} />
          </section>

          <section className="info-section">
            <h4>Tab Models &amp; Pricing — tabel harga</h4>
            <DefTable rows={pricingRows} />
            <p className="info-desc">
              Harga bawaan dari <code>docs/pricing - pricing.csv</code>; <code>pricing.json</code> menimpanya.
              Model tak dikenal memakai baris <code>default</code>. Rumus ongkos per 1 juta token (USD):
              input×in + output×out + reasoning×out + cache_read×cr + cache_write×cw, ÷ 1.000.000.
            </p>
          </section>

          <section className="info-section">
            <h4>Istilah kunci lain</h4>
            <DefTable rows={otherRows} />
          </section>

          <section className="info-section">
            <h4>FAQ singkat</h4>
            <DefTable rows={faqRows} />
          </section>
        </div>

        <div className="info-foot">
          <span className="muted small">Dok. lengkap: <code>docs/istilah-dan-definisi.md</code> · manual: <code>docs/user-manual.md</code></span>
        </div>
      </div>
    </div>
  )
}
