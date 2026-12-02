// Small SVG charts, no dependencies: a line/area chart with a hover readout,
// drawn at its real size.
import { useCallback, useMemo, useRef, useState } from 'react'
import { fmtDate } from '../lib/format'

export type Pt = { x: string; y: number | null; y2?: number | null }

/** The element's real width, so a chart draws 1:1 and its text and dots keep their shape. */
function useWidth(fallback: number) {
  const [w, setW] = useState(fallback)
  const ro = useRef<ResizeObserver | null>(null)
  const ref = useCallback((el: HTMLElement | null) => {
    ro.current?.disconnect()
    ro.current = null
    if (!el) return
    const measure = () => { const cw = Math.round(el.clientWidth); if (cw > 0) setW(cw) }
    measure()
    ro.current = new ResizeObserver(measure)
    ro.current.observe(el)
  }, [])
  return [ref, w] as const
}

function extent(vals: number[], pad = 0.1, zero = false): [number, number] {
  if (!vals.length) return [0, 1]
  let lo = Math.min(...vals), hi = Math.max(...vals)
  if (zero) lo = Math.min(0, lo)
  if (hi === lo) { hi = lo + (Math.abs(lo) || 1) * 0.1; lo = lo - (Math.abs(lo) || 1) * 0.1 }
  const span = hi - lo
  return [zero && lo === 0 ? 0 : lo - span * pad, hi + span * pad]
}

function nice(v: number): string {
  if (Math.abs(v) >= 1000) return `${(v / 1000).toFixed(Math.abs(v) >= 10000 ? 0 : 1)}k`
  if (Math.abs(v) >= 100) return String(Math.round(v))
  if (Math.abs(v) >= 10) return v.toFixed(1).replace(/\.0$/, '')
  return v.toFixed(2).replace(/\.?0+$/, '')
}

/** Line (or area) chart over dates. `kind` bar draws bars (summed metrics). */
export function LineChart({ points, height = 180, color = 'var(--accent)', kind = 'line', goal, goalLabel, format = nice, zero = false, avg, band, className = '', xfmt = (x: string) => fmtDate(x, false), tipfmt = (x: string) => fmtDate(x) }: {
  points: Pt[]; height?: number; color?: string; kind?: 'line' | 'bar' | 'area'; goal?: number; goalLabel?: string; format?: (v: number) => string; zero?: boolean; avg?: number
  band?: [number, number]; className?: string; xfmt?: (x: string) => string; tipfmt?: (x: string) => string
}) {
  const [ref, W] = useWidth(600)
  const [hover, setHover] = useState<number | null>(null)
  const H = height, L = 40, R = 10, T = 12, B = 24
  const vals = points.map(p => p.y).filter((v): v is number => v !== null && !Number.isNaN(v))
  const extra = [goal ?? NaN, band?.[0] ?? NaN, band?.[1] ?? NaN].filter(v => !Number.isNaN(v))
  const [lo, hi] = extent([...vals, ...extra, ...(points.map(p => p.y2).filter((v): v is number => v !== null && v !== undefined))], 0.12, zero || kind === 'bar')
  const n = points.length
  const x = (i: number) => L + (n > 1 ? (i * (W - L - R)) / (n - 1) : (W - L - R) / 2)
  const y = (v: number) => T + (1 - (v - lo) / (hi - lo)) * (H - T - B)
  const path = useMemo(() => {
    let d = '', open = false
    points.forEach((p, i) => {
      if (p.y === null || Number.isNaN(p.y)) { open = false; return }
      d += `${open ? 'L' : 'M'}${x(i).toFixed(1)},${y(p.y).toFixed(1)} `
      open = true
    })
    return d
  }, [points, lo, hi, W]) // eslint-disable-line react-hooks/exhaustive-deps
  const path2 = useMemo(() => {
    let d = '', open = false
    points.forEach((p, i) => {
      if (p.y2 === null || p.y2 === undefined) { open = false; return }
      d += `${open ? 'L' : 'M'}${x(i).toFixed(1)},${y(p.y2).toFixed(1)} `
      open = true
    })
    return d
  }, [points, lo, hi, W]) // eslint-disable-line react-hooks/exhaustive-deps
  const ticks = useMemo(() => {
    const raw = (hi - lo) / 4
    const mag = Math.pow(10, Math.floor(Math.log10(raw || 1)))
    const norm = raw / mag
    const step = (norm <= 1 ? 1 : norm <= 2 ? 2 : norm <= 2.5 ? 2.5 : norm <= 5 ? 5 : 10) * mag
    const out: number[] = []
    for (let t = Math.ceil(lo / step) * step; t <= hi + 1e-9 && out.length < 8; t += step) out.push(+t.toFixed(10))
    return out
  }, [lo, hi])
  const labelEvery = Math.max(1, Math.ceil(n / Math.max(2, Math.min(6, Math.floor((W - L - R) / 80)))))
  // x labels: every labelEvery-th point and always the last one; a label that
  // would run into the last one (or the one before it) is left out
  const xLabels: number[] = []
  {
    const width = (i: number) => xfmt(points[i].x).length * 6.6 + 12 // 11px tick text, with a gap
    const left = (i: number) => (i === 0 ? x(i) : i === n - 1 ? x(i) - width(i) : x(i) - width(i) / 2)
    const right = (i: number) => (i === 0 ? x(i) + width(i) : i === n - 1 ? x(i) : x(i) + width(i) / 2)
    for (let i = 0; i < n; i += labelEvery) {
      if (!xLabels.length || left(i) >= right(xLabels[xLabels.length - 1])) xLabels.push(i)
    }
    if (n > 1 && xLabels[xLabels.length - 1] !== n - 1) {
      while (xLabels.length && right(xLabels[xLabels.length - 1]) > left(n - 1)) xLabels.pop()
      xLabels.push(n - 1)
    }
  }
  const onMove = (e: React.MouseEvent | React.TouchEvent) => {
    const el = e.currentTarget as HTMLElement
    if (!n) return
    const rect = el.getBoundingClientRect()
    const cx = 'touches' in e ? e.touches[0].clientX : e.clientX
    const px = ((cx - rect.left) / rect.width) * W
    const i = Math.round(((px - L) / (W - L - R)) * (n - 1))
    setHover(Math.max(0, Math.min(n - 1, i)))
  }
  const hp = hover !== null ? points[hover] : null
  const barW = n > 0 ? Math.max(2, ((W - L - R) / n) * 0.7) : 4
  return (
    <div ref={ref} className={`chart ${className}`} onMouseMove={onMove} onMouseLeave={() => setHover(null)} onTouchStart={onMove} onTouchMove={onMove} onTouchEnd={() => setHover(null)}>
      <svg viewBox={`0 0 ${W} ${H}`} width={W} height={H} role="img" aria-label="Chart">
        {ticks.map((t, i) => <g key={i}><line className="grid" x1={L} x2={W - R} y1={y(t)} y2={y(t)} /><text className="tick" x={L - 6} y={y(t) + 4} textAnchor="end">{format(t)}</text></g>)}
        {band && <rect className="band" x={L} width={W - L - R} y={y(band[1])} height={Math.max(0, y(band[0]) - y(band[1]))} />}
        {goal !== undefined && <g><line className="goal" x1={L} x2={W - R} y1={y(goal)} y2={y(goal)} /><text className="goal-label" x={L + 4} y={y(goal) - 5} textAnchor="start">{goalLabel || `goal ${format(goal)}`}</text></g>}
        {avg !== undefined && <line className="avg" x1={L} x2={W - R} y1={y(avg)} y2={y(avg)} />}
        {kind === 'bar' && points.map((p, i) => p.y === null || Number.isNaN(p.y) ? null : <rect key={i} className="bar" x={x(i) - barW / 2} width={barW} y={y(Math.max(0, p.y))} height={Math.max(1, Math.abs(y(p.y) - y(0)))} fill={goal !== undefined && p.y >= goal ? color : color} opacity={goal !== undefined && p.y < goal ? 0.55 : 1} rx={2} />)}
        {kind === 'area' && path && <path className="area" d={`${path} L${x(n - 1)},${y(lo)} L${x(0)},${y(lo)} Z`} fill={color} />}
        {kind !== 'bar' && path && <path className="line" d={path} stroke={color} />}
        {kind !== 'bar' && path2 && <path className="line line2" d={path2} stroke={color} />}
        {kind !== 'bar' && n <= 60 && points.map((p, i) => p.y === null || Number.isNaN(p.y) ? null : <circle key={i} className="dot" cx={x(i)} cy={y(p.y)} r={2.6} fill={color} />)}
        {xLabels.map(i => <text key={i} className="tick" x={x(i)} y={H - 6} textAnchor={i === 0 ? 'start' : i === n - 1 ? 'end' : 'middle'}>{xfmt(points[i].x)}</text>)}
        {hp && hover !== null && <g><line className="cursor" x1={x(hover)} x2={x(hover)} y1={T} y2={H - B} />{hp.y !== null && !Number.isNaN(hp.y) && <circle cx={x(hover)} cy={y(hp.y)} r={4.5} fill={color} className="dot-hi" />}</g>}
      </svg>
      {hp && <div className="chart-tip" style={{ left: `${((x(hover!) / W) * 100).toFixed(1)}%` }}><b>{hp.y === null || Number.isNaN(hp.y) ? '—' : format(hp.y)}{hp.y2 !== null && hp.y2 !== undefined ? ` / ${format(hp.y2)}` : ''}</b><span>{tipfmt(hp.x)}</span></div>}
    </div>
  )
}
