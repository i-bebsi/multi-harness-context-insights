import { HARNESS_LABEL, fmtCost, fmtTokens, relTime, type Session } from './format'

// SessionCard renders one recent-session card (shared by Overview v1 and v2).
const TITLE_MAX = 33
export default function SessionCard({ s }: { s: Session }) {
  const title = s.title || s.external_session_id
  const shortTitle = title.length > TITLE_MAX ? `${title.slice(0, TITLE_MAX)}…` : title
  return (
    <article className="session-card">
      <div className="card-top">
        <span className={`badge ${s.harness}`}>{HARNESS_LABEL[s.harness] ?? s.harness}</span>
        <span className="project">{s.project_name || 'no project'}</span>
      </div>
      <h3 title={title}>{shortTitle}</h3>
      <p className="preview">{s.last_message_preview || 'No message preview.'}</p>
      <div className="meta">
        <span>{relTime(s.updated_at)}</span>
        <span>
          {s.turns_count} turns · {s.steps_count} steps
        </span>
      </div>
      <div className="card-stats">
        <span>{fmtTokens(s.total_tokens)} tokens</span>
        <span>{fmtCost(s.est_cost_usd)}</span>
      </div>
      <div className="card-foot">
        <span>{s.tool_calls ?? 0} tools</span>
        <span>{s.commands ?? 0} commands</span>
        <code>{s.model || 'unknown model'}</code>
      </div>
    </article>
  )
}
