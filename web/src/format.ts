const pad2 = (n: number) => String(n).padStart(2, '0')

export const fmtInt = (n: number) => new Intl.NumberFormat('en-US').format(n || 0)
export const fmtTokens = (n: number) =>
  new Intl.NumberFormat('en-US', { notation: 'compact', maximumFractionDigits: 1 }).format(n || 0)
export const fmtCost = (n: number) => `$${(n || 0).toFixed(4)}`
export const fmtCost2 = (n: number) => `$${(n || 0).toFixed(2)}`
export const fmtPrice = (n: number) => {
  if (!n) return '0'
  return n.toFixed(4).replace(/0+$/, '').replace(/\.$/, '')
}
export const fmtPct = (n: number) => `${((n || 0) * 100).toFixed(1)}%`
export const fmtDate = (ts: number) => new Date(ts * 1000).toLocaleString()

// fmtDuration renders seconds as "3M05d" (>= 30 days, months+days), "1d05h"
// (>= 24h, days+hours), "1h22m" / "5m03s" / "42s".
export const fmtDuration = (seconds: number) => {
  const s = Math.max(0, Math.round(seconds || 0))
  if (s >= 30 * 86400) {
    const M = Math.floor(s / (30 * 86400))
    const d = Math.floor((s % (30 * 86400)) / 86400)
    return `${M}M${pad2(d)}d`
  }
  if (s >= 86400) {
    const d = Math.floor(s / 86400)
    const hh = Math.floor((s % 86400) / 3600)
    return `${d}d${pad2(hh)}h`
  }
  const h = Math.floor(s / 3600)
  const m = Math.floor((s % 3600) / 60)
  const sec = s % 60
  if (h > 0) return `${h}h${pad2(m)}m`
  if (m > 0) return `${m}m${pad2(sec)}s`
  return `${sec}s`
}

// rangeQuery builds the query string shared by overview, overview-v2 and sessions.
export function rangeQuery(range: string, from: string, to: string, harness: string, project: string): URLSearchParams {
  const base = new URLSearchParams()
  if (range === 'custom' && from && to) {
    base.set('range', 'custom')
    base.set('from', from)
    base.set('to', to)
  } else {
    base.set('range', range === 'custom' ? '7d' : range)
  }
  if (harness !== 'all') base.set('harness', harness)
  if (project !== 'all') base.set('project', project)
  return base
}

export function rangeLabel(range: string, from: string, to: string): string {
  if (range === 'today') return 'Today'
  if (range === '7d') return 'Last 7 days'
  if (range === '30d') return 'Last 30 days'
  if (range === 'all') return 'All time'
  if (range === 'custom' && from && to) return `Custom (${from} to ${to})`
  return 'Custom'
}

export const HARNESS_LABEL: Record<string, string> = {
  hermes: 'Hermes',
  opencode: 'OpenCode',
  'claude-code': 'Claude Code',
}

// Session is one row of the unified_sessions table as served by the API.
export type Session = {
  id: string
  harness: string
  external_session_id: string
  project_name: string
  title: string
  model: string
  started_at: number
  updated_at: number
  turns_count: number
  steps_count: number
  input_tokens: number
  output_tokens: number
  reasoning_tokens: number
  cache_read_tokens: number
  cache_write_tokens: number
  total_tokens: number
  est_cost_usd: number
  cost_source: string
  last_message_preview: string
  archived: boolean
  tool_calls?: number
  commands?: number
}

// relTime renders a Unix-seconds timestamp as a coarse relative age.
export function relTime(ts: number): string {
  const diff = Math.max(0, Date.now() / 1000 - ts)
  if (diff < 60) return 'just now'
  if (diff < 3600) return `${Math.floor(diff / 60)}m ago`
  if (diff < 86400) return `${Math.floor(diff / 3600)}h ago`
  return `${Math.floor(diff / 86400)}d ago`
}
