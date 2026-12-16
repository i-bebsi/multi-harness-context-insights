export type DonutSegment = { label: string; value: number; color: string; sub?: string }

// Donut renders an SVG ring chart without a chart library. Negative values
// are treated as 0; a zero total renders only the track.
export default function Donut({
  segments, size = 120, thickness = 14, center, sub,
}: {
  segments: DonutSegment[]
  size?: number
  thickness?: number
  center?: string
  sub?: string
}) {
  const total = segments.reduce((a, s) => a + Math.max(0, s.value), 0)
  const r = (size - thickness) / 2
  const c = 2 * Math.PI * r
  let offset = 0
  return (
    <div className="donut-wrap" style={{ width: size, height: size }}>
      <svg width={size} height={size} viewBox={`0 0 ${size} ${size}`} role="img" aria-label="donut chart">
        <circle cx={size / 2} cy={size / 2} r={r} fill="none" stroke="var(--track)" strokeWidth={thickness} />
        {total > 0 &&
          segments.map((s) => {
            const len = (Math.max(0, s.value) / total) * c
            const el = (
              <circle
                key={s.label}
                cx={size / 2}
                cy={size / 2}
                r={r}
                fill="none"
                stroke={s.color}
                strokeWidth={thickness}
                strokeDasharray={`${len} ${c - len}`}
                strokeDashoffset={-offset}
                transform={`rotate(-90 ${size / 2} ${size / 2})`}
              />
            )
            offset += len
            return el
          })}
      </svg>
      {(center || sub) && (
        <div className="donut-center">
          {center && <strong>{center}</strong>}
          {sub && <span>{sub}</span>}
        </div>
      )}
    </div>
  )
}
