import { useEffect, useState } from 'react'

type ModelsResponse = {
  configured: boolean
  models: string[]
  error?: string
}

export default function ModelsView() {
  const [key, setKey] = useState(() => localStorage.getItem('aci-aigateway-key') ?? '')
  const [keyInput, setKeyInput] = useState('')
  const [models, setModels] = useState<string[] | null>(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')
  const [keyVer, setKeyVer] = useState(0)

  useEffect(() => {
    const controller = new AbortController()
    const stored = localStorage.getItem('aci-aigateway-key') ?? ''
    setKey(stored)
    if (!stored) {
      setModels(null)
      setError('')
      setLoading(false)
      return () => controller.abort()
    }
    setLoading(true)
    fetch('api/aigateway/models', {
      signal: controller.signal,
      headers: { Authorization: 'Bearer ' + stored },
    })
      .then((r) => {
        if (!r.ok) throw new Error(`aigateway models: HTTP ${r.status}`)
        return r.json() as Promise<ModelsResponse>
      })
      .then((d) => {
        setModels(d.models ?? [])
        setError(d.error ?? '')
      })
      .catch((e: Error) => {
        if (e.name !== 'AbortError') setError(e.message)
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false)
      })
    return () => controller.abort()
  }, [keyVer])

  function saveKey() {
    const v = keyInput.trim()
    if (v) localStorage.setItem('aci-aigateway-key', v)
    else localStorage.removeItem('aci-aigateway-key')
    setKeyInput('')
    setKeyVer((n) => n + 1)
  }

  if (!key) {
    return (
      <section className="panel">
        <div className="panel-head"><h2>Models</h2></div>
        <p className="muted small">
          Enter your AIGateway (<code>http://10.30.103.19:4000/v1</code>) API key to list the models it can access. Stored locally in your browser.
        </p>
        <div style={{ display: 'flex', alignItems: 'center', gap: 8, marginTop: 8 }}>
          <input
            type="password"
            placeholder="sk-…"
            style={{ width: 260, boxSizing: 'border-box' }}
            value={keyInput}
            onChange={(e) => setKeyInput(e.target.value)}
            onKeyDown={(e) => { if (e.key === 'Enter') saveKey() }}
          />
          <button className="btn-small" onClick={saveKey}>Save</button>
        </div>
      </section>
    )
  }

  return (
    <section className="panel">
      <div className="panel-head">
        <h2>Models</h2>
        <span className="muted">{loading ? 'Loading…' : `${models?.length ?? 0} models`}</span>
      </div>
      {error && <div className="error-banner">Could not load models: {error}</div>}
      {!error && (
        <div className="table-wrap">
          <table className="pricing-table">
            <thead>
              <tr><th className="idx">No.</th><th>Model</th></tr>
            </thead>
            <tbody>
              {(models ?? []).map((m, i) => (
                <tr key={m}>
                  <td className="idx">{i + 1}</td>
                  <td><code>{m}</code></td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <p className="muted small pricing-hint">
        Models the AIGateway returns for the stored key via <code>/v1/models</code> (OpenAI-compatible).
      </p>
    </section>
  )
}
