import { useEffect, useState } from 'react'
import { fmtInt, fmtTokens, fmtCost2, fmtPct, fmtDuration, rangeQuery, rangeLabel } from './format'

type Daily = { date: string; sessions: number; tokens: number; cost: number; tool_calls: number; commands: number }
type HeatCell = { date: string; sessions: number; tokens: number; level: number }
type GroupStat = { harness?: string; project?: string; sessions: number; tokens: number; cost_usd: number }
type CountStat = { name: string; count: number }

type OverviewV2Data = {
  version: string
  kpis: {
    sessions: number
    archived_sessions: number
    turns: number
    model_calls: number
    total_tokens: number
    est_cost_usd: number
    priced_sessions: number
    sessions_with_cache: number
    cache_hit_pct: number
    cache_hit_available: boolean
    tool_calls: number
    commands: number
    tool_run_seconds: number
    active_seconds: number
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
  }
  timing_stats: {
    lifetime_seconds: number
    tool_run_seconds: number
    model_seconds: number
    available: boolean
    throughput_tps: number
    note: string
  }
  daily: Daily[]
  heatmap: HeatCell[]
  by_harness: GroupStat[]
  by_project: GroupStat[]
  top_tools: CountStat[]
  top_commands: CountStat[]
  tools_summary: { distinct: number; total: number }
  commands_summary: { distinct: number; total: number }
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
}

const RANGE_CHIPS: [string, string][] = [
  ['today', 'Today'],
  ['7d', '7d'],
  ['30d', '30d'],
  ['all', 'All'],
  ['custom', 'Custom'],
]

// Filter state lives in App.tsx; this view only fetches and renders.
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

  useEffect(() => {
    const controller = new AbortController()
    setLoading(true)
    const qs = rangeQuery(range, from, to, harness, project).toString()
    fetch('api/overview-v2?' + qs, { signal: controller.signal })
      .then((r) => {
        if (!r.ok) throw new Error(`overview-v2: HTTP ${r.status}`)
        return r.json() as Promise<OverviewV2Data>
      })
      .then((d) => {
        setData(d)
        setError('')
      })
      .catch((err: Error) => {
        if (err.name !== 'AbortError') setError(err.message)
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false)
      })
    return () => controller.abort()
  }, [range, from, to, harness, project, tick])

  useEffect(() => {
    if (!showPaths || adapters) return
    fetch('api/adapters/status')
      .then((r) => r.json() as Promise<{ adapters: Adapter[] }>)
      .then((a) => setAdapters(a.adapters))
      .catch(() => setAdapters([]))
  }, [showPaths, adapters])

  const k = data?.kpis

  return (
    <>
      <section className="v2-toolbar">
        <strong className="v2-brand">Context Insights</strong>
        <button
          className={`btn-small ${showPaths ? 'active' : ''}`}
          onClick={() => setShowPaths((v) => !v)}
          aria-pressed={showPaths}
        >
          ⚙ Harness &amp; Paths
        </button>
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

      {error && <div className="error-banner">Could not load overview-v2: {error}</div>}
      {loading && !data && <div className="loading">Loading…</div>}

      {k && (
        <section className="v2-hero">
          <div className="v2-kpis">
            <Kpi label="Sessions" value={fmtInt(k.sessions)} sub={`incl. ${fmtInt(k.archived_sessions)} archived`} />
            <Kpi label="Tokens Used" value={fmtTokens(k.total_tokens)} sub={`Turns ${fmtInt(k.turns)}`} />
            <Kpi
              label="Est. Cost"
              value={fmtCost2(k.est_cost_usd)}
              sub={`${fmtInt(k.priced_sessions)} of ${fmtInt(k.sessions)} priced`}
            />
            <Kpi
              label="Cache Hit"
              value={k.cache_hit_available ? fmtPct(k.cache_hit_pct) : 'n/a'}
              sub={`across ${fmtInt(k.sessions_with_cache)} sessions`}
            />
            <Kpi label="Tool Calls" value={fmtInt(k.tool_calls)} sub={`tool runs ${fmtDuration(k.tool_run_seconds)}`} />
            <Kpi
              label="Active Time"
              value={fmtDuration(k.active_seconds)}
              sub={`${fmtInt(k.model_calls)} model calls`}
            />
          </div>
          <div className="panel v2-chart">
            <div className="panel-head">
              <h2>{rangeLabel(range, from, to)}</h2>
              <span className="muted">Tokens &amp; Est. Cost</span>
            </div>
            <p className="muted">chart placeholder</p>
          </div>
          <div className="panel v2-activity">
            <div className="panel-head">
              <h2>Activity</h2>
              <span className="muted">sessions</span>
            </div>
            <p className="muted">heatmap placeholder</p>
          </div>
        </section>
      )}
    </>
  )
}

function Kpi({ label, value, sub }: { label: string; value: string; sub: string }) {
  return (
    <div className="kpi v2-kpi">
      <span className="kpi-label">{label}</span>
      <strong>{value}</strong>
      <span className="kpi-sub">{sub}</span>
    </div>
  )
}
