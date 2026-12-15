import { Fragment, useEffect, useState, type CSSProperties, type ReactNode } from 'react'
import { fmtCost2, fmtDuration, fmtInt, fmtPct, fmtPrice } from './format'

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
const trunc = (s: string, n = 140) => (s.length > n ? s.slice(0, n) + '…' : s)
const cellVal = (v: unknown, n = 140): string => {
  if (v == null) return '—'
  if (typeof v === 'string') return trunc(v.trim() === '' ? '—' : v, n)
  if (typeof v === 'number' || typeof v === 'boolean') return String(v)
  try {
    return trunc(JSON.stringify(v), n)
  } catch {
    return trunc(String(v), n)
  }
}
const detailPre: CSSProperties = {
  whiteSpace: 'pre-wrap',
  wordBreak: 'break-word',
  margin: '4px 0',
  maxHeight: 420,
  overflow: 'auto',
}
const MAX_DETAIL = 20000
function renderContent(v: unknown): ReactNode {
  const cap = (s: string) => (s.length > MAX_DETAIL ? s.slice(0, MAX_DETAIL) + '\n… (terpotong)' : s)
  if (v == null) return <em style={{ opacity: 0.7 }}>— (tidak ada)</em>
  if (typeof v === 'string') {
    const s = v.trim()
    if (!s) return <em style={{ opacity: 0.7 }}>— (kosong)</em>
    try {
      return <pre style={detailPre}>{cap(JSON.stringify(JSON.parse(s), null, 2))}</pre>
    } catch {
      return <pre style={detailPre}>{cap(s)}</pre>
    }
  }
  if (Array.isArray(v)) {
    if (v.length === 0) return <em style={{ opacity: 0.7 }}>— (kosong)</em>
    return (
      <div style={detailPre}>
        {v.map((m, idx) => {
          if (m && typeof m === 'object') {
            const mm = m as Record<string, unknown>
            const role = (mm.role ?? mm.from ?? '') as string | undefined
            const content = mm.content ?? mm.text ?? mm.message
            return (
              <div key={idx} style={{ margin: '4px 0' }}>
                {role ? <strong>{role}: </strong> : null}
                {renderContent(content ?? mm)}
              </div>
            )
          }
          return <div key={idx}>{renderContent(m)}</div>
        })}
      </div>
    )
  }
  if (typeof v === 'object') {
    const o = v as Record<string, unknown>
    const choices = o.choices as unknown[] | undefined
    if (Array.isArray(choices) && choices.length > 0) {
      const c = choices[0] as Record<string, unknown>
      const msg = (c.message ?? c.text) as unknown
      if (msg && typeof msg === 'object') {
        const mm = msg as Record<string, unknown>
        return <pre style={detailPre}>{cap(JSON.stringify(mm.content ?? mm, null, 2))}</pre>
      }
      if (typeof c.text === 'string') return <pre style={detailPre}>{cap(c.text)}</pre>
    }
    if (typeof o.content === 'string') return <pre style={detailPre}>{cap(o.content)}</pre>
    return <pre style={detailPre}>{cap(JSON.stringify(v, null, 2))}</pre>
  }
  return <code>{String(v)}</code>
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

function Kpi({ label, value, sub, subClass }: { label: string; value: ReactNode; sub?: ReactNode; subClass?: string }) {
  return (
    <div className="kpi">
      <div className="kpi-label">{label}</div>
      <strong>{value}</strong>
      {sub != null && <div className={`kpi-sub ${subClass ?? ''}`.trim()}>{sub}</div>}
    </div>
  )
}

export default function ModelsView() {
  const [key, setKey] = useState(() => localStorage.getItem('aci-aigateway-key') ?? '')
  const [keyInput, setKeyInput] = useState('')
  const [keyVer, setKeyVer] = useState(0)

  const [models, setModels] = useState<string[] | null>(null)
  const [modelsLoading, setModelsLoading] = useState(false)
  const [modelsError, setModelsError] = useState('')

  const [info, setInfo] = useState<KeyInfoFull | null>(null)
  const [infoLoading, setInfoLoading] = useState(false)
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
  const [expanded, setExpanded] = useState<number | null>(null)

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
      setInfoLoading(false)
      setHealthOk(null)
      setHealthError('')
      setProxyOk(null)
      setProxyError('')
      setLogs([])
      setLogsError('')
      setLogsLoading(false)
      setLogsPage(1)
      setLogsPages(null)
      return () => controller.abort()
    }
    setModelsLoading(true)
    setInfoLoading(true)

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
      })
      .catch((e: Error) => {
        if (e.name !== 'AbortError') {
          setInfo(null)
          setInfoError(e.message)
        }
      })
      .finally(() => {
        if (!controller.signal.aborted) setInfoLoading(false)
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
    fetch('api/aigateway/logs?page=' + logsPage + '&page_size=20', {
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
  }, [keyVer, logsPage])

  useEffect(() => {
    setExpanded(null)
  }, [logsPage])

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
  const healthText = healthOk === true ? 'healthy' : healthOk === false ? 'unavailable' : '—'
  const proxyText = proxyOk === true ? 'proxy up' : proxyOk === false ? 'proxy down' : 'proxy …'
  const healthSub =
    (healthOk === false
      ? healthError.includes('403')
        ? 'key needs allowed_routes for /key/health'
        : healthError
      : 'via /key/health (POST)') +
    ` · ${proxyText}${proxyOk === false ? ` (${proxyError})` : ''}`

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
        <h2>Models</h2>
        <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
          <span className="muted">{modelsLoading ? 'Loading…' : `${models?.length ?? 0} models`}</span>
          <button className="btn-small" onClick={() => setKeyVer((n) => n + 1)}>
            Refresh
          </button>
        </div>
      </div>

      <div className="v2-kpis" style={{ margin: '0.75rem 0' }}>
        <Kpi
          label="API Key"
          value={info?.key_alias || info?.key_name || '—'}
          sub={info ? `spend ${fmtCost2(info.spend)} / max ${fmtPrice(info.max_budget)}` : infoLoading ? 'loading…' : 'key info'}
        />
        <Kpi
          label="Budget used"
          value={info && info.max_budget > 0 ? fmtPct(pct) : '—'}
          sub={
            info
              ? info.max_budget > 0
                ? `${info.budget_duration ? 'window ' + info.budget_duration : ''}${info.budget_reset_at ? ' · reset ' + info.budget_reset_at : ''}`
                : 'no max budget'
              : 'loading…'
          }
          subClass={budgetLevel || undefined}
        />
        <Kpi label="Key health" value={healthText} sub={healthSub} />
        <Kpi
          label="Usage"
          value={fmtInt(info?.requests ?? 0)}
          sub={info ? `${perModel.length} model(s) with budget usage` : 'loading…'}
        />
      </div>

      {(infoError || healthError || proxyOk === false || modelsError) && (
        <div className="error-banner">
          {infoError && <div>Key info: {infoError}</div>}
          {healthError && <div>Key health: {healthError}</div>}
          {proxyOk === false && <div>Proxy readiness: {proxyError}</div>}
          {modelsError && <div>Models: {modelsError}</div>}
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

      <div className="table-wrap">
        <table className="pricing-table">
          <thead>
            <tr>
              <th className="idx">No.</th>
              <th>Model</th>
            </tr>
          </thead>
          <tbody>
            {(models ?? []).map((m, i) => (
              <tr key={m}>
                <td className="idx">{i + 1}</td>
                <td>
                  <code>{m}</code>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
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
              disabled={logsLoading || (logsPages != null && logsPage >= logsPages) || (logsPages == null && logs.length < 20)}
            >
              Next
            </button>
          </div>
        </div>
        {logsError && <div className="error-banner">Logs: {logsError}</div>}
        {logsLoading && logs.length === 0 && <p className="muted small">Loading logs…</p>}
        {!logsLoading && logs.length === 0 && !logsError && <p className="muted small">No spend logs yet.</p>}
        {logs.length > 0 && (
          <div className="table-wrap">
            <table className="pricing-table">
              <thead>
                <tr>
                  <th>Request ID</th>
                  <th>Model</th>
                  <th>Call type</th>
                  <th>Tokens</th>
                  <th>Spend</th>
                  <th>Time</th>
                  <th>Duration</th>
                  <th>Metadata</th>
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
                  const open = expanded === i
                  return (
                    <Fragment key={i}>
                      <tr onClick={() => setExpanded(open ? null : i)} style={{ cursor: 'pointer' }}>
                        <td>
                          {asStr(pick(r, 'request_id')) || '—'}{' '}
                          <span className="muted">{open ? '▾' : '▸'}</span>
                        </td>
                        <td><code>{model}</code></td>
                        <td className="muted small">{callType}</td>
                        <td>{tokensCell}</td>
                        <td className="muted small">{spend}</td>
                        <td className="muted small">{time}</td>
                        <td className="muted small">{duration}</td>
                        <td className="muted small">{cellVal(pick(r, 'metadata'), 160)}</td>
                      </tr>
                      {open && (
                        <tr>
                          <td colSpan={8} style={{ background: 'rgba(127,127,127,0.06)' }}>
                            <div style={{ margin: '4px 0' }}>
                              <strong>Prompt / messages:</strong>
                              {renderContent(pick(r, 'messages'))}
                            </div>
                            <div style={{ margin: '8px 0 4px' }}>
                              <strong>Response:</strong>
                              {renderContent(pick(r, 'response'))}
                            </div>
                          </td>
                        </tr>
                      )}
                    </Fragment>
                  )
                })}
              </tbody>
            </table>
          </div>
        )}
      </div>

      <p className="muted small pricing-hint">
        Key info via <code>/key/info</code>; key health via <code>POST /key/health</code>; proxy readiness via{' '}
        <code>/health/readiness</code> (no key); usage via <code>/key/info</code> (per-model budget usage); logs via{' '}
        <code>/spend/logs</code> (v1, filtered by api_key). For paged logs use <code>/spend/logs/v2</code> (add to{' '}
        <code>allowed_routes</code>). A key not allowed a route gets 403 — add it to <code>allowed_routes</code> (or use a{' '}
        <code>proxy_admin</code> key).
      </p>
    </section>
  )
}
