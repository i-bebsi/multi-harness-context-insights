import { useEffect, useState } from 'react'

type TraceSummary = {
  trace_id: string
  name?: string
  service?: string
  input_preview?: string
  start_time?: string
  duration_ms?: number
  status?: string
  llm_calls?: number
  tool_calls?: number
  error_count?: number
  input_tokens?: number
  output_tokens?: number
  models?: string[]
  spend?: number
}
type TracePage = { data?: TraceSummary[]; next_cursor?: string }
type Span = {
  span_id: string
  name?: string
  type?: string
  duration_ms?: number
  model?: string
  input_tokens?: number
  output_tokens?: number
  spend?: number
  status?: string
}
type TraceDetail = { summary?: TraceSummary; spans?: Span[]; agents?: unknown[] }
type Turn = { span_id?: string; start_time?: string; input?: string; output?: string }
type ConversationPage = { turns?: Turn[]; next_cursor?: string }

const fmtInt = (n: number) => new Intl.NumberFormat('en-US').format(n || 0)
const fmtCost2 = (n: number) => `$${(n || 0).toFixed(2)}`
const fmtDur = (ms?: number) => (ms == null ? '—' : `${Math.max(0, ms)} ms`)
const fmtTime = (iso?: string) => (iso ? new Date(iso).toLocaleString() : '—')

async function httpError(r: Response, prefix: string): Promise<Error> {
  let detail = ''
  try {
    const j = (await r.json()) as any
    const e = j && j.error
    if (typeof e === 'string') detail = e
    else if (e && typeof e === 'object') detail = e.message || e.detail || JSON.stringify(e)
    else if (j && typeof j === 'object') detail = JSON.stringify(j)
  } catch { /* body not json */ }
  let msg: string
  if (r.status === 404)
    msg = 'gateway /v1/traces not available (404) — ensure latest build and that LiteLLM exposes /v1/traces (tracing enabled); or use Spend logs with "Store Prompts in Spend Logs"'
  else if (r.status === 401 || r.status === 403)
    msg = `HTTP ${r.status} — key not allowed /v1/traces (add to allowed_routes / need proxy_admin)`
  else msg = `HTTP ${r.status}${detail ? ': ' + String(detail).slice(0, 300) : ''}`
  return new Error(prefix + ': ' + msg)
}

export default function TracesView() {
  const [key] = useState(() => localStorage.getItem('aci-aigateway-key') ?? '')
  const [range, setRange] = useState<'24h' | '7d' | '30d' | 'all'>('24h')
  const [data, setData] = useState<TracePage | null>(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')
  const [selected, setSelected] = useState<string | null>(null)
  const [detail, setDetail] = useState<TraceDetail | null>(null)
  const [conv, setConv] = useState<ConversationPage | null>(null)
  const [detailLoading, setDetailLoading] = useState(false)
  const [detailError, setDetailError] = useState('')

  const rangeMs = (r: string) => {
    const now = Date.now()
    if (r === '24h') return [now - 24 * 3600e3, now]
    if (r === '7d') return [now - 7 * 24 * 3600e3, now]
    if (r === '30d') return [now - 30 * 24 * 3600e3, now]
    return [0, now]
  }

  async function loadTraces() {
    if (!key) return
    const [start, end] = rangeMs(range)
    setLoading(true)
    setError('')
    try {
      const r = await fetch('api/aigateway/traces?start_ms=' + start + '&end_ms=' + end, {
        headers: { Authorization: 'Bearer ' + key },
      })
      if (!r.ok) throw await httpError(r, 'traces')
      setData((await r.json()) as TracePage)
    } catch (e: any) {
      if (e.name !== 'AbortError') setError(e.message)
    } finally {
      setLoading(false)
    }
  }

  async function loadDetail(traceId: string) {
    setSelected(traceId)
    setDetail(null)
    setConv(null)
    setDetailLoading(true)
    setDetailError('')
    try {
      const [d, c] = await Promise.all([
        fetch('api/aigateway/traces/' + encodeURIComponent(traceId), { headers: { Authorization: 'Bearer ' + key } }),
        fetch('api/aigateway/traces/' + encodeURIComponent(traceId) + '/conversation', {
          headers: { Authorization: 'Bearer ' + key },
        }),
      ])
      if (!d.ok) throw await httpError(d, 'detail')
      setDetail((await d.json()) as TraceDetail)
      if (c.ok) setConv((await c.json()) as ConversationPage)
    } catch (e: any) {
      if (e.name !== 'AbortError') setDetailError(e.message)
    } finally {
      setDetailLoading(false)
    }
  }

  useEffect(() => {
    loadTraces()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key, range])

  if (!key) {
    return (
      <section className="panel">
        <div className="panel-head">
          <h2>Traces</h2>
        </div>
        <p className="muted small">Enter your AIGateway API key (in Models) to view traces.</p>
      </section>
    )
  }

  return (
    <section className="panel">
      <div className="panel-head">
        <h2>Traces</h2>
        <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
          <select value={range} onChange={(e) => setRange(e.target.value as any)}>
            <option value="24h">Last 24h</option>
            <option value="7d">Last 7 days</option>
            <option value="30d">Last 30 days</option>
            <option value="all">All</option>
          </select>
          <button className="btn-small" onClick={loadTraces} disabled={loading}>
            Refresh
          </button>
        </div>
      </div>
      {error && <div className="error-banner">Traces: {error}</div>}
      {loading && !data && <p className="muted small">Loading traces…</p>}
      {!loading && data && (data.data ?? []).length === 0 && (
        <p className="muted small">
          No traces in this window. Make sure LiteLLM tracing (OTel) is enabled and your key has access to
          <code> /v1/traces</code>.
        </p>
      )}
      {data && data.data && data.data.length > 0 && (
        <div className="table-wrap">
          <table className="pricing-table">
            <thead>
              <tr>
                <th>Time</th>
                <th>Name / service</th>
                <th>Models</th>
                <th>LLM calls</th>
                <th>Tokens (in/out)</th>
                <th>Spend</th>
                <th>Duration</th>
                <th>Status</th>
              </tr>
            </thead>
            <tbody>
              {(data.data ?? []).map((t) => (
                <tr key={t.trace_id} onClick={() => loadDetail(t.trace_id)} style={{ cursor: 'pointer' }}>
                  <td className="muted small">{fmtTime(t.start_time)}</td>
                  <td>{t.name || t.service || '—'}</td>
                  <td className="muted small">{(t.models ?? []).join(', ') || '—'}</td>
                  <td>{fmtInt(t.llm_calls ?? 0)}</td>
                  <td className="muted small">
                    {fmtInt(t.input_tokens ?? 0)} / {fmtInt(t.output_tokens ?? 0)}
                  </td>
                  <td className="muted small">{fmtCost2(t.spend ?? 0)}</td>
                  <td className="muted small">{fmtDur(t.duration_ms)}</td>
                  <td className="muted small">{t.status || '—'}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      {selected && (
        <div className="panel" style={{ marginTop: '1rem' }}>
          <div className="panel-head">
            <h2>Trace {selected}</h2>
            <button className="btn-small" onClick={() => setSelected(null)}>
              Close
            </button>
          </div>
          {detailLoading && <p className="muted small">Loading detail…</p>}
          {detailError && <div className="error-banner">{detailError}</div>}
          {detail && detail.spans && detail.spans.length > 0 && (
            <div className="table-wrap">
              <table className="pricing-table">
                <thead>
                  <tr>
                    <th>Span</th>
                    <th>Type</th>
                    <th>Model</th>
                    <th>Tokens (in/out)</th>
                    <th>Spend</th>
                    <th>Duration</th>
                    <th>Status</th>
                  </tr>
                </thead>
                <tbody>
                  {detail.spans.map((s) => (
                    <tr key={s.span_id}>
                      <td>
                        <code>{s.span_id.slice(0, 16)}</code>
                      </td>
                      <td className="muted small">{s.type || '—'}</td>
                      <td className="muted small">{s.model || '—'}</td>
                      <td className="muted small">
                        {fmtInt(s.input_tokens ?? 0)} / {fmtInt(s.output_tokens ?? 0)}
                      </td>
                      <td className="muted small">{fmtCost2(s.spend ?? 0)}</td>
                      <td className="muted small">{fmtDur(s.duration_ms)}</td>
                      <td className="muted small">{s.status || '—'}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
          <div style={{ margin: '8px 0' }}>
            <strong>Conversation:</strong>
          </div>
          {conv && conv.turns && conv.turns.length > 0 ? (
            conv.turns.map((t, i) => (
              <div key={t.span_id ?? i} style={{ margin: '6px 0' }}>
                <div className="muted small">
                  {fmtTime(t.start_time)} · span {t.span_id?.slice(0, 16)}
                </div>
                <pre style={{ whiteSpace: 'pre-wrap', wordBreak: 'break-word', margin: '2px 0' }}>
                  {t.input || '—'}
                </pre>
                <pre style={{ whiteSpace: 'pre-wrap', wordBreak: 'break-word', margin: '2px 0' }}>
                  {t.output || '—'}
                </pre>
              </div>
            ))
          ) : (
            !detailLoading && <p className="muted small">No conversation turns.</p>
          )}
        </div>
      )}
    </section>
  )
}
