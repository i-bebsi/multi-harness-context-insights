import { useEffect, useState, type ReactNode } from 'react'
import { infoContent, type Block, type Inline, type Rich } from './info-istilah.generated'

// Render inline nodes produced by the .md converter: text (with the dynamic
// {{version}} placeholder substituted) / b / code / em.
function renderInline(inlines: Inline[], version?: string | null): ReactNode[] {
  return inlines.map((seg, i) => {
    let v = seg.v
    if (seg.t === 'text' && v.includes('{{version}}')) {
      v = v.replace(
        /\s*·\s*Versi\s*\{\{version\}\}/,
        version != null && version !== '' ? `· Versi ${version}` : '',
      )
    }
    switch (seg.t) {
      case 'b':
        return <strong key={i}>{v}</strong>
      case 'code':
        return <code key={i}>{v}</code>
      case 'em':
        return <em key={i}>{v}</em>
      case 'link':
        return <a key={i} href={seg.href} target="_blank" rel="noopener noreferrer">{v}</a>
      default:
        return v
    }
  })
}

function renderBlock(b: Block, key: number, version?: string | null): ReactNode {
  switch (b.kind) {
    case 'p':
      return <p className="info-desc" key={key}>{renderInline(b.inlines, version)}</p>
    case 'ul':
      return (
        <ul className="info-list" key={key}>
          {b.items.map((it, i) => (
            <li key={i}>{renderInline(it, version)}</li>
          ))}
        </ul>
      )
    case 'ol':
      return (
        <ol className="info-list" key={key}>
          {b.items.map((it, i) => (
            <li key={i}>{renderInline(it, version)}</li>
          ))}
        </ol>
      )
    case 'table':
      return (
        <div className="info-block" key={key}>
          <table className="info-table">
            <tbody>
              {b.rows.map((r, i) => (
                <tr key={i}>
                  <th>{renderInline(r.term, version)}</th>
                  <td>{renderInline(r.desc, version)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )
    case 'h3':
      return <h3 className="info-subhead" key={key}>{renderInline(b.text, version)}</h3>
  }
}

export default function InfoModal({ onClose }: { onClose: () => void }) {
  const [version, setVersion] = useState<string | null>(null)

  useEffect(() => {
    let alive = true
    fetch('api/version')
      .then((r) => (r.ok ? r.json() : Promise.reject(new Error(`HTTP ${r.status}`))))
      .then((d: { version?: string }) => {
        if (alive) setVersion(d.version ?? null)
      })
      .catch(() => {
        if (alive) setVersion(null)
      })
    return () => {
      alive = false
    }
  }, [])

  return (
    <div className="modal-overlay" onClick={onClose}>
      <div className="modal info-modal" onClick={(e) => e.stopPropagation()}>
        <div className="info-head">
          <div>
            <h3>{infoContent.title}</h3>
            <p className="muted small">{renderInline(infoContent.intro, version)}</p>
          </div>
          <button className="btn-small" onClick={onClose}>
            ✕
          </button>
        </div>

        <div className="info-body">
          {infoContent.sections.map((s, i) => (
            <section className="info-section" key={i}>
              <h4>{s.heading}</h4>
              {s.blocks.map((b, j) => renderBlock(b, j, version))}
            </section>
          ))}
        </div>

        <div className="info-foot">
          <span className="muted small">{renderInline(infoContent.footer)}</span>
        </div>
      </div>
    </div>
  )
}
