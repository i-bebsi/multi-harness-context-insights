import { useEffect, useState, type ReactNode } from 'react'
import { fmtCost2, fmtInt, fmtPct, fmtPrice } from './format'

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
  const [logsLoading, setLogsLoading] = useState(false)
  const [logsError, setLogsError] = useState('')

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
      return () => controller.abort()
    }
    setModelsLoading(true)
    setInfoLoading(true)

    // models
    fetch('api/aigateway/models', {
      signal: controller.signal,
      headers: { Authorization: 'Bearer ' + stored },
    })
      .then((r) => {
        if (!r.ok) throw new Error(`models: HTTP ${r.status}`)
        return r.json() as Promise<ModelsResponse>
      })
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
      .then((r) => {
        if (!r.ok) throw new Error(`keyinfo: HTTP ${r.status}`)
        return r.json() as Promise<KeyInfoFull>
      })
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

    // key health (/key/health) — 200 = healthy, 403/other = not allowed/unavailable
    fetch('api/aigateway/health', {
      signal: controller.signal,
      headers: { Authorization: 'Bearer ' + stored },
    })
      .then((r) => {
        if (!r.ok) throw new Error(`health: HTTP ${r.status}`)
        setHealthOk(true)
        setHealthError('')
      })
      .catch((e: Error) => {
        if (e.name !== 'AbortError') {
          setHealthOk(false)
          setHealthError(e.message)
        }
      })

    // spend logs (/spend/logs) with paging
    setLogsLoading(true)
    fetch('api/aigateway/logs?limit=20&page=' + logsPage, {
      signal: controller.signal,
      headers: { Authorization: 'Bearer ' + stored },
    })
      .then((r) => {
        if (!r.ok) throw new Error(`logs: HTTP ${r.status}`)
        return r.json()
      })
      .then((d) => {
        const rows = Array.isArray(d) ? d : (d?.data ?? d?.logs ?? [])
        setLogs(Array.isArray(rows) ? rows : [])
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
      .then((r) => {
        if (!r.ok) throw new Error(`proxyhealth: HTTP ${r.status}`)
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
      : 'via /key/health') +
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
              {logsLoading ? ' …' : ''}
            </span>
            <button className="btn-small" onClick={() => setLogsPage((p) => p + 1)} disabled={logsLoading || logs.length < 20}>
              Next
            </button>
          </div>
        </div>
        {logsError && <div className="error-banner">Logs: {logsError}</div>}
        {logsLoading && logs.length === 0 && <p className="muted small">Loading logs…</p>}
        {!logsLoading && logs.length === 0 && !logsError && <p className="muted small">No spend logs on this page.</p>}
        {logs.length > 0 && (
          <div className="table-wrap">
            <table className="pricing-table">
              <thead>
                <tr>
                  <th>Model</th>
                  <th>Tokens</th>
                  <th>Cost</th>
                  <th>Time</th>
                </tr>
              </thead>
              <tbody>
                {logs.map((r, i) => {
                  const model = asStr(pick(r, 'model', 'model_name')) || '—'
                  const cost = asNum(pick(r, 'cost', 'total_cost', 'spend'))
                  const tok =
                    asNum(pick(r, 'total_tokens')) ||
                    asNum(pick(r, 'completion_tokens')) + asNum(pick(r, 'prompt_tokens'))
                  const raw = pick(r, 'created_at', 'start_time', 'end_time')
                  const time =
                    raw == null || raw === ''
                      ? '—'
                      : typeof raw === 'number'
                        ? new Date(raw * 1000).toLocaleString()
                        : asStr(raw)
                  return (
                    <tr key={i}>
                      <td>
                        <code>{model}</code>
                      </td>
                      <td>{fmtInt(tok)}</td>
                      <td>{fmtCost2(cost)}</td>
                      <td className="muted small">{time}</td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        )}
      </div>

      <p className="muted small pricing-hint">
        Info/health via <code>/key/info</code> + <code>/key/health</code>; usage via <code>/key/info</code>
        (per-model budget usage); logs via <code>/spend/logs</code> (relayed). A key not allowed a route gets
        403 — add it to <code>allowed_routes</code> (or use a <code>proxy_admin</code> key). Proxy readiness
        (<code>/health/readiness</code>) is not shown (would need a backend relay to avoid CORS).
      </p>
    </section>
  )
}
