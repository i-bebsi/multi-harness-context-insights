import { useEffect, useLayoutEffect, useRef, useState, type ReactNode, type Ref } from 'react'
import Donut, { DonutSegment } from './Donut'
import SessionCard from './SessionCard'
import { Session, fmtInt, fmtTokens, fmtCost2, fmtPrice, fmtPct, fmtDuration, rangeQuery, rangeLabel } from './format'

type Daily = { date: string; sessions: number; tokens: number; cost: number; tool_calls: number; commands: number }
type HeatCell = { date: string; sessions: number; tokens: number; level: number }
type GroupStat = { harness?: string; project?: string; sessions: number; tokens: number; cost_usd: number }
type CountStat = { name: string; count: number }
type SkillStat = { name: string; count: number; sessions: number }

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
    tool_run_by_category: { tool: string; seconds: number }[]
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
  skills: SkillStat[]
  skills_summary: { distinct: number; total: number }
  recent_sessions: Session[]
}

type AIGatewayStatus = {
  configured: boolean
  spend: number
  max_budget: number
  alias: string
  error?: string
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

// Filter state lives in App.tsx; this view only fetches and renders.
export default function OverviewV2({
  range, from, to, harness, project, tick, manual, adapters, exportRef,
}: {
  range: string
  from: string
  to: string
  harness: string
  project: string
  tick: number
  manual: number
  adapters: Adapter[]
  exportRef: Ref<HTMLDivElement>
}) {
  const [data, setData] = useState<OverviewV2Data | null>(null)
  const [loading, setLoading] = useState(true)
  const [refreshing, setRefreshing] = useState(false)
  const [ll, setLl] = useState<AIGatewayStatus | null>(null)
  const [keyVer, setKeyVer] = useState(0)
  const [showKeyInput, setShowKeyInput] = useState(false)
  const [showAgwError, setShowAgwError] = useState(false)
  const [keyInput, setKeyInput] = useState('')

  const budgetPct = ll && ll.configured && ll.max_budget > 0 ? ll.spend / ll.max_budget : null
  const budgetCls = budgetPct == null ? '' : budgetPct >= 0.9 ? 'budget-high' : budgetPct >= 0.7 ? 'budget-mid' : 'budget-low'

  useEffect(() => {
    const controller = new AbortController()
    const filterKey = `${range}|${from}|${to}|${harness}|${project}`
    // Surface the loading indicator on filter changes (not live SSE ticks) and
    // on a manual Refresh click.
    if (prevFilterKey.current !== filterKey) {
      prevFilterKey.current = filterKey
      setRefreshing(true)
    }
    if (prevManual.current !== manual) {
      prevManual.current = manual
      setRefreshing(true)
    }
    setLoading(true)
    const qs = rangeQuery(range, from, to, harness, project).toString()
    fetch('api/overview-v2?' + qs, { signal: controller.signal })
      .then((r) => {
        if (!r.ok) throw new Error(`overview-v2: HTTP ${r.status}`)
        return r.json() as Promise<OverviewV2Data>
      })
      .then((d) => {
        setData(d)
      })
      .catch(() => {
        // Fetch failures surface through App's shared "Could not load data"
        // banner; Overview V2 stays silent to avoid duplicate error text.
      })
      .finally(() => {
        if (!controller.signal.aborted) {
          setLoading(false)
          setRefreshing(false)
        }
      })
    return () => controller.abort()
  }, [range, from, to, harness, project, tick, manual])

  const k = data?.kpis
  const harnessUsage = new Map((data?.by_harness ?? []).map((h) => [h.harness ?? '', h]))
  const prevFilterKey = useRef(`${range}|${from}|${to}|${harness}|${project}`)
  const prevManual = useRef(0)

  // AIGateway actual cost + key alias: fetched when the range or the stored key
  // changes. The key lives in browser localStorage; it is relayed to the Go
  // backend as an Authorization header and never persisted server-side.
  useEffect(() => {
    const controller = new AbortController()
    const key = localStorage.getItem('aci-aigateway-key') ?? ''
    if (!key) {
      setLl({ configured: false, spend: 0, max_budget: 0, alias: '' })
      return () => controller.abort()
    }
    const qs = rangeQuery(range, from, to, harness, project).toString()
    fetch('api/aigateway/status?' + qs, {
      signal: controller.signal,
      headers: { Authorization: 'Bearer ' + key },
    })
      .then((r) => {
        if (!r.ok) throw new Error(`aigateway: HTTP ${r.status}`)
        return r.json() as Promise<AIGatewayStatus>
      })
      .then(setLl)
      .catch((err: Error) => {
        if (err.name !== 'AbortError')
          setLl({ configured: true, spend: 0, max_budget: 0, alias: '', error: err.message })
      })
    return () => controller.abort()
  }, [range, from, to, harness, project, keyVer])

  function saveAIGatewayKey() {
    const v = keyInput.trim()
    if (v) localStorage.setItem('aci-aigateway-key', v)
    else localStorage.removeItem('aci-aigateway-key')
    setKeyInput('')
    setShowKeyInput(false)
    setKeyVer((n) => n + 1)
  }

  return (
    <>
      {refreshing && <div className="v2-loading-pill">Updating…</div>}
      {loading && !data && <div className="loading">Loading…</div>}

      {showKeyInput && (
        <div className="modal-overlay" onClick={() => setShowKeyInput(false)}>
          <div className="modal" onClick={(e) => e.stopPropagation()}>
            <h3>Set AIGateway API key</h3>
            <p className="muted small">
              Key to read Actual Cost &amp; Alias from the AIGateway (http://10.30.103.19:4000/v1).
              <br />
              Stored locally in your browser.
            </p>
            <input
              type="password"
              placeholder="sk-…"
              value={keyInput}
              onChange={(e) => setKeyInput(e.target.value)}
              onKeyDown={(e) => { if (e.key === 'Enter') saveAIGatewayKey() }}
              autoFocus
            />
            {ll?.configured && <p className="muted small">Current alias: "{ll.alias || '(none)'}". Save empty to clear the key.</p>}
            <div className="modal-actions">
              <button className="btn-small" onClick={() => setShowKeyInput(false)}>Cancel</button>
              <button className="btn-small" onClick={saveAIGatewayKey}>Save</button>
            </div>
          </div>
        </div>
      )}

      {showAgwError && ll?.error && (
        <div className="modal-overlay" onClick={() => setShowAgwError(false)}>
          <div className="modal" onClick={(e) => e.stopPropagation()}>
            <h3>AIGateway response error</h3>
            <p className="muted small" style={{ overflowWrap: 'anywhere' }}>{ll.error}</p>
            <div className="modal-actions">
              <button className="btn-small" onClick={() => setShowAgwError(false)}>Close</button>
            </div>
          </div>
        </div>
      )}

      <div ref={exportRef}>
      {k && (
        <div className={"v2-body" + (refreshing ? " is-loading" : "")} aria-busy={refreshing}>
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
              label="Actual Cost"
              value={!ll ? '—' : ll.error ? '-' : ll.configured ? (ll.max_budget > 0 ? (
                <>{fmtCost2(ll.spend)}<span className="kpi-budget">/{'$' + fmtPrice(ll.max_budget)}</span></>
              ) : fmtCost2(ll.spend)) : 'not configured'}
              valueClass={ll && !ll.error && !ll.configured ? 'kpi-sm' : undefined}
              sub={!ll ? 'AIGateway' : ll.error ? '' : ll.configured ? (ll.max_budget > 0 ? `${fmtPct(ll.spend / ll.max_budget)} of budget` : 'AIGateway · key total') : 'set key via Alias Key'}
              subClass={budgetPct != null ? budgetCls : undefined}
            >
              {ll?.error && (
                <button
                  className="kpi-action"
                  title="View AIGateway error"
                  aria-label="View AIGateway error"
                  onClick={() => setShowAgwError(true)}
                >
                  ⓘ
                </button>
              )}
            </Kpi>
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
            <Kpi
              label="API Key"
              value={!ll ? '—' : ll.configured ? ll.alias || '(no alias)' : 'not configured'}
              valueClass={ll && !ll.configured ? 'kpi-sm' : undefined}
              fit
              sub={ll?.configured ? `total spend ${fmtCost2(ll.spend)}` : 'AIGateway API key'}
            >
              <button
                className="kpi-action"
                title="Set AIGateway API key"
                aria-label="Set AIGateway API key"
                onClick={() => setShowKeyInput(true)}
              >
                🔑
              </button>
            </Kpi>
          </div>
          <DualChart days={(data?.daily ?? []).slice(-30)} title={rangeLabel(range, from, to)} />
        </section>

        <section className="grid v2-stats">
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
            segments={(() => {
              const cats = data?.timing_stats.tool_run_by_category ?? []
              let segs: DonutSegment[] = cats
                .map((c, i) => ({
                  label: toolLabel(c.tool),
                  value: c.seconds,
                  color: toolColor(c.tool, i),
                }))
                .concat(
                  (data?.timing_stats.model_seconds ?? 0) > 0
                    ? [{ label: 'Model', value: data!.timing_stats.model_seconds!, color: TOKEN_COLORS.input }]
                    : [],
                )
              // Drop zero-contribution segments; keep the largest on top.
              segs = segs.filter((s) => s.value > 0).sort((a, b) => b.value - a.value)
              return segs
            })()}
          />
          <div className="panel v2-activity">
            <div className="panel-head">
              <h2>Activity</h2>
              <span className="muted">sessions</span>
            </div>
            <ActivityHeatmap days={data?.heatmap ?? []} />
          </div>
        </section>

        <section className="v2-lists">
          <RankList
            title="By Project"
            sub={`${(data?.by_project ?? []).length} proj · ${fmtTokens(k.total_tokens)}`}
            rows={(data?.by_project ?? []).map((p) => ({
              name: p.project || '(no project)',
              count: p.sessions,
              detail: `${fmtTokens(p.tokens)} tok · ${fmtCost2(p.cost_usd)}`,
            }))}
          />
          <RankList
            title="Skill Loaded"
            sub={`${data?.skills_summary.distinct ?? 0} skills · ${fmtInt(data?.skills_summary.total ?? 0)} loads`}
            rows={(data?.skills ?? []).map((s) => ({
              name: s.name,
              count: s.count,
              detail: `loaded in ${fmtInt(s.sessions)} session${s.sessions === 1 ? '' : 's'}`,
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

        <section className="v2-extras">
          <section className="panel">
            <div className="panel-head">
              <h2>Recent sessions</h2>
              <span className="muted">{(data?.recent_sessions ?? []).length} shown</span>
            </div>
            {(data?.recent_sessions ?? []).length === 0 ? (
              <p className="muted">No sessions in this range.</p>
            ) : (
              <div className="session-grid">
                {(data?.recent_sessions ?? []).map((s) => (
                  <SessionCard key={s.id} s={s} />
                ))}
              </div>
            )}
          </section>
        </section>
        </div>
        )}

        <section className="panel v2-paths" id="v2-paths">
        <div className="panel-head">
          <h2>Harness &amp; Paths</h2>
          <span className="muted">read-only sources · usage in range</span>
        </div>
        {adapters.length === 0 ? (
          <p className="muted">No adapters reported.</p>
        ) : (
          <ul className="v2-path-list">
            {adapters.map((a) => {
              const u = harnessUsage.get(a.name)
              return (
                <li key={a.name}>
                  <span className={`dot ${a.found ? 'on' : ''}`} />
                  <strong>{a.label}</strong>
                  <code>{a.path || 'path not configured'}</code>
                  <span className="muted small">
                    {fmtInt(a.sessions)} sessions · {fmtInt(a.events)} events · {fmtInt(a.files)} files
                  </span>
                  {u && (
                    <span className="muted small">
                      in range: {fmtInt(u.sessions)} sessions · {fmtTokens(u.tokens)} tok · {fmtCost2(u.cost_usd)}
                    </span>
                  )}
                  {a.last_error && <span className="error small">{a.last_error}</span>}
                </li>
              )
            })}
          </ul>
        )}
      </section>
      </div>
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
        <div className="hm-months" style={{ gridTemplateColumns: `repeat(${weeks}, 12px)` }}>
          {months.map((m) => (
            <span key={`${m.text}-${m.col}`} style={{ gridColumn: m.col }}>{m.text}</span>
          ))}
        </div>
        <div className="hm-grid" style={{ gridTemplateColumns: `repeat(${weeks}, 12px)` }}>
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

// Per-tool-category colors + labels for the Timing Stats donut, so the
// tool-result time (from tool_run_by_category) renders as its own segments.
const TOOL_COLORS: Record<string, string> = {
  bash: '#34d399', read: '#38bdf8', edit: '#a78bfa', write: '#fbbf24',
  grep: '#f472b6', glob: '#22d3ee', skill: '#c084fc', compress: '#fb923c',
  todo: '#e879f9', other: '#94a3b8',
}
const TOOL_PALETTE = ['#34d399', '#38bdf8', '#a78bfa', '#fbbf24', '#f472b6', '#22d3ee', '#c084fc', '#fb923c', '#e879f9', '#94a3b8']
const TOOL_LABEL: Record<string, string> = {
  bash: 'Shell', read: 'File read', edit: 'File edit', write: 'File write',
  grep: 'Search', glob: 'Glob', skill: 'Skills', compress: 'Compress',
  todo: 'Todo', other: 'Other',
}
const toolColor = (name: string, idx: number) => TOOL_COLORS[name] ?? TOOL_PALETTE[idx % TOOL_PALETTE.length]
const toolLabel = (name: string) => TOOL_LABEL[name] ?? name

// Percentage with up to 4 decimals (trailing zeros trimmed) so tiny segments
// stay visible precisely instead of rounding to "0.0%".
const fmtPct4 = (n: number) => `${parseFloat(((n || 0) * 100).toFixed(4))}%`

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
              <strong>{total > 0 ? fmtPct4(Math.max(0, s.value) / total) : '0%'}</strong>
              <span className="muted">{format(Math.max(0, s.value))}</span>
            </li>
          ))}
        </ul>
      </div>
      {note && <p className="muted small">{note}</p>}
    </div>
  )
}

function RankList({ title, sub, rows, pageSize = 7 }: {
  title: string
  sub: string
  rows: { name: string; count: number; detail?: string }[]
  pageSize?: number
}) {
  const [page, setPage] = useState(1)
  const totalPages = Math.max(1, Math.ceil(rows.length / pageSize))
  const safePage = Math.min(page, totalPages)
  const start = (safePage - 1) * pageSize
  const pageRows = rows.slice(start, start + pageSize)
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
          {pageRows.map((r) => (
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
      {rows.length > pageSize && (
        <div className="rank-pager">
          <button
            className="btn-small"
            onClick={() => setPage((p) => Math.max(1, p - 1))}
            disabled={safePage <= 1}
          >
            Prev
          </button>
          <span className="muted small">
            page {safePage}/{totalPages}
          </span>
          <button
            className="btn-small"
            onClick={() => setPage((p) => Math.min(totalPages, p + 1))}
            disabled={safePage >= totalPages}
          >
            Next
          </button>
        </div>
      )}
    </div>
  )
}

function Kpi({ label, value, sub, valueClass, subClass, fit, children }: { label: string; value: ReactNode; sub: string; valueClass?: string; subClass?: string; fit?: boolean; children?: ReactNode }) {
  const valueRef = useRef<HTMLElement>(null)
  // Fit-to-width: keep a value on ONE line by shrinking its font size to the
  // available width (used for the API Key alias in the Overview KPI row).
  useLayoutEffect(() => {
    if (!fit) return
    const el = valueRef.current
    if (!el) return
    const apply = () => {
      const avail = el.clientWidth
      if (!avail) return
      el.style.fontSize = ''
      const base = parseFloat(getComputedStyle(el).fontSize) || 23
      const needed = el.scrollWidth
      const size = needed > avail && needed > 0 ? Math.max(8, base * (avail / needed) * 0.98) : base
      el.style.fontSize = size + 'px'
      el.style.lineHeight = '1.15'
    }
    apply()
    let lastW = el.clientWidth
    const onResize = () => {
      const w = el.clientWidth
      if (w !== lastW) {
        lastW = w
        apply()
      }
    }
    window.addEventListener('resize', onResize)
    return () => window.removeEventListener('resize', onResize)
  }, [fit, value])
  return (
    <div className="kpi v2-kpi">
      <span className="kpi-label">{label}</span>
      <strong className={(valueClass ?? '') + (fit ? ' kpi-fit' : '')} ref={valueRef} title={fit && typeof value === 'string' ? value : undefined}>{value}</strong>
      <span className={"kpi-sub" + (subClass ? " " + subClass : "")}>{sub}</span>
      {children}
    </div>
  )
}
