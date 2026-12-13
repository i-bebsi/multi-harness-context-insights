import { useEffect, useState } from 'react'
import Donut, { DonutSegment } from './Donut'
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
        <>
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
          <DualChart days={(data?.daily ?? []).slice(-30)} title={rangeLabel(range, from, to)} />
          <div className="panel v2-activity">
            <div className="panel-head">
              <h2>Activity</h2>
              <span className="muted">sessions</span>
            </div>
            <ActivityHeatmap days={data?.heatmap ?? []} />
          </div>
        </section>

        <section className="grid two">
          <DonutCard
            title="Token Stats"
            sub={`${fmtTokens(data?.token_stats.total_tokens ?? 0)} total`}
            format={fmtTokens}
            center={fmtTokens(data?.token_stats.total_tokens ?? 0)}
            segments={[
              { label: 'Input (system·user·ctx)', value: data?.token_stats.input_tokens ?? 0, color: TOKEN_COLORS.input },
              { label: 'Output (answers)', value: data?.token_stats.output_tokens ?? 0, color: TOKEN_COLORS.output },
              { label: 'Reasoning', value: data?.token_stats.reasoning_tokens ?? 0, color: TOKEN_COLORS.reasoning },
              { label: 'Cache read', value: data?.token_stats.cache_read_tokens ?? 0, color: TOKEN_COLORS.cacheRead },
              { label: 'Cache write', value: data?.token_stats.cache_write_tokens ?? 0, color: TOKEN_COLORS.cacheWrite },
            ]}
          />
          <DonutCard
            title="Timing Stats"
            sub="Session lifetime"
            format={fmtDuration}
            center={data?.timing_stats.available ? fmtDuration(data.timing_stats.lifetime_seconds) : 'n/a'}
            subCenter={data?.timing_stats.available ? `${Math.round(data.timing_stats.throughput_tps)} tok/s` : undefined}
            note={data?.timing_stats.note}
            segments={[
              { label: 'Tool runs', value: data?.timing_stats.tool_run_seconds ?? 0, color: TOKEN_COLORS.cacheRead },
              { label: 'Model & other', value: data?.timing_stats.model_seconds ?? 0, color: TOKEN_COLORS.input },
            ]}
          />
        </section>

        <section className="v2-lists">
          <RankList
            title="By Project"
            sub={`${data?.by_project.length ?? 0} proj · ${fmtTokens(k.total_tokens)}`}
            rows={(data?.by_project ?? []).map((p) => ({
              name: p.project || '(no project)',
              count: p.sessions,
              detail: `${fmtTokens(p.tokens)} tok · ${fmtCost2(p.cost_usd)}`,
            }))}
          />
          <RankList
            title="Harnesses"
            sub={`${data?.by_harness.length ?? 0} active`}
            rows={(data?.by_harness ?? []).map((h) => ({
              name: HARNESS_LABEL[h.harness ?? ''] ?? h.harness ?? '',
              count: h.sessions,
              detail: `${fmtTokens(h.tokens)} tok · ${fmtCost2(h.cost_usd)}`,
            }))}
          />
          <RankList
            title="Tool Calls"
            sub={`${data?.tools_summary.distinct ?? 0} tools · ${fmtInt(data?.tools_summary.total ?? 0)}`}
            rows={(data?.top_tools ?? []).map((t) => ({ name: t.name, count: t.count }))}
          />
          <RankList
            title="Command Executions"
            sub={`${data?.commands_summary.distinct ?? 0} programs · ${fmtInt(data?.commands_summary.total ?? 0)}`}
            rows={(data?.top_commands ?? []).map((c) => ({ name: c.name, count: c.count }))}
          />
        </section>
        </>
      )}
    </>
  )
}

function DualChart({ days, title }: { days: Daily[]; title: string }) {
  const maxT = Math.max(1, ...days.map((d) => d.tokens))
  const maxC = Math.max(1e-9, ...days.map((d) => d.cost))
  return (
    <div className="panel v2-chart">
      <div className="panel-head">
        <h2>{title}</h2>
        <span className="muted">Tokens &amp; Est. Cost</span>
      </div>
      {days.length === 0 ? (
        <p className="muted">No activity in this range.</p>
      ) : (
        <>
          <div className="dc-scale">
            <span>{fmtTokens(maxT)}</span>
            <span>{fmtCost2(maxC)}</span>
          </div>
          <div className="dc-plot">
            {days.map((d) => (
              <div
                className="dc-col"
                key={d.date}
                title={`${d.date}: ${fmtTokens(d.tokens)} tok · ${fmtCost2(d.cost)}`}
              >
                <div className="dc-bars">
                  <div className="dc-bar tokens" style={{ height: `${(d.tokens / maxT) * 100}%` }} />
                  <div className="dc-bar cost" style={{ height: `${(d.cost / maxC) * 100}%` }} />
                </div>
                <span className="dc-label">{d.date.slice(5)}</span>
              </div>
            ))}
          </div>
          <div className="dc-legend">
            <span><i className="sw tokens" /> Tokens</span>
            <span><i className="sw cost" /> Est. Cost</span>
          </div>
        </>
      )}
    </div>
  )
}

function ActivityHeatmap({ days }: { days: HeatCell[] }) {
  if (days.length === 0) return <p className="muted">No activity.</p>
  const first = new Date(days[0].date + 'T00:00:00Z')
  const offset = (first.getUTCDay() + 6) % 7 // Monday = 0
  const weeks = Math.ceil((days.length + offset) / 7)
  const months: { text: string; col: number }[] = []
  for (let i = 0; i < days.length; i += 7) {
    const d = new Date(days[i].date + 'T00:00:00Z')
    const prevMonth = i === 0 ? -1 : new Date(days[i - 7].date + 'T00:00:00Z').getUTCMonth()
    if (d.getUTCMonth() !== prevMonth) {
      months.push({ text: d.toLocaleString('en-US', { month: 'short' }), col: Math.floor((i + offset) / 7) + 1 })
    }
  }
  return (
    <div className="hm-wrap">
      <div className="hm-side">
        <span>Mon</span>
        <span>Wed</span>
        <span>Fri</span>
      </div>
      <div className="hm-body">
        <div className="hm-months" style={{ gridTemplateColumns: `repeat(${weeks}, 10px)` }}>
          {months.map((m) => (
            <span key={`${m.text}-${m.col}`} style={{ gridColumn: m.col }}>{m.text}</span>
          ))}
        </div>
        <div className="hm-grid" style={{ gridTemplateColumns: `repeat(${weeks}, 10px)` }}>
          {Array.from({ length: offset }).map((_, i) => (
            <span key={`pad-${i}`} className="hm-cell empty" />
          ))}
          {days.map((d) => (
            <span
              key={d.date}
              className={`hm-cell lv${d.level}`}
              title={`${d.date}: ${fmtInt(d.sessions)} sessions · ${fmtTokens(d.tokens)} tok`}
            />
          ))}
        </div>
      </div>
    </div>
  )
}

const TOKEN_COLORS = {
  input: '#38bdf8',
  output: '#a78bfa',
  reasoning: '#f472b6',
  cacheRead: '#34d399',
  cacheWrite: '#fbbf24',
}

function DonutCard({ title, sub, segments, center, subCenter, format, note }: {
  title: string
  sub: string
  segments: DonutSegment[]
  center: string
  subCenter?: string
  format: (n: number) => string
  note?: string
}) {
  const total = segments.reduce((a, s) => a + Math.max(0, s.value), 0)
  return (
    <div className="panel">
      <div className="panel-head">
        <h2>{title}</h2>
        <span className="muted">{sub}</span>
      </div>
      <div className="donut-row">
        <Donut segments={segments} size={150} thickness={16} center={center} sub={subCenter} />
        <ul className="legend">
          {segments.map((s) => (
            <li key={s.label}>
              <span className="sw" style={{ background: s.color }} />
              <span className="legend-label">{s.label}</span>
              <strong>{total > 0 ? fmtPct(Math.max(0, s.value) / total) : '0%'}</strong>
              <span className="muted">{format(Math.max(0, s.value))}</span>
            </li>
          ))}
        </ul>
      </div>
      {note && <p className="muted small">{note}</p>}
    </div>
  )
}

function RankList({ title, sub, rows }: {
  title: string
  sub: string
  rows: { name: string; count: number; detail?: string }[]
}) {
  const max = Math.max(1, ...rows.map((r) => r.count))
  return (
    <div className="panel">
      <div className="panel-head">
        <h2>{title}</h2>
        <span className="muted">{sub}</span>
      </div>
      {rows.length === 0 ? (
        <p className="muted">No data in this range.</p>
      ) : (
        <ul className="rank-bars">
          {rows.map((r) => (
            <li key={r.name}>
              <div className="rb-top">
                <span className="rb-name">{r.name}</span>
                <strong>{fmtInt(r.count)}</strong>
              </div>
              <div className="rb-track">
                <div className="rb-fill" style={{ width: `${(r.count / max) * 100}%` }} />
              </div>
              {r.detail && <span className="muted small">{r.detail}</span>}
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

const HARNESS_LABEL: Record<string, string> = {
  hermes: 'Hermes',
  opencode: 'OpenCode',
  'claude-code': 'Claude Code',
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
