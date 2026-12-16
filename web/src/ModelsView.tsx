import { useEffect, useState } from 'react'
import { fmtCost, fmtCost2, fmtDuration, fmtInt, fmtPct } from './format'

type ModelsResponse = {
  configured: boolean
  models: string[]
  error?: string
}

type KeyInfoFull = {
  configured: boolean
  key_name?: string
  key_alias?: string
  spend: number
  max_budget: number
  budget_duration?: string
  budget_reset_at?: string
  model_max_budget_usage?: Record<string, number>
  requests?: number
  can_manage_pricing?: boolean
}

type LogsRow = Record<string, unknown>

const asNum = (v: unknown) =>
  typeof v === 'number' ? v : typeof v === 'string' ? (Number.parseFloat(v) || 0) : 0
const asStr = (v: unknown) => (typeof v === 'string' ? v : v == null ? '' : String(v))
const pick = (row: LogsRow, ...keys: string[]) => {
  for (const k of keys) if (row[k] != null) return row[k]
  return undefined
}
const tsMs = (v: unknown): number | null => {
  if (v == null || v === '') return null
  if (typeof v === 'number') return v > 1e11 ? v : v * 1000 // ms vs s
  const t = Date.parse(String(v))
  return Number.isNaN(t) ? null : t
}
const LOGS_PAGE_SIZE = 10
const MODELS_PAGE_SIZE = 7
const MODEL_ALIASES: Record<string, string> = {
  'deepseek-ai/DeepSeek-V4-Flash-0731': 'nvidia-dgx',
}
const displayModel = (m: string) => MODEL_ALIASES[m] ?? m

// Health status icons: ✓ (ok), ✗ (bad) and the default/not-yet-checked state
// are rendered as proper SVG icons instead of text glyphs.
type IconProps = { className?: string }
const IconCheck = ({ className }: IconProps) => (
  <svg
    className={className}
    width="16"
    height="16"
    viewBox="0 0 24 24"
    fill="none"
    stroke="currentColor"
    strokeWidth="2.5"
    strokeLinecap="round"
    strokeLinejoin="round"
    aria-hidden="true"
  >
    <path d="M20 6 9 17l-5-5" />
  </svg>
)
const IconX = ({ className }: IconProps) => (
  <svg
    className={className}
    width="16"
    height="16"
    viewBox="0 0 24 24"
    fill="none"
    stroke="currentColor"
    strokeWidth="2.5"
    strokeLinecap="round"
    strokeLinejoin="round"
    aria-hidden="true"
  >
    <path d="M18 6 6 18M6 6l12 12" />
  </svg>
)
const fmtDateDMY = (ms: number) => {
  const d = new Date(ms)
  return `${String(d.getDate()).padStart(2, '0')}/${String(d.getMonth() + 1).padStart(2, '0')}/${d.getFullYear()}`
}

type RekapModel = {
  model: string
  requests: number
  promptTok: number
  completionTok: number
  totalTok: number
  spend: number
}
type Rekap = {
  requests: number
  totalTokens: number
  totalPromptTok: number
  totalCompletionTok: number
  totalSpend: number
  avgTokensPerRequest: number
  avgSpendPerRequest: number
  topModel: string
  topModelByTokens: string
  topModelBySpend: string
  topModelBySpendSpend: number
  rangeStart: number | null
  rangeEnd: number | null
  byModel: RekapModel[]
}

// Rekap the full Spend logs: totals + per-model breakdown. Sorted by requests
// (ties broken by tokens) so "most used" is deterministic.
const aggregateLogs = (rows: LogsRow[]): Rekap => {
  const map = new Map<string, RekapModel>()
  let requests = 0
  let totalTokens = 0
  let totalPromptTok = 0
  let totalCompletionTok = 0
  let totalSpend = 0
  let rangeStart: number | null = null
  let rangeEnd: number | null = null
  for (const r of rows) {
    requests++
    const model = asStr(pick(r, 'model', 'model_name')) || '—'
    const promptTok = asNum(pick(r, 'prompt_tokens'))
    const completionTok = asNum(pick(r, 'completion_tokens'))
    const totalTok = asNum(pick(r, 'total_tokens')) || promptTok + completionTok
    const spendRaw = pick(r, 'spend', 'cost', 'total_cost')
    const spend = spendRaw == null ? 0 : asNum(spendRaw)
    totalTokens += totalTok
    totalPromptTok += promptTok
    totalCompletionTok += completionTok
    totalSpend += spend
    const startMs = tsMs(pick(r, 'startTime', 'start_time', 'created_at'))
    if (startMs != null) {
      if (rangeStart == null || startMs < rangeStart) rangeStart = startMs
      if (rangeEnd == null || startMs > rangeEnd) rangeEnd = startMs
    }
    const cur = map.get(model) ?? { model, requests: 0, promptTok: 0, completionTok: 0, totalTok: 0, spend: 0 }
    cur.requests++
    cur.promptTok += promptTok
    cur.completionTok += completionTok
    cur.totalTok += totalTok
    cur.spend += spend
    map.set(model, cur)
  }
  const byModel = [...map.values()].sort((a, b) => b.requests - a.requests || b.totalTok - a.totalTok)
  const bySpend = [...map.values()].sort((a, b) => b.spend - a.spend || b.requests - a.requests)
  const topModel = byModel[0]?.model ?? '—'
  const topModelByTokens = [...map.values()].sort((a, b) => b.totalTok - a.totalTok)[0]?.model ?? '—'
  const topModelBySpend = bySpend[0]?.model ?? '—'
  const topModelBySpendSpend = bySpend[0]?.spend ?? 0
  return {
    requests,
    totalTokens,
    totalPromptTok,
    totalCompletionTok,
    totalSpend,
    avgTokensPerRequest: requests ? totalTokens / requests : 0,
    avgSpendPerRequest: requests ? totalSpend / requests : 0,
    topModel,
    topModelByTokens,
    topModelBySpend,
    topModelBySpendSpend,
    rangeStart,
    rangeEnd,
    byModel,
  }
}


// gatewayJSON: parse OK JSON, or throw with the gateway's error body so the UI
// shows WHY (e.g. 403 allowed_routes, 500 detail) instead of just the status.
const gatewayJSON = async (r: Response): Promise<unknown> => {
  if (r.ok) return r.json()
  let detail = ''
  try {
    const j = (await r.json()) as Record<string, unknown> | null
    const e = j && j.error
    if (typeof e === 'string') detail = e
    else if (e && typeof e === 'object') {
      const obj = e as { message?: string; detail?: string }
      detail = obj.message || obj.detail || JSON.stringify(e)
    } else if (e != null) detail = String(e)
    else detail = JSON.stringify(j ?? '')
  } catch {
    detail = await r.text().catch(() => '')
  }
  throw new Error(`HTTP ${r.status}${detail ? ': ' + String(detail).slice(0, 300) : ''}`)
}



export default function ModelsView({
  onCanManagePricing,
}: {
  onCanManagePricing?: (can: boolean) => void
}) {
  const [key, setKey] = useState(() => localStorage.getItem('aci-aigateway-key') ?? '')
  const [keyInput, setKeyInput] = useState('')
  const [keyVer, setKeyVer] = useState(0)

  const [models, setModels] = useState<string[] | null>(null)
  const [modelsLoading, setModelsLoading] = useState(false)
  const [modelsError, setModelsError] = useState('')
  const [modelsPage, setModelsPage] = useState(1)

  const [info, setInfo] = useState<KeyInfoFull | null>(null)
  const [infoError, setInfoError] = useState('')

  const [healthOk, setHealthOk] = useState<boolean | null>(null)
  const [healthError, setHealthError] = useState('')
  const [proxyOk, setProxyOk] = useState<boolean | null>(null)
  const [proxyError, setProxyError] = useState('')

  const [logs, setLogs] = useState<LogsRow[]>([])
  const [logsPage, setLogsPage] = useState(1)
  const [logsPages, setLogsPages] = useState<number | null>(null)
  const [logsLoading, setLogsLoading] = useState(false)
  const [logsError, setLogsError] = useState('')
  const [modelHealth, setModelHealth] = useState<Record<string, { ok: boolean; status?: number; body?: unknown; error?: string }>>({})
  const [checkingAll, setCheckingAll] = useState(false)
  const [healthSummary, setHealthSummary] = useState('')
  const [modelChecking, setModelChecking] = useState<Record<string, boolean>>({})
  const [detailModel, setDetailModel] = useState<string | null>(null)
  const [rekap, setRekap] = useState<Rekap | null>(null)
  const [rekapLoading, setRekapLoading] = useState(false)

  // Spend logs / Model Usage filters: model + date range. '' = all models/unset.
  const [logModel, setLogModel] = useState('')
  const [logFrom, setLogFrom] = useState('')
  const [logTo, setLogTo] = useState('')

  // Build the /aigateway/logs query for a page, applying the active filters
  // (the backend relay forwards model/start_date/end_date to /spend/logs/v2).
  const logsQuery = (page: number): string => {
    const p = new URLSearchParams({ page: String(page), page_size: String(LOGS_PAGE_SIZE) })
    if (logModel) p.set('model', logModel)
    if (logFrom) p.set('start_date', `${logFrom} 00:00:00`)
    if (logTo) p.set('end_date', `${logTo} 23:59:59`)
    return 'api/aigateway/logs?' + p.toString()
  }

  // Client-side safety filter for the rekap rows: even if the gateway ignores
  // the model/date params, Model Usage only counts rows inside the window.
  const inLogFilter = (r: LogsRow): boolean => {
    if (logModel) {
      if (asStr(pick(r, 'model', 'model_name')) !== logModel) return false
    }
    const t = tsMs(pick(r, 'startTime', 'start_time', 'created_at'))
    if (t != null) {
      if (logFrom) {
        const fromMs = Date.parse(`${logFrom}T00:00:00`)
        if (!Number.isNaN(fromMs) && t < fromMs) return false
      }
      if (logTo) {
        const toMs = Date.parse(`${logTo}T23:59:59`)
        if (!Number.isNaN(toMs) && t > toMs) return false
      }
    }
    return true
  }

  useEffect(() => {
    const controller = new AbortController()
    const stored = localStorage.getItem('aci-aigateway-key') ?? ''
    setKey(stored)
    if (!stored) {
      setModels(null)
      setModelsError('')
      setModelsLoading(false)
      setInfo(null)
      setInfoError('')
      setHealthOk(null)
      setHealthError('')
      setProxyOk(null)
      setProxyError('')
      setLogs([])
      setLogsError('')
      setLogsLoading(false)
      setLogsPage(1)
      setLogsPages(null)
      onCanManagePricing?.(false)
      return () => controller.abort()
    }
    setModelsLoading(true)

    // models
    fetch('api/aigateway/models', {
      signal: controller.signal,
      headers: { Authorization: 'Bearer ' + stored },
    })
      .then((r) => gatewayJSON(r) as Promise<ModelsResponse>)
      .then((d) => {
        setModels(d.models ?? [])
        setModelsError(d.error ?? '')
      })
      .catch((e: Error) => {
        if (e.name !== 'AbortError') setModelsError(e.message)
      })
      .finally(() => {
        if (!controller.signal.aborted) setModelsLoading(false)
      })

    // key info (/key/info -> enriched)
    fetch('api/aigateway/keyinfo', {
      signal: controller.signal,
      headers: { Authorization: 'Bearer ' + stored },
    })
      .then((r) => gatewayJSON(r) as Promise<KeyInfoFull>)
      .then((d) => {
        setInfo(d)
        setInfoError('')
        onCanManagePricing?.(!!d.can_manage_pricing)
      })
      .catch((e: Error) => {
        if (e.name !== 'AbortError') {
          setInfo(null)
          setInfoError(e.message)
          onCanManagePricing?.(false)
        }
      })

    // key health — backend forwards POST /key/health (GET returns 405)
    fetch('api/aigateway/health', {
      signal: controller.signal,
      headers: { Authorization: 'Bearer ' + stored },
    })
      .then((r) => gatewayJSON(r))
      .then(() => {
        setHealthOk(true)
        setHealthError('')
      })
      .catch((e: Error) => {
        if (e.name !== 'AbortError') {
          setHealthOk(false)
          setHealthError(e.message)
        }
      })

    // spend logs (/spend/logs/v2, paginated; Bearer scopes to caller's logs)
    setLogsLoading(true)
    fetch(logsQuery(logsPage), {
      signal: controller.signal,
      headers: { Authorization: 'Bearer ' + stored },
    })
      .then((r) => gatewayJSON(r))
      .then((d) => {
        const env = d as Record<string, unknown> | null
        const rows: unknown = Array.isArray(d) ? d : env?.data ?? []
        setLogs(Array.isArray(rows) ? (rows as LogsRow[]) : [])
        setLogsPages(typeof env?.total_pages === 'number' ? (env.total_pages as number) : null)
        setLogsError('')
      })
      .catch((e: Error) => {
        if (e.name !== 'AbortError') {
          setLogs([])
          setLogsError(e.message)
        }
      })
      .finally(() => {
        if (!controller.signal.aborted) setLogsLoading(false)
      })

    // proxy readiness (/health/readiness) relayed without a key
    fetch('api/aigateway/proxyhealth', { signal: controller.signal })
      .then((r) => gatewayJSON(r))
      .then(() => {
        setProxyOk(true)
        setProxyError('')
      })
      .catch((e: Error) => {
        if (e.name !== 'AbortError') {
          setProxyOk(false)
          setProxyError(e.message)
        }
      })

    return () => controller.abort()
  }, [keyVer, logsPage, logModel, logFrom, logTo, onCanManagePricing])

  // Rekap: pull ALL spend-log pages (parallel, capped) and aggregate them, so
  // the summary cards reflect the full history, not just the current page.
  useEffect(() => {
    const stored = localStorage.getItem('aci-aigateway-key') ?? ''
    if (!stored) {
      setRekap(null)
      setRekapLoading(false)
      return
    }
    const controller = new AbortController()
    const headers = { Authorization: 'Bearer ' + stored }
    setRekapLoading(true)
    ;(async () => {
      try {
        const collect = (d: unknown): LogsRow[] => {
          const rows: unknown = Array.isArray(d) ? d : (d as Record<string, unknown> | null)?.data ?? []
          return Array.isArray(rows) ? (rows as LogsRow[]) : []
        }
        const firstRes = await fetch(logsQuery(1), {
          signal: controller.signal,
          headers,
        })
        const first = (await gatewayJSON(firstRes)) as Record<string, unknown>
        const firstRows = collect(first)
        const totalPages = typeof first?.total_pages === 'number' ? first.total_pages : firstRows.length < LOGS_PAGE_SIZE ? 1 : 0
        const cap = Math.min(Math.max(totalPages, 1), 200)
        const all: LogsRow[] = [...firstRows]
        if (cap > 1) {
          const rest = await Promise.all(
            Array.from({ length: cap - 1 }, (_, i) =>
              fetch(logsQuery(i + 2), { signal: controller.signal, headers })
                .then((r) => gatewayJSON(r))
                .then(collect),
            ),
          )
          for (const a of rest) all.push(...a)
        }
        setRekap(aggregateLogs(all.filter(inLogFilter)))
        setRekapLoading(false)
      } catch (e: any) {
        if (e?.name !== 'AbortError') setRekap(null)
        setRekapLoading(false)
      }
    })()
    return () => controller.abort()
  }, [keyVer, logModel, logFrom, logTo])

  // Reset Models pagination whenever the model list changes (new key / refresh).
  useEffect(() => {
    setModelsPage(1)
  }, [models])

  // Reset the Spend-logs page whenever a filter changes, so the table restarts
  // at page 1 under the new model/date window.
  useEffect(() => {
    setLogsPage(1)
  }, [logModel, logFrom, logTo])

  function saveKey() {
    const v = keyInput.trim()
    if (v) localStorage.setItem('aci-aigateway-key', v)
    else localStorage.removeItem('aci-aigateway-key')
    setKeyInput('')
    setKeyVer((n) => n + 1)
  }

  const pct = info && info.max_budget > 0 ? info.spend / info.max_budget : 0
  const budgetLevel =
    info && info.max_budget > 0 ? (pct >= 0.9 ? 'budget-high' : pct >= 0.7 ? 'budget-mid' : 'budget-low') : ''
  const perModel = info?.model_max_budget_usage ? Object.entries(info.model_max_budget_usage) : []

  const modelsTotal = models?.length ?? 0
  const modelsPages = Math.max(1, Math.ceil(modelsTotal / MODELS_PAGE_SIZE))
  const pageStart = (modelsPage - 1) * MODELS_PAGE_SIZE
  const pageModels = (models ?? []).slice(pageStart, pageStart + MODELS_PAGE_SIZE)
  

  const resetMs = info?.budget_reset_at ? tsMs(info.budget_reset_at) : null
  // Model Usage value cells: show a spinner while the full-log rekap is still
  // being aggregated, else a dash when there is no data (fetch failed/empty).
  const rekapLoadingCell = rekapLoading ? <span className="mu-spinner" aria-label="Loading" title="Loading" /> : '—'
  const resetFmt =
    resetMs != null
      ? new Intl.DateTimeFormat('en-GB', {
          timeZone: 'Asia/Jakarta',
          year: 'numeric',
          month: '2-digit',
          day: '2-digit',
          hour: '2-digit',
          minute: '2-digit',
          second: '2-digit',
          hour12: false,
        }).format(new Date(resetMs)) + ' WIB'
      : '—'
  const resetRel =
    resetMs == null
      ? ''
      : (() => {
          const diff = Math.round((resetMs - Date.now()) / 1000)
          if (diff <= 0) return ' (telah lewat)'
          const d = Math.floor(diff / 86400)
          const h = Math.floor((diff % 86400) / 3600)
          return ` (in ${d > 0 ? `${d}d ` : ''}${h}h)`
        })()

  const checkModel = async (m: string) => {
    setModelChecking((prev) => ({ ...prev, [m]: true }))
    try {
      const r = await fetch('api/aigateway/modelhealth?model=' + encodeURIComponent(m), {
        headers: { Authorization: 'Bearer ' + key },
      })
      let body: unknown = null
      try {
        body = await r.json()
      } catch {
        body = await r.text().catch(() => '')
      }
      const res = { ok: r.ok, status: r.status, body, error: r.ok ? undefined : `HTTP ${r.status}` }
      setModelHealth((prev) => ({ ...prev, [m]: res }))
      return res
    } catch (e: any) {
      const res = { ok: false, error: e?.message ?? String(e) }
      setModelHealth((prev) => ({ ...prev, [m]: res }))
      return res
    } finally {
      setModelChecking((prev) => ({ ...prev, [m]: false }))
    }
  }

  const checkAllModels = async () => {
    setCheckingAll(true)
    setHealthSummary('')
    const results = await Promise.all((models ?? []).map(checkModel))
    const okCount = results.filter((x) => x.ok).length
    setHealthSummary(`${okCount}/${results.length} healthy`)
    setCheckingAll(false)
  }

  if (!key) {
    return (
      <section className="panel">
        <div className="panel-head">
          <h2>Models</h2>
        </div>
        <p className="muted small">
          Enter your AIGateway (<code>http://10.30.103.19:4000/v1</code>) API key to see models, key info,
          health, usage and spend logs. Stored locally in your browser.
        </p>
        <div style={{ display: 'flex', alignItems: 'center', gap: 8, marginTop: 8 }}>
          <input
            type="password"
            placeholder="sk-…"
            style={{ width: 260, boxSizing: 'border-box' }}
            value={keyInput}
            onChange={(e) => setKeyInput(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter') saveKey()
            }}
          />
          <button className="btn-small" onClick={saveKey}>
            Save
          </button>
        </div>
      </section>
    )
  }

  return (
    <section className="panel">
      <div className="panel-head">
        <h2>Models & Pricing</h2>
        <button className="btn-small" onClick={() => setKeyVer((n) => n + 1)}>
          Refresh
        </button>
      </div>

      {(infoError || healthError || proxyOk === false || modelsError || logsError) && (
        <div className="error-banner">
          Could not reach AIGateway — some Models data (key info, health, models, logs) is temporarily unavailable.
        </div>
      )}

      {info?.model_max_budget_usage && perModel.length > 0 && (
        <div className="table-wrap" style={{ margin: '0.5rem 0' }}>
          <table className="pricing-table">
            <thead>
              <tr>
                <th>Model</th>
                <th>Budget usage</th>
              </tr>
            </thead>
            <tbody>
              {perModel.map(([m, u]) => (
                <tr key={m}>
                  <td>
                    <code>{m}</code>
                  </td>
                  <td>{fmtPct(u)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      <div className="models-row">
        <div className="panel" style={{ marginTop: '0' }}>
        <div className="panel-head">
          <h2>Models</h2>
          <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
            <span className="muted">{modelsLoading ? 'Loading…' : `${models?.length ?? 0} models`}</span>
            <button className="btn-small" onClick={() => void checkAllModels()} disabled={checkingAll || !(models?.length)}>
              {checkingAll ? 'Checking…' : 'Check all'}
            </button>
            {healthSummary && <span className="muted small">{healthSummary}</span>}
          </div>
        </div>
        <div className="table-wrap models-card">
          <table className="pricing-table">
            <thead>
              <tr>
                <th className="idx">No.</th>
                <th>Model</th>
                <th className="num">Health</th>
              </tr>
            </thead>
            <tbody>
              {pageModels.map((m, i) => {
                const hr = modelHealth[m]
                return (
                  <tr key={m}>
                    <td className="idx">{pageStart + i + 1}</td>
                    <td>
                      <code>{displayModel(m)}</code>
                    </td>
                    <td className="num">
                      <span className="health-row">
                        <button
                          className="btn-small"
                          onClick={() => void checkModel(m)}
                          disabled={checkingAll || !!modelChecking[m]}
                        >
                          {modelChecking[m] ? 'Checking…' : 'Check'}
                        </button>
                        <button
                          className="health-icon"
                          onClick={() => setDetailModel(m)}
                          disabled={checkingAll || !!modelChecking[m]}
                          title="Show detail"
                        >
                          {hr ? (hr.ok ? <IconCheck className="ok" /> : <IconX className="bad" />) : null}
                        </button>
                      </span>
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
        <div className="models-pager">
          <button
            className="btn-small"
            onClick={() => setModelsPage((p) => Math.max(1, p - 1))}
            disabled={modelsPage <= 1}
          >
            Prev
          </button>
          <span className="muted small">
            page {Math.min(modelsPage, modelsPages)}/{modelsPages}
          </span>
          <button
            className="btn-small"
            onClick={() => setModelsPage((p) => Math.min(modelsPages, p + 1))}
            disabled={modelsPage >= modelsPages}
          >
            Next
          </button>
        </div>
      </div>
      <div className="panel" style={{ marginTop: '0' }}>
          <div className="panel-head">
            <h2>Model Usage</h2>
            {rekapLoading && <span className="muted small">Loading…</span>}
          </div>
        <div className="mu-grid">
          <div className="mu-tile">
            <span className="mu-label">Most-used model</span>
            <span className="mu-value mono">{rekap ? displayModel(rekap.topModel) : rekapLoadingCell}</span>
            {rekap && <span className="mu-sub">most requests</span>}
          </div>
          <div className="mu-tile">
            <span className="mu-label">Avg tokens/request</span>
            <span className="mu-value">{rekap ? fmtInt(Math.round(rekap.avgTokensPerRequest)) : rekapLoadingCell}</span>
            {rekap && <span className="mu-sub">average usage</span>}
          </div>
          <div className="mu-tile">
            <span className="mu-label">Top model by tokens</span>
            <span className="mu-value mono">{rekap ? displayModel(rekap.topModelByTokens) : rekapLoadingCell}</span>
            {rekap && <span className="mu-sub">most tokens</span>}
          </div>
          <div className="mu-tile">
            <span className="mu-label">Total tokens</span>
            <span className="mu-value">{rekap ? fmtInt(rekap.totalTokens) : rekapLoadingCell}</span>
            {rekap && <span className="mu-sub">{fmtInt(rekap.requests)} requests</span>}
          </div>
          <div className="mu-tile">
            <span className="mu-label">Top model by spend</span>
            <span className="mu-value mono">{rekap ? displayModel(rekap.topModelBySpend) : rekapLoadingCell}</span>
            {rekap && <span className="mu-sub">{fmtCost2(rekap.topModelBySpendSpend)} spend</span>}
          </div>
          <div className="mu-tile">
            <span className="mu-label">Total spend</span>
            <span className="mu-value">{rekap ? fmtCost(rekap.totalSpend) : rekapLoadingCell}</span>
            {rekap && <span className="mu-sub">avg {fmtCost(rekap.avgSpendPerRequest)}/request</span>}
          </div>
          <div className="mu-tile">
            <span className="mu-label">Prompt vs completion tokens</span>
            <span className="mu-value">
              {rekap ? `${fmtInt(rekap.totalPromptTok)} / ${fmtInt(rekap.totalCompletionTok)}` : rekapLoadingCell}
            </span>
            {rekap && <span className="mu-sub">prompt / completion tokens</span>}
          </div>
          <div className="mu-tile">
            <span className="mu-label">Model count</span>
            <span className="mu-value">{rekap ? fmtInt(rekap.byModel.length) : rekapLoadingCell}</span>
            {rekap && <span className="mu-sub">{fmtInt(rekap.requests)} total requests</span>}
          </div>
        </div>
        {rekap && (
          <div className="mu-foot">
            {fmtInt(rekap.requests)} requests · all logs
            {rekap.rangeStart != null && rekap.rangeEnd != null
              ? ` · ${fmtDateDMY(rekap.rangeStart)} → ${fmtDateDMY(rekap.rangeEnd)}`
              : ''}
          </div>
        )}
      </div>
      <div className="panel" style={{ marginTop: '0' }}>
          <div className="panel-head">
            <h2>Key info</h2>
          </div>
        <div className="keycard-row">
          <span className="k-label">Alias key</span>
          <span className="k-value mono">{info?.key_alias || info?.key_name || '—'}</span>
        </div>
        <div className="keycard-row">
          <span className="k-label">Spend</span>
          <span className="k-value">{info ? fmtCost(info.spend) : '—'}</span>
        </div>
        <div className="keycard-row">
          <span className="k-label">Max budget</span>
          <span className="k-value">{info ? fmtCost(info.max_budget) : '—'}</span>
        </div>
        <div className="keycard-row">
          <span className="k-label">Budget used</span>
          <span className="k-value">{info && info.max_budget > 0 ? fmtPct(pct) : '—'}</span>
        </div>
        <div className={`keycard-bar ${budgetLevel}`}>
          <div style={{ width: `${Math.min(100, pct * 100)}%` }} />
        </div>
        <div className="keycard-row">
          <span className="k-label">Remaining</span>
          <span className="k-value">
            {info ? fmtCost(Math.max(0, info.max_budget - info.spend)) : '—'}
          </span>
        </div>
        <div className="keycard-row last">
          <span className="k-label">Budget reset</span>
          <span className="k-value">
            {resetFmt}
            {resetRel}
          </span>
        </div>
          </div>
      </div>

      <div className="panel" style={{ marginTop: '1rem' }}>
        <div className="panel-head">
          <h2>Spend logs</h2>
          <div style={{ display: 'flex', gap: 6, alignItems: 'center' }}>
            <button className="btn-small" onClick={() => setLogsPage((p) => Math.max(1, p - 1))} disabled={logsPage <= 1 || logsLoading}>
              Prev
            </button>
            <span className="muted small">
              page {logsPage}
              {logsPages ? `/${logsPages}` : ''}
              {logsLoading ? ' …' : ''}
            </span>
            <button
              className="btn-small"
              onClick={() => setLogsPage((p) => p + 1)}
              disabled={logsLoading || (logsPages != null && logsPage >= logsPages) || (logsPages == null && logs.length < LOGS_PAGE_SIZE)}
            >
              Next
            </button>
          </div>
        </div>
        <div className="logs-filter" style={{ display: 'flex', flexWrap: 'wrap', gap: 10, alignItems: 'center', marginBottom: 8 }}>
          <label className="field">
            Model
            <select value={logModel} onChange={(e) => setLogModel(e.target.value)}>
              <option value="">All models</option>
              {(models ?? []).map((m) => (
                <option key={m} value={m}>
                  {displayModel(m)}
                </option>
              ))}
            </select>
          </label>
          <label className="field">
            From
            <input type="date" value={logFrom} onChange={(e) => setLogFrom(e.target.value)} />
          </label>
          <label className="field">
            To
            <input type="date" value={logTo} onChange={(e) => setLogTo(e.target.value)} />
          </label>
          {(logModel || logFrom || logTo) && (
            <button className="btn-small" onClick={() => { setLogModel(''); setLogFrom(''); setLogTo('') }}>
              Reset
            </button>
          )}
        </div>
        {logsLoading && logs.length === 0 && <p className="muted small">Loading logs…</p>}
        {!logsLoading && logs.length === 0 && !logsError && <p className="muted small">No spend logs yet.</p>}
        {logs.length > 0 && (
          <div className="table-wrap">
            <table className="pricing-table">
              <thead>
                <tr>
                  <th className="idx">No.</th>
                  <th>Time</th>
                  <th>Model</th>
                  <th>Tokens</th>
                  <th>Spend</th>
                  <th>Duration</th>
                  <th>Call type</th>
                  <th>Request ID</th>
                </tr>
              </thead>
              <tbody>
                {logs.map((r, i) => {
                  const model = asStr(pick(r, 'model', 'model_name')) || '—'
                  const callType = asStr(pick(r, 'call_type')) || '—'
                  const promptTok = asNum(pick(r, 'prompt_tokens'))
                  const completionTok = asNum(pick(r, 'completion_tokens'))
                  const totalTok = asNum(pick(r, 'total_tokens')) || promptTok + completionTok
                  const tokensCell =
                    totalTok > 0 || promptTok || completionTok
                      ? `${fmtInt(totalTok)}${promptTok || completionTok ? ` (p ${fmtInt(promptTok)} / c ${fmtInt(completionTok)})` : ''}`
                      : '—'
                  const spendRaw = pick(r, 'spend', 'cost', 'total_cost')
                  const spend = spendRaw == null ? '—' : fmtCost2(asNum(spendRaw))
                  const startMs = tsMs(pick(r, 'startTime', 'start_time', 'created_at'))
                  const endMs = tsMs(pick(r, 'endTime', 'end_time'))
                  const time = startMs == null ? '—' : new Date(startMs).toLocaleString()
                  const durSec =
                    startMs != null && endMs != null
                      ? (endMs - startMs) / 1000
                      : (() => {
                          const d = pick(r, 'response_time', 'latency', 'duration')
                          return typeof d === 'number' ? d : null
                        })()
                  const duration = durSec != null ? fmtDuration(durSec) : '—'
                  return (
                    <tr key={i}>
                      <td className="idx">{(logsPage - 1) * LOGS_PAGE_SIZE + i + 1}</td>
                      <td className="muted small">{time}</td>
                      <td><code>{displayModel(model)}</code></td>
                      <td>{tokensCell}</td>
                      <td className="muted small">{spend}</td>
                      <td className="muted small">{duration}</td>
                      <td className="muted small">{callType}</td>
                      <td>{asStr(pick(r, 'request_id')) || '—'}</td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        )}
      </div>

      <p className="muted small pricing-hint">
        Tokens: total token usage — <code>p</code> = prompt tokens, <code>c</code> = completion tokens
        (contoh: <code>149,930 (p 148,646 / c 1,284)</code>).
      </p>

      {detailModel != null &&
        (() => {
          const hr = modelHealth[detailModel]
          return (
            <div className="modal-overlay" onClick={() => setDetailModel(null)}>
              <div className="modal" onClick={(e) => e.stopPropagation()}>
                <h3>Model health — {displayModel(detailModel)}</h3>
                <div>
                  <div>
                    model: <code>{displayModel(detailModel)}</code>{' '}
                    <span className="muted small">({detailModel})</span>
                  </div>
                  {hr ? (
                    hr.error ? (
                      <div className="error">{hr.error}</div>
                    ) : (
                      <pre className="health-pre">{JSON.stringify(hr.body, null, 2)}</pre>
                    )
                  ) : (
                    <div className="muted small">Belum dicek</div>
                  )}
                </div>
                <div className="modal-actions">
                  <button className="btn-small" onClick={() => setDetailModel(null)}>
                    Close
                  </button>
                </div>
              </div>
            </div>
          )
        })()}
    </section>
  )
}
