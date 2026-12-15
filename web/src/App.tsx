import { useEffect, useMemo, useRef, useState } from 'react'
import { Session, fmtInt, fmtPrice, rangeQuery, rangeLabel } from './format'
import OverviewV2 from './OverviewV2'
import ModelsView from './ModelsView'
import InfoModal from './InfoModal'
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

function PricingView({ table, loading, error, onRetry, uploading, onUploadFile, canManagePricing }: {
  table: PricingTable | null
  loading: boolean
  error: string
  onRetry: () => void
  uploading: boolean
  onUploadFile: (file: File) => void
  canManagePricing: boolean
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
        {canManagePricing && (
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
        )}
        <div className="table-wrap">
          <table className="pricing-table">
            <thead>
              <tr>
                <th className="idx">No.</th>
                <th>Model</th>
                <th className="num">Sessions</th>
                <th className="num">Input</th>
                <th className="num">Output</th>
                <th className="num">Cache read</th>
                <th className="num">Cache write</th>
              </tr>
            </thead>
            <tbody>
              {table.table.map((r, i) => (
                <tr key={r.model} className={r.priced ? '' : 'fallback'}>
                  <td className="idx">{i + 1}</td>
                  <td>
                    <code>{r.model}</code>
                    {!r.priced && <span className="tiny"> default fallback</span>}
                  </td>
                  <td className="num">{r.sessions > 0 ? fmtInt(r.sessions) : '—'}</td>
                  <td className="num">{'$' + fmtPrice(r.input_per_mtok)}</td>
                  <td className="num">{'$' + fmtPrice(r.output_per_mtok)}</td>
                  <td className="num">{'$' + fmtPrice(r.cache_read_per_mtok)}</td>
                  <td className="num">{'$' + fmtPrice(r.cache_write_per_mtok)}</td>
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
  const [adapters, setAdapters] = useState<Adapter[]>([])
  const [range, setRange] = useState('today')
  const [from, setFrom] = useState('')
  const [to, setTo] = useState('')
  const [harness, setHarness] = useState('all')
  const [project, setProject] = useState('all')
  const [q, setQ] = useState('')
  const [tick, setTick] = useState(0)
  const [manual, setManual] = useState(0)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [live, setLive] = useState(false)
  const [view, setView] = useState<'overview' | 'models'>('overview')
  const [pricing, setPricing] = useState<PricingTable | null>(null)
  const [pricingLoading, setPricingLoading] = useState(false)
  const [pricingError, setPricingError] = useState('')
  const [pricingRetry, setPricingRetry] = useState(0)
  const [pricingMsg, setPricingMsg] = useState<{ kind: 'ok' | 'error'; text: string } | null>(null)
  const [pricingUploading, setPricingUploading] = useState(false)
  const [canManagePricing, setCanManagePricing] = useState(false)
  const [theme, setTheme] = useState<Theme>(() => {
    const saved = localStorage.getItem('aci-theme')
    if (saved === 'light' || saved === 'dark') return saved
    return window.matchMedia('(prefers-color-scheme: light)').matches ? 'light' : 'dark'
  })
  const [showInfo, setShowInfo] = useState(false)
  const [exporting, setExporting] = useState(false)
  const [exportError, setExportError] = useState('')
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
      fetch('api/adapters/status', { signal: controller.signal }).then((r) => {
        if (!r.ok) throw new Error(`adapters: HTTP ${r.status}`)
        return r.json() as Promise<{ adapters: Adapter[] }>
      }),
    ])
      .then(([o, a]) => {
        setOverview(o)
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
  }, [range, from, to, harness, project, q, tick])

  useEffect(() => {
    const es = new EventSource('api/events')
    es.onopen = () => setLive(true)
    es.onmessage = () => setTick((t) => t + 1)
    es.onerror = () => setLive(false)
    return () => es.close()
  }, [])

  useEffect(() => {
    if (view !== 'models' || pricing) return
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
  }

  const toggleTheme = () => setTheme((t) => (t === 'dark' ? 'light' : 'dark'))

  const resetFilters = () => {
    setRange('today')
    setFrom('')
    setTo('')
    setHarness('all')
    setProject('all')
    setQ('')
  }

  // Export the Overview dashboard as a single A4-landscape page: it is
  // captured once and scaled (contain, centered) to fit one page.
  async function exportOverviewPdf() {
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
      pdf.text('Harness Insights — Overview', imgX, 14)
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
        `agent-context-insights-overview_${rangePart(range, from, to)}_${timestampStamp()}.pdf`,
      )
    } catch (err) {
      setExportError(err instanceof Error ? err.message : 'Could not create the PDF')
    } finally {
      document.documentElement.dataset.theme = previousTheme || theme
      setExporting(false)
    }
  }

  return (
    <div className="app">
      <header className="topbar">
        <div>
          <h1>Harness Insights</h1>
          <p>Local, read-only visibility across harnesses</p>
        </div>
        <div className="topbar-right">
          <div className="view-switch" role="group" aria-label="View">
            <button className={view === 'overview' ? 'active' : ''} onClick={() => setView('overview')}>Overview</button>
            <button className={view === 'models' ? 'active' : ''} onClick={() => setView('models')}>Models</button>
          </div>
          <span className={`live-pill ${live ? 'on' : ''}`}>{live ? 'Live' : 'Polling'}</span>
          {view === 'overview' && (
            <button
              className="btn-small export-button"
              onClick={exportOverviewPdf}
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
          <button
            className="info-toggle"
            onClick={() => setShowInfo(true)}
            aria-label="Info & istilah"
            title="Info aplikasi & istilah"
          >
            ⓘ
          </button>
        </div>
      </header>

      {showInfo && <InfoModal onClose={() => setShowInfo(false)} />}

      {error && <div className="error-banner">Could not load data: {error}</div>}
      {pricingMsg && <div className={`pricing-msg ${pricingMsg.kind}`}>{pricingMsg.text}</div>}
      {exportError && <div className="error-banner">PDF export failed: {exportError}</div>}

      {view === 'overview' && (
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
        <div className="filter-actions">
          <button className="btn-small" onClick={resetFilters}>Reset</button>
          <button className="btn-small" onClick={() => setManual((n) => n + 1)}>Refresh</button>
        </div>
      </section>
      )}

      {view === 'models' ? (
        <>
          <ModelsView onCanManagePricing={setCanManagePricing} />
          <PricingView
            table={pricing}
            loading={pricingLoading}
            error={pricingError}
            onRetry={() => setPricingRetry((n) => n + 1)}
            uploading={pricingUploading}
            onUploadFile={uploadPricingFile}
            canManagePricing={canManagePricing}
          />
        </>
      ) : (
        <OverviewV2
          range={range}
          from={from}
          to={to}
          harness={harness}
          project={project}
          tick={tick}
          manual={manual}
          adapters={adapters}
          exportRef={overviewV2Ref}
        />
      )}
    </div>
  )
}