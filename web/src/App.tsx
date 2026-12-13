import { useEffect, useMemo, useRef, useState } from 'react'
import { Session, HARNESS_LABEL, fmtInt, fmtTokens, fmtCost, fmtPrice, fmtPct, fmtDate, rangeQuery, rangeLabel, relTime } from './format'
import OverviewV2 from './OverviewV2'
import SessionCard from './SessionCard'

type Overview = {
  kpis: {
    sessions: number
    archived_sessions: number
    input_tokens: number
    output_tokens: number
    reasoning_tokens: number
    cache_read_tokens: number
    cache_write_tokens: number
    total_tokens: number
    est_cost_usd: number
    cost_source: string
    cache_hit_pct: number
    cache_hit_available: boolean
    cache_hit_formula: string
    tool_calls: number
    commands: number
    active_minutes: number
    throughput_tps: number
    throughput_available: boolean
  }
  token_stats: {
    input_tokens: number
    output_tokens: number
    reasoning_tokens: number
    cache_read_tokens: number
    cache_write_tokens: number
    total_tokens: number
    tool_calls: number
  }
  by_harness: { harness: string; sessions: number; tokens: number; cost_usd: number }[]
  by_project: { project: string; sessions: number; tokens: number; cost_usd: number }[]
  daily: { date: string; sessions: number; tokens: number; cost: number; tool_calls: number; commands: number }[]
  heatmap: { date: string; sessions: number; tokens: number; level: number }[]
  top_tools: { name: string; count: number }[]
  top_commands: { name: string; count: number }[]
  recent_sessions: Session[]
}

type Adapter = {
  name: string
  label: string
  enabled: boolean
  found: boolean
  path?: string
  last_sync: number
  last_error?: string
  sessions: number
  events: number
  files: number
  detail?: string
}

type Price = {
  input_per_mtok: number
  output_per_mtok: number
  cache_read_per_mtok: number
  cache_write_per_mtok: number
}

type PriceRow = Price & { model: string }

type PricingTableRow = {
  model: string
  input_per_mtok: number
  output_per_mtok: number
  cache_read_per_mtok: number
  cache_write_per_mtok: number
  sessions: number
  tokens: number
  priced: boolean
  source: string
}

type PricingTable = {
  default: PriceRow
  models: PriceRow[]
  used: UsedModel[]
  table: PricingTableRow[]
}

type UsedModel = {
  model: string
  sessions: number
  tokens: number
  cost_usd: number
  priced: boolean
  source: string
}

const shortDate = (iso: string) => iso.slice(5)

type Theme = 'light' | 'dark'

const pad2 = (n: number) => String(n).padStart(2, '0')

function rangePart(range: string, from: string, to: string): string {
  if (range === 'custom') return from && to ? `custom_${from}_${to}` : 'custom'
  if (range === '7d') return '7-days'
  if (range === '30d') return '30-days'
  return range
}

function timestampStamp(d = new Date()): string {
  return `${d.getFullYear()}${pad2(d.getMonth() + 1)}${pad2(d.getDate())}-${pad2(d.getHours())}${pad2(d.getMinutes())}${pad2(d.getSeconds())}`
}

function Bar({ label, value, total, color }: { label: string; value: number; total: number; color: string }) {
  const pct = total > 0 ? Math.max(1, (value / total) * 100) : 0
  return (
    <div className="bar-row">
      <div className="bar-head">
        <span>{label}</span>
        <span>
          {fmtTokens(value)} · {fmtPct(value / total)}
        </span>
      </div>
      <div className="bar-track">
        <div className="bar-fill" style={{ width: `${pct}%`, background: color }} />
      </div>
    </div>
  )
}

function List({ title, rows }: { title: string; rows: { name: string; count: number }[] }) {
  return (
    <div className="panel">
      <h2>{title}</h2>
      {rows.length === 0 ? (
        <p className="muted">No data in this range.</p>
      ) : (
        <ul className="rank-list">
          {rows.map((r) => (
            <li key={r.name}>
              <span>{r.name}</span>
              <strong>{r.count}</strong>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

function PricingView({ table, loading, error, onRetry, uploading, onUploadFile }: {
  table: PricingTable | null
  loading: boolean
  error: string
  onRetry: () => void
  uploading: boolean
  onUploadFile: (file: File) => void
}) {
  if (error) {
    return (
      <section className="panel">
        <div className="panel-head">
          <h2>Pricing</h2>
        </div>
        <div className="error-banner">
          Could not load pricing: {error}
          <button className="btn-small" onClick={onRetry}>Retry</button>
        </div>
      </section>
    )
  }
  if (loading || !table) return <div className="loading">Loading pricing…</div>

  return (
    <>
      <section className="panel pricing-panel">
        <div className="panel-head">
          <h2>Pricing</h2>
          <span className="muted">USD per 1,000,000 tokens · default table + 5 most used</span>
        </div>
        <div className="pricing-actions">
          <a className="btn-small" href="api/pricing.csv" download>Download CSV</a>
          <label className="btn-small upload-button">
            Upload CSV
            <input
              type="file"
              accept=".csv,text/csv"
              disabled={uploading}
              onChange={(e) => {
                const file = e.target.files?.[0]
                e.currentTarget.value = ''
                if (file) onUploadFile(file)
              }}
            />
          </label>
          {uploading && <span className="muted small">Uploading…</span>}
        </div>
        <div className="table-wrap">
          <table className="pricing-table">
            <thead>
              <tr>
                <th>Model</th>
                <th className="num">Sessions</th>
                <th className="num">Input</th>
                <th className="num">Output</th>
                <th className="num">Cache read</th>
                <th className="num">Cache write</th>
              </tr>
            </thead>
            <tbody>
              {table.table.map((r) => (
                <tr key={r.model} className={r.priced ? '' : 'fallback'}>
                  <td>
                    <code>{r.model}</code>
                    {!r.priced && <span className="tiny"> default fallback</span>}
                  </td>
                  <td className="num">{r.sessions > 0 ? fmtInt(r.sessions) : '—'}</td>
                  <td className="num">{fmtPrice(r.input_per_mtok)}</td>
                  <td className="num">{fmtPrice(r.output_per_mtok)}</td>
                  <td className="num">{fmtPrice(r.cache_read_per_mtok)}</td>
                  <td className="num">{fmtPrice(r.cache_write_per_mtok)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        <p className="muted small pricing-hint">
          The table shows the default pricing from <code>docs/pricing - pricing.csv</code> merged
          with the five most-used session models (matched by name; default-table rates win).
          Download CSV still exports the full effective table, including every model used in
          sessions. Upload merges rows: it adds or updates models and leaves unlisted models
          unchanged. Estimated sessions are recalculated with the new rates; harness-provided
          costs are kept.
        </p>
      </section>

      <section className="grid two">
        <div className="panel">
          <div className="panel-head">
            <h2>Formula</h2>
          </div>
          <p className="mono small">
            cost = (input×in_price + output×out_price + reasoning×out_price + cache_read×cache_read_price +
            cache_write×cache_write_price) / 1,000,000
          </p>
        </div>
        <div className="panel">
          <div className="panel-head">
            <h2>Notes</h2>
          </div>
          <ul className="notes-list">
            <li>Reasoning tokens are billed as output.</li>
            <li>Cache read and cache write have separate rates.</li>
            <li>Harness-provided cost wins; this table is used for <code>estimated</code> costs.</li>
            <li>Unknown models use the <code>default</code> row.</li>
            <li>Uploads rewrite <code>pricing.json</code> and recalculate local estimates; manual edits still require a restart.</li>
          </ul>
        </div>
      </section>

      <footer className="footer">
        <p>
          Prices are effective rates from the local pricing table. Harness databases are opened read-only and are never modified.
        </p>
      </footer>
    </>
  )
}

export default function App() {
  const [overview, setOverview] = useState<Overview | null>(null)
  const [sessions, setSessions] = useState<Session[]>([])
  const [total, setTotal] = useState(0)
  const [adapters, setAdapters] = useState<Adapter[]>([])
  const [range, setRange] = useState('today')
  const [from, setFrom] = useState('')
  const [to, setTo] = useState('')
  const [harness, setHarness] = useState('all')
  const [project, setProject] = useState('all')
  const [q, setQ] = useState('')
  const [sort, setSort] = useState('updated_at')
  const [offset, setOffset] = useState(0)
  const [tick, setTick] = useState(0)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [live, setLive] = useState(false)
  const [view, setView] = useState<'overview' | 'overview-v2' | 'pricing'>('overview')
  const [pricing, setPricing] = useState<PricingTable | null>(null)
  const [pricingLoading, setPricingLoading] = useState(false)
  const [pricingError, setPricingError] = useState('')
  const [pricingRetry, setPricingRetry] = useState(0)
  const [pricingMsg, setPricingMsg] = useState<{ kind: 'ok' | 'error'; text: string } | null>(null)
  const [pricingUploading, setPricingUploading] = useState(false)
  const [theme, setTheme] = useState<Theme>(() => {
    const saved = localStorage.getItem('aci-theme')
    if (saved === 'light' || saved === 'dark') return saved
    return window.matchMedia('(prefers-color-scheme: light)').matches ? 'light' : 'dark'
  })
  const [exporting, setExporting] = useState(false)
  const [exportError, setExportError] = useState('')
  const overviewRef = useRef<HTMLDivElement>(null)
  const overviewV2Ref = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (range === 'custom') {
      const end = new Date()
      const start = new Date(end)
      start.setDate(start.getDate() - 7)
      setFrom(start.toISOString().slice(0, 10))
      setTo(end.toISOString().slice(0, 10))
    }
  }, [range])

  useEffect(() => {
    document.documentElement.dataset.theme = theme
    localStorage.setItem('aci-theme', theme)
  }, [theme])

  useEffect(() => {
    const controller = new AbortController()
    setLoading(true)
    const base = rangeQuery(range, from, to, harness, project)
    if (q) base.set('q', q)

    const qs = base.toString()
    Promise.all([
      fetch('api/overview?' + qs, { signal: controller.signal }).then((r) => {
        if (!r.ok) throw new Error(`overview: HTTP ${r.status}`)
        return r.json() as Promise<Overview>
      }),
      fetch(
        'api/sessions?' + base + '&limit=50&offset=' + offset + '&sort=' + encodeURIComponent(sort),
        { signal: controller.signal },
      ).then((r) => {
        if (!r.ok) throw new Error(`sessions: HTTP ${r.status}`)
        return r.json() as Promise<{ items: Session[]; total: number }>
      }),
      fetch('api/adapters/status', { signal: controller.signal }).then((r) => {
        if (!r.ok) throw new Error(`adapters: HTTP ${r.status}`)
        return r.json() as Promise<{ adapters: Adapter[] }>
      }),
    ])
      .then(([o, s, a]) => {
        setOverview(o)
        setSessions(s.items)
        setTotal(s.total)
        setAdapters(a.adapters)
        setError('')
        setLoading(false)
      })
      .catch((err: Error) => {
        if (err.name !== 'AbortError') {
          setError(err.message)
          setLoading(false)
        }
      })

    return () => controller.abort()
  }, [range, from, to, harness, project, q, sort, offset, tick])

  useEffect(() => {
    const es = new EventSource('api/events')
    es.onopen = () => setLive(true)
    es.onmessage = () => setTick((t) => t + 1)
    es.onerror = () => setLive(false)
    return () => es.close()
  }, [])

  useEffect(() => {
    if (view !== 'pricing' || pricing) return
    const controller = new AbortController()
    setPricingLoading(true)
    fetch('api/pricing', { signal: controller.signal })
      .then((r) => {
        if (!r.ok) throw new Error(`pricing: HTTP ${r.status}`)
        return r.json() as Promise<PricingTable>
      })
      .then((p) => {
        setPricing(p)
        setPricingError('')
      })
      .catch((err: Error) => {
        if (err.name !== 'AbortError') setPricingError(err.message)
      })
      .finally(() => {
        if (!controller.signal.aborted) setPricingLoading(false)
      })
    return () => controller.abort()
  }, [view, pricing, pricingRetry])

  async function uploadPricingFile(file: File) {
    if (file.size > 1024 * 1024) {
      setPricingMsg({ kind: 'error', text: 'File too large (max 1 MB).' })
      return
    }
    setPricingUploading(true)
    setPricingMsg(null)
    try {
      const res = await fetch('api/pricing', {
        method: 'POST',
        headers: { 'Content-Type': 'text/csv' },
        body: file,
      })
      const data = (await res.json().catch(() => null)) as any
      if (!res.ok) throw new Error(data?.error || `pricing upload: HTTP ${res.status}`)
      const bits: string[] = []
      if ((data?.added ?? 0) > 0) bits.push(`added ${data.added}`)
      if ((data?.updated ?? 0) > 0) bits.push(`updated ${data.updated}`)
      if (data?.default_changed) bits.push('default updated')
      setPricingMsg({
        kind: 'ok',
        text: `Prices saved${bits.length ? ` (${bits.join(', ')})` : ''}. Recalculated ${data?.recalculated ?? 0} estimated session(s).${data?.recalc_error ? ` Warning: ${data.recalc_error}` : ''}`,
      })
      setPricing(null)
    } catch (err) {
      setPricingMsg({ kind: 'error', text: `Upload failed: ${(err as Error).message}` })
    } finally {
      setPricingUploading(false)
    }
  }

  const projectOptions = useMemo(
    () => Array.from(new Set((overview?.by_project ?? []).map((p) => p.project))).sort(),
    [overview],
  )

  const change = (setter: (v: string) => void, value: string) => {
    setter(value)
    setOffset(0)
  }

  const toggleTheme = () => setTheme((t) => (t === 'dark' ? 'light' : 'dark'))

  async function exportOverviewPdf() {
    const element = overviewRef.current
    if (!element || exporting) return
    setExporting(true)
    setExportError('')
    const previousTheme = document.documentElement.dataset.theme
    // Produce a print-friendly light PDF even when the dashboard is dark.
    document.documentElement.dataset.theme = 'light'
    // Give the browser one frame/paint to apply the light palette before
    // snapshotting. A timeout keeps exports working in background tabs, where
    // requestAnimationFrame may not fire.
    await new Promise((resolve) => setTimeout(resolve, 150))
    try {
      const [{ default: jsPDF }, { default: html2canvas }] = await Promise.all([
        import('jspdf'),
        import('html2canvas'),
      ])
      const canvas = await html2canvas(element, {
        scale: 2,
        useCORS: true,
        backgroundColor: '#ffffff',
        logging: false,
      })
      const pdf = new jsPDF({ orientation: 'landscape', unit: 'mm', format: 'a4', compress: true })
      const margin = 12
      const headerHeight = 24
      const footerHeight = 10
      const pageWidth = pdf.internal.pageSize.getWidth()
      const pageHeight = pdf.internal.pageSize.getHeight()
      const contentWidth = pageWidth - margin * 2
      const contentHeight = pageHeight - margin * 2 - headerHeight - footerHeight
      const imgWidth = contentWidth
      const imgHeight = canvas.height * (imgWidth / canvas.width)
      const pxPerMm = canvas.width / imgWidth
      const filters: string[] = []
      if (harness !== 'all') filters.push(`harness: ${harness}`)
      if (project !== 'all') filters.push(`project: ${project}`)
      if (q) filters.push(`query: ${q}`)

      pdf.setFillColor(255, 255, 255)
      pdf.rect(0, 0, pageWidth, pageHeight, 'F')
      pdf.setTextColor(15, 23, 42)
      pdf.setFontSize(18)
      pdf.text('Agent Context Insights — Overview', margin, 16)
      pdf.setFontSize(9)
      pdf.setTextColor(71, 85, 105)
      const filterText = filters.length ? ` · Filters: ${filters.join(' · ')}` : ''
      pdf.text(
        `Range: ${rangeLabel(range, from, to)}${filterText} · Generated: ${new Date().toLocaleString()}`,
        margin,
        21,
      )

      let offsetMm = 0
      let remaining = imgHeight
      let page = 0
      while (remaining > 0) {
        if (page > 0) pdf.addPage()
        const sliceHeight = Math.min(contentHeight, remaining)
        const sourceY = Math.floor(offsetMm * pxPerMm)
        const sourceHeight = Math.max(1, Math.ceil(sliceHeight * pxPerMm))
        const slice = document.createElement('canvas')
        slice.width = canvas.width
        slice.height = sourceHeight
        const ctx = slice.getContext('2d')
        if (!ctx) throw new Error('Could not read the rendered overview')
        ctx.drawImage(canvas, 0, sourceY, canvas.width, sourceHeight, 0, 0, canvas.width, sourceHeight)
        pdf.addImage(slice.toDataURL('image/jpeg', 0.95), 'JPEG', margin, headerHeight, imgWidth, sliceHeight)
        pdf.setFontSize(8)
        pdf.setTextColor(100, 116, 139)
        pdf.text(`Page ${page + 1}`, pageWidth - margin - 20, pageHeight - 6)
        page += 1
        offsetMm += sliceHeight
        remaining -= sliceHeight
      }

      pdf.save(
        `agent-context-insights-overview_${rangePart(range, from, to)}_${timestampStamp()}.pdf`,
      )
    } catch (err) {
      setExportError(err instanceof Error ? err.message : 'Could not create the PDF')
    } finally {
      document.documentElement.dataset.theme = previousTheme || theme
      setExporting(false)
    }
  }

  // Export Overview v2 as a single A4-landscape page: the whole dashboard is
  // captured once and scaled (contain, centered) to fit one page.
  async function exportOverviewV2Pdf() {
    const element = overviewV2Ref.current
    if (!element || exporting) return
    setExporting(true)
    setExportError('')
    const previousTheme = document.documentElement.dataset.theme
    // Produce a print-friendly light PDF even when the dashboard is dark.
    document.documentElement.dataset.theme = 'light'
    await new Promise((resolve) => setTimeout(resolve, 150))
    try {
      const [{ default: jsPDF }, { default: html2canvas }] = await Promise.all([
        import('jspdf'),
        import('html2canvas'),
      ])
      const canvas = await html2canvas(element, {
        scale: 2,
        useCORS: true,
        backgroundColor: '#ffffff',
        logging: false,
      })
      const pdf = new jsPDF({ orientation: 'landscape', unit: 'mm', format: 'a4', compress: true })
      const margin = 10
      const headerHeight = 20
      const pageWidth = pdf.internal.pageSize.getWidth()
      const pageHeight = pdf.internal.pageSize.getHeight()
      const contentWidth = pageWidth - margin * 2
      const contentHeight = pageHeight - margin * 2 - headerHeight

      pdf.setFillColor(255, 255, 255)
      pdf.rect(0, 0, pageWidth, pageHeight, 'F')

      // Image placement first: the header text aligns to the dashboard's left
      // edge (same x), so title and content read as one block. When the image
      // spans the full content width this equals the page margin.
      const drawWidth = contentWidth
      const drawHeight = canvas.height * (drawWidth / canvas.width)
      const fit = Math.min(1, contentHeight / drawHeight)
      const imgWidth = drawWidth * fit
      const imgHeight = drawHeight * fit
      const imgX = margin + (contentWidth - imgWidth) / 2
      const imgY = headerHeight + (contentHeight - imgHeight) / 2

      pdf.setTextColor(15, 23, 42)
      pdf.setFontSize(16)
      pdf.text('Agent Context Insights — Overview v2', imgX, 14)
      pdf.setFontSize(9)
      pdf.setTextColor(71, 85, 105)
      const filters: string[] = []
      if (harness !== 'all') filters.push(`harness: ${harness}`)
      if (project !== 'all') filters.push(`project: ${project}`)
      if (q) filters.push(`query: ${q}`)
      const filterText = filters.length ? ` · Filters: ${filters.join(' · ')}` : ''
      pdf.text(
        `Range: ${rangeLabel(range, from, to)}${filterText} · Generated: ${new Date().toLocaleString()}`,
        imgX,
        19,
      )

      pdf.addImage(
        canvas.toDataURL('image/jpeg', 0.95),
        'JPEG',
        imgX,
        imgY,
        imgWidth,
        imgHeight,
      )

      pdf.save(
        `agent-context-insights-overview-v2_${rangePart(range, from, to)}_${timestampStamp()}.pdf`,
      )
    } catch (err) {
      setExportError(err instanceof Error ? err.message : 'Could not create the PDF')
    } finally {
      document.documentElement.dataset.theme = previousTheme || theme
      setExporting(false)
    }
  }

  const k = overview?.kpis
  const ts = overview?.token_stats
  const tokenTotal = ts
    ? ts.input_tokens + ts.output_tokens + ts.reasoning_tokens + ts.cache_read_tokens + ts.cache_write_tokens
    : 0
  const byHarness = overview?.by_harness ?? []
  const byProject = overview?.by_project ?? []

  return (
    <div className="app">
      <header className="topbar">
        <div>
          <h1>Agent Context Insights</h1>
          <p>Local, read-only visibility across Hermes, OpenCode and Claude Code.</p>
        </div>
        <div className="topbar-right">
          <div className="view-switch" role="group" aria-label="View">
            <button className={view === 'overview' ? 'active' : ''} onClick={() => setView('overview')}>Overview</button>
            <button className={view === 'overview-v2' ? 'active' : ''} onClick={() => setView('overview-v2')}>Overview v2</button>
            <button className={view === 'pricing' ? 'active' : ''} onClick={() => setView('pricing')}>Pricing</button>
          </div>
          <span className={`live-pill ${live ? 'on' : ''}`}>{live ? 'Live' : 'Polling'}</span>
          {view === 'overview' && (
            <button
              className="btn-small export-button"
              onClick={exportOverviewPdf}
              disabled={exporting || loading || !overview}
            >
              {exporting ? 'Preparing PDF…' : 'Export PDF'}
            </button>
          )}
          {view === 'overview-v2' && (
            <button
              className="btn-small export-button"
              onClick={exportOverviewV2Pdf}
              disabled={exporting}
            >
              {exporting ? 'Preparing PDF…' : 'Export PDF'}
            </button>
          )}
          <button
            className="theme-toggle"
            onClick={toggleTheme}
            aria-label={theme === 'dark' ? 'Switch to light mode' : 'Switch to dark mode'}
            title={theme === 'dark' ? 'Switch to light mode' : 'Switch to dark mode'}
          >
            {theme === 'dark' ? '☀ Light' : '☾ Dark'}
          </button>
          <button onClick={() => setTick((t) => t + 1)}>Refresh</button>
        </div>
      </header>

      {error && <div className="error-banner">Could not load data: {error}</div>}
      {pricingMsg && <div className={`pricing-msg ${pricingMsg.kind}`}>{pricingMsg.text}</div>}
      {exportError && <div className="error-banner">PDF export failed: {exportError}</div>}

      {view !== 'pricing' && (
        <section className="filters">
        <div className="range-group" role="group" aria-label="Time range">
          {[
            ['today', 'Today'],
            ['7d', '7 days'],
            ['30d', '30 days'],
            ['all', 'All'],
            ['custom', 'Custom'],
          ].map(([value, label]) => (
            <button
              key={value}
              className={range === value ? 'chip active' : 'chip'}
              onClick={() => change(setRange, value)}
            >
              {label}
            </button>
          ))}
        </div>
        {range === 'custom' && (
          <div className="date-range">
            <input type="date" value={from} onChange={(e) => change(setFrom, e.target.value)} />
            <span>→</span>
            <input type="date" value={to} onChange={(e) => change(setTo, e.target.value)} />
          </div>
        )}
        <label className="field">
          Harness
          <select value={harness} onChange={(e) => change(setHarness, e.target.value)}>
            <option value="all">All</option>
            <option value="hermes">Hermes</option>
            <option value="opencode">OpenCode</option>
            <option value="claude-code">Claude Code</option>
          </select>
        </label>
        <label className="field">
          Project
          <select value={project} onChange={(e) => change(setProject, e.target.value)}>
            <option value="all">All projects</option>
            {projectOptions.map((p) => (
              <option key={p} value={p}>
                {p}
              </option>
            ))}
          </select>
        </label>
        <label className="field search">
          Search
          <input
            type="search"
            placeholder="title, project, model…"
            value={q}
            onChange={(e) => change(setQ, e.target.value)}
          />
        </label>
        {view !== 'overview-v2' && (
          <label className="field">
            Sort
            <select value={sort} onChange={(e) => change(setSort, e.target.value)}>
              <option value="updated_at">Last updated</option>
              <option value="started_at">Started</option>
              <option value="total_tokens">Tokens</option>
              <option value="title">Title</option>
            </select>
          </label>
        )}
      </section>
      )}

      {view === 'pricing' ? (
        <PricingView
          table={pricing}
          loading={pricingLoading}
          error={pricingError}
          onRetry={() => setPricingRetry((n) => n + 1)}
          uploading={pricingUploading}
          onUploadFile={uploadPricingFile}
        />
      ) : view === 'overview-v2' ? (
        <OverviewV2
          range={range}
          from={from}
          to={to}
          harness={harness}
          project={project}
          tick={tick}
          adapters={adapters}
          exportRef={overviewV2Ref}
        />
      ) : (
        <>
          {loading && !overview && <div className="loading">Loading…</div>}
          {k && (
            <div ref={overviewRef}>
          <section className="kpi-grid">
            <div className="kpi">
              <span className="kpi-label">Sessions</span>
              <strong>{fmtInt(k.sessions)}</strong>
              <span className="kpi-sub">
                {k.archived_sessions > 0 ? `${fmtInt(k.archived_sessions)} archived` : 'no archived sessions'}
              </span>
            </div>
            <div className="kpi">
              <span className="kpi-label">Tokens used</span>
              <strong>{fmtTokens(k.total_tokens)}</strong>
              <span className="kpi-sub">
                {fmtTokens(k.input_tokens)} in · {fmtTokens(k.output_tokens)} out
              </span>
            </div>
            <div className="kpi">
              <span className="kpi-label">Est. cost</span>
              <strong>{fmtCost(k.est_cost_usd)}</strong>
              <span className="kpi-sub">
                source: <code>{k.cost_source}</code>
              </span>
            </div>
            <div className="kpi">
              <span className="kpi-label">Cache hit</span>
              <strong>{k.cache_hit_available ? fmtPct(k.cache_hit_pct) : 'n/a'}</strong>
              <span className="kpi-sub" title={k.cache_hit_formula}>
                {k.cache_hit_formula}
              </span>
            </div>
            <div className="kpi">
              <span className="kpi-label">Tool calls</span>
              <strong>{fmtInt(k.tool_calls)}</strong>
              <span className="kpi-sub">{fmtInt(k.commands)} shell commands</span>
            </div>
            <div className="kpi">
              <span className="kpi-label">Active time</span>
              <strong>{k.active_minutes.toFixed(1)}m</strong>
              <span className="kpi-sub">
                {k.throughput_available ? `${Math.round(k.throughput_tps).toLocaleString('en-US')} tok/s` : 'throughput unavailable'}
              </span>
            </div>
          </section>

          <section className="grid two">
            <div className="panel">
              <div className="panel-head">
                <h2>Daily tokens</h2>
                <span className="muted">{overview.daily.length} days</span>
              </div>
              {overview.daily.length === 0 ? (
                <p className="muted">No activity in this range.</p>
              ) : (
                <div className="chart">
                  {overview.daily.map((d) => (
                    <div
                      className="bar-col"
                      key={d.date}
                      title={`${d.date}: ${fmtTokens(d.tokens)} tokens, ${fmtCost(d.cost)}`}
                    >
                      <div className="bar-track">
                        <div
                          className="bar"
                          style={{
                            height: `${Math.max(2, (d.tokens / Math.max(1, ...overview.daily.map((x) => x.tokens))) * 100)}%`,
                          }}
                        />
                      </div>
                      <span className="bar-label">{shortDate(d.date)}</span>
                    </div>
                  ))}
                </div>
              )}
            </div>

            <div className="panel">
              <div className="panel-head">
                <h2>Token composition</h2>
                <span className="muted">{fmtTokens(tokenTotal)} total</span>
              </div>
              {ts && (
                <div className="stack">
                  <Bar label="Input" value={ts.input_tokens} total={tokenTotal} color="#38bdf8" />
                  <Bar label="Output" value={ts.output_tokens} total={tokenTotal} color="#a78bfa" />
                  <Bar label="Reasoning" value={ts.reasoning_tokens} total={tokenTotal} color="#f472b6" />
                  <Bar label="Cache read" value={ts.cache_read_tokens} total={tokenTotal} color="#34d399" />
                  <Bar label="Cache write" value={ts.cache_write_tokens} total={tokenTotal} color="#fbbf24" />
                </div>
              )}
            </div>
          </section>

          <section className="grid two">
            <div className="panel">
              <div className="panel-head">
                <h2>By harness</h2>
              </div>
              <ul className="split-list">
                {byHarness.map((h) => (
                  <li key={h.harness}>
                    <span>{HARNESS_LABEL[h.harness] ?? h.harness}</span>
                    <span>
                      {fmtInt(h.sessions)} sessions · {fmtTokens(h.tokens)} tok · {fmtCost(h.cost_usd)}
                    </span>
                  </li>
                ))}
                {byHarness.length === 0 && <li className="muted">No data.</li>}
              </ul>
            </div>
            <div className="panel">
              <div className="panel-head">
                <h2>By project</h2>
              </div>
              <ul className="split-list">
                {byProject.map((p) => (
                  <li key={p.project}>
                    <span>{p.project || '(no project)'}</span>
                    <span>
                      {fmtInt(p.sessions)} sessions · {fmtTokens(p.tokens)} tok · {fmtCost(p.cost_usd)}
                    </span>
                  </li>
                ))}
                {byProject.length === 0 && <li className="muted">No data.</li>}
              </ul>
            </div>
          </section>

          <section className="grid two">
            <List title="Top tools" rows={overview.top_tools ?? []} />
            <List title="Top commands" rows={overview.top_commands ?? []} />
          </section>

          <section className="panel">
            <div className="panel-head">
              <h2>Activity heatmap</h2>
              <span className="muted">last 365 days · sessions per day</span>
            </div>
            <div className="heatmap">
              {overview.heatmap.map((d) => (
                <span
                  key={d.date}
                  className={`heat level-${d.level}`}
                  title={`${d.date}: ${d.sessions} sessions, ${fmtTokens(d.tokens)} tokens`}
                />
              ))}
            </div>
          </section>

          <section className="panel">
            <div className="panel-head">
              <h2>Recent sessions</h2>
              <span className="muted">{overview.recent_sessions.length} shown</span>
            </div>
            <div className="session-grid">
              {overview.recent_sessions.map((s) => (
                <SessionCard key={s.id} s={s} />
              ))}
            </div>
          </section>

          <section className="panel">
            <div className="panel-head">
              <h2>All sessions</h2>
              <span className="muted">
                {fmtInt(total)} total · showing {fmtInt(offset + 1)}–{fmtInt(offset + sessions.length)}
              </span>
            </div>
            <div className="table-wrap">
              <table>
                <thead>
                  <tr>
                    <th>Session</th>
                    <th>Harness</th>
                    <th>Project</th>
                    <th>Updated</th>
                    <th className="num">Turns / steps</th>
                    <th className="num">Tokens</th>
                    <th className="num">Cost</th>
                    <th className="num">Tools / cmds</th>
                  </tr>
                </thead>
                <tbody>
                  {sessions.map((s) => (
                    <tr key={s.id}>
                      <td>
                        <strong>{s.title || s.external_session_id}</strong>
                        <span className="cell-preview">{s.last_message_preview || '—'}</span>
                      </td>
                      <td>
                        <span className={`badge ${s.harness}`}>{HARNESS_LABEL[s.harness] ?? s.harness}</span>
                      </td>
                      <td>{s.project_name || '—'}</td>
                      <td>{fmtDate(s.updated_at)}</td>
                      <td className="num">
                        {s.turns_count} / {s.steps_count}
                      </td>
                      <td className="num">{fmtTokens(s.total_tokens)}</td>
                      <td className="num">{fmtCost(s.est_cost_usd)}</td>
                      <td className="num">
                        {s.tool_calls} / {s.commands}
                      </td>
                    </tr>
                  ))}
                  {sessions.length === 0 && (
                    <tr>
                      <td colSpan={8} className="muted">
                        No sessions match this filter.
                      </td>
                    </tr>
                  )}
                </tbody>
              </table>
            </div>
            <div className="pager">
              <button disabled={offset === 0} onClick={() => setOffset(Math.max(0, offset - 50))}>
                Previous
              </button>
              <span>
                Page {Math.floor(offset / 50) + 1} of {Math.max(1, Math.ceil(total / 50))}
              </span>
              <button disabled={offset + sessions.length >= total} onClick={() => setOffset(offset + 50)}>
                Next
              </button>
            </div>
          </section>

          <section className="panel">
            <div className="panel-head">
              <h2>Harness status</h2>
              <span className="muted">read-only sources</span>
            </div>
            <div className="adapter-grid">
              {adapters.map((a) => (
                <article className={`adapter ${a.found ? 'ok' : 'offline'}`} key={a.name}>
                  <div className="adapter-head">
                    <span className={`dot ${a.found ? 'on' : ''}`} />
                    <strong>{a.label}</strong>
                    <span className="spacer" />
                    {a.enabled ? <span className="tiny ok-text">enabled</span> : <span className="tiny">disabled</span>}
                  </div>
                  <p className="mono">{a.found ? a.path || 'path configured' : 'not installed or path not found'}</p>
                  <dl>
                    <div>
                      <dt>Last sync</dt>
                      <dd>{a.last_sync ? fmtDate(a.last_sync) : 'never'}</dd>
                    </div>
                    <div>
                      <dt>Sessions</dt>
                      <dd>{fmtInt(a.sessions)}</dd>
                    </div>
                    <div>
                      <dt>Events</dt>
                      <dd>{fmtInt(a.events)}</dd>
                    </div>
                    <div>
                      <dt>Files</dt>
                      <dd>{fmtInt(a.files)}</dd>
                    </div>
                  </dl>
                  {a.last_error && <p className="error small">{a.last_error}</p>}
                  {a.detail && !a.last_error && <p className="muted small">{a.detail}</p>}
                </article>
              ))}
            </div>
          </section>

          <footer className="footer">
            <p>
              Costs marked <code>estimated</code> are calculated from the local pricing table; harness-provided
              costs take precedence. Harness databases are opened read-only and are never modified.
            </p>
          </footer>
            </div>
          )}
        </>
      )}
    </div>
  )
}