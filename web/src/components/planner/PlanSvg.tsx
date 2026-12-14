// Reusable SVG renderer for a visual space plan: used both for live card
// thumbnails and inside the interactive PlanEditor canvas.
import React from 'react'
import type { Device, Kind } from '../../lib/types'
import { cardReadings, fmtReading, kindOf } from '../../lib/devices'
import {
  blueprintOf,
  conePath,
  coverageHandlePos,
  fmtArea,
  fmtLen,
  linkGeometry,
  linkKindOf,
  polygonAreaCm2,
  polygonCenter,
  zonePresetOf,
  type BarrierKind,
  type LinkKind,
  type PlanData,
  type PlanNode,
  type PlanUnit,
  type Pt,
  type ViewTransform,
} from '../../lib/planner'

export type Sel =
  | { kind: 'zone'; id: string }
  | { kind: 'barrier'; id: string }
  | { kind: 'node'; id: string }
  | { kind: 'link'; id: string }
  | { kind: 'label'; id: string }

export interface PlanDraft {
  kind: 'rect' | 'poly' | 'barrier' | 'link'
  pts: Pt[]
  cur?: Pt
  fromNodeId?: string
  barrierKind?: BarrierKind
  linkKind?: LinkKind
}

// Subset of 24x24 icon paths used directly inside SVG device pins (no nested <svg> layout issues).
const PIN_PATH: Record<string, string> = {
  'alarm-clock': 'M12 21a8 8 0 1 0 0-16 8 8 0 0 0 0 16zM12 9v4l2 2M5 3L2 6M22 6l-3-3',
  thermometer: 'M14 14.76V3.5a2.5 2.5 0 0 0-5 0v11.26a4.5 4.5 0 1 0 5 0z',
  wind: 'M9.59 4.59A2 2 0 1 1 11 8H2M12.59 19.41A2 2 0 1 0 14 16H2M17.73 7.73A2.5 2.5 0 1 1 19.5 12H2',
  activity: 'M22 12h-4l-3 9L9 3l-3 9H2',
  door: 'M3 21h18M6 21V4a1 1 0 0 1 1-1h10a1 1 0 0 1 1 1v17M14 12h.01',
  droplet: 'M12 2.7l5.7 5.7a8 8 0 1 1-11.3 0z',
  circle: 'M12 20a8 8 0 1 0 0-16 8 8 0 0 0 0 16zM12 15a3 3 0 1 0 0-6 3 3 0 0 0 0 6z',
  plug: 'M12 22v-5M9 8V2M15 8V2M18 8v5a4 4 0 0 1-4 4h-4a4 4 0 0 1-4-4V8z',
  camera: 'M23 19a2 2 0 0 1-2 2H3a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h4l2-3h6l2 3h4a2 2 0 0 1 2 2zM12 17a4 4 0 1 0 0-8 4 4 0 0 0 0 8z',
  lightbulb: 'M9 18h6M10 22h4M12 2a7 7 0 0 0-4 12.7V17h8v-2.3A7 7 0 0 0 12 2z',
  sprout: 'M7 20h10M10 20c5.5-2.5.8-6.4 3-10M9.5 9.4c1.1.8 1.8 2.2 2.3 3.7-2 .4-3.5.4-4.8-.3-1.2-.6-2.3-1.9-3-4.2 2.8-.5 4.4 0 5.5.8z',
  shield: 'M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z',
  wifi: 'M5 12.55a11 11 0 0 1 14.08 0M1.42 9a16 16 0 0 1 21.16 0M8.53 16.11a6 6 0 0 1 6.95 0M12 20h.01',
  server: 'M2 3h20v8H2zM2 13h20v8H2zM6 7h.01M6 17h.01',
  zap: 'M13 2L3 14h9l-1 8 10-12h-9l1-8z',
  sliders: 'M4 21v-7M4 10V3M12 21v-9M12 8V3M20 21v-5M20 12V3M1 14h6M9 8h6M17 16h6',
  cpu: 'M9 3v2M15 3v2M9 19v2M15 19v2M3 9h2M3 15h2M19 9h2M19 15h2M7 5h10a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2z',
}

function primaryReading(dev: Device | undefined, kinds: Kind[] | null): string {
  if (!dev || dev.state === 'new') return ''
  const k = kindOf(kinds, dev.kind)
  const defs = cardReadings(k)
  for (const r of defs) {
    const v = dev.readings?.[r.key]
    if (v !== undefined && v !== null && v !== '') {
      return fmtReading(r, v)
    }
  }
  return ''
}

function stateDotColor(dev: Device | undefined): string {
  if (!dev) return ''
  if (dev.alerts && dev.alerts.length > 0) return '#d97706'
  if (dev.state === 'online') return '#16a34a'
  if (dev.state === 'offline') return '#dc2626'
  if (dev.state === 'asleep') return '#64748b'
  return '#94a3b8'
}

export interface PlanSvgProps {
  data: PlanData
  unit: PlanUnit
  view: ViewTransform
  width: number
  height: number
  dark: boolean
  devices?: Device[] | null
  kinds?: Kind[] | null
  sel?: Sel | null
  draft?: PlanDraft | null
  showGrid?: boolean
  showCoverage?: boolean
  showLinks?: boolean
  showReadings?: boolean
  interactive?: boolean
  linkSourceId?: string | null
  svgRef?: React.RefObject<SVGSVGElement | null>
  onPointerDown?: (e: React.PointerEvent<SVGSVGElement>) => void
  onPointerMove?: (e: React.PointerEvent<SVGSVGElement>) => void
  onPointerUp?: (e: React.PointerEvent<SVGSVGElement>) => void
  onWheel?: (e: React.WheelEvent<SVGSVGElement>) => void
  onDoubleClick?: (e: React.MouseEvent<SVGSVGElement>) => void
}

export function PlanSvg({
  data,
  unit,
  view,
  width,
  height,
  dark,
  devices,
  kinds,
  sel,
  draft,
  showGrid = true,
  showCoverage = true,
  showLinks = true,
  showReadings = true,
  interactive = true,
  linkSourceId = null,
  svgRef,
  onPointerDown,
  onPointerMove,
  onPointerUp,
  onWheel,
  onDoubleClick,
}: PlanSvgProps) {
  const devMap = new Map<number, Device>()
  for (const d of devices || []) devMap.set(d.id, d)
  const nodeMap = new Map<string, PlanNode>()
  for (const n of data.nodes) nodeMap.set(n.id, n)

  // Scale-invariant visual sizing so pins and text stay crisp at any zoom.
  const inv = 1 / Math.max(0.12, view.k)
  const pinR = interactive ? Math.min(34, Math.max(15, 19 * inv)) : Math.min(28, Math.max(14, 16 * inv))
  const fontBase = Math.min(24, Math.max(10, 12 * inv))
  const handleR = Math.min(18, Math.max(6, 7 * inv))

  // Compute grid lines covering the visible world viewport
  const gridLines: { x1: number; y1: number; x2: number; y2: number; major: boolean }[] = []
  if (showGrid && width > 20 && height > 20) {
    const minX = -view.tx / view.k
    const minY = -view.ty / view.k
    const maxX = (width - view.tx) / view.k
    const maxY = (height - view.ty) / view.k
    const majorStep = unit === 'ft' ? 304.8 : 200 // 2m or 10ft
    const minorStep = unit === 'ft' ? 152.4 : 100 // 1m or 5ft
    const showMinor = minorStep * view.k >= 16
    const step = showMinor ? minorStep : majorStep
    if (step * view.k >= 10) {
      const sx0 = Math.floor(minX / step) * step
      const sy0 = Math.floor(minY / step) * step
      for (let x = sx0; x <= maxX; x += step) {
        const major = Math.abs(Math.round(x / majorStep) * majorStep - x) < 1
        gridLines.push({ x1: x, y1: minY, x2: x, y2: maxY, major })
      }
      for (let y = sy0; y <= maxY; y += step) {
        const major = Math.abs(Math.round(y / majorStep) * majorStep - y) < 1
        gridLines.push({ x1: minX, y1: y, x2: maxX, y2: y, major })
      }
    }
  }

  // Pair counts so parallel/reverse links bow opposite ways cleanly
  const pairIndex = new Map<string, number>()

  return (
    <svg
      ref={svgRef}
      width={width}
      height={height}
      viewBox={`0 0 ${Math.max(1, width)} ${Math.max(1, height)}`}
      className="pl-svg"
      onPointerDown={onPointerDown}
      onPointerMove={onPointerMove}
      onPointerUp={onPointerUp}
      onPointerCancel={onPointerUp}
      onWheel={onWheel}
      onDoubleClick={onDoubleClick}
    >
      <g transform={`translate(${view.tx}, ${view.ty}) scale(${view.k})`}>
        {/* 1. Background grid */}
        {showGrid && (
          <g className="pl-grid" pointerEvents="none">
            {gridLines.map((g, i) => (
              <line key={i} x1={g.x1} y1={g.y1} x2={g.x2} y2={g.y2} className={g.major ? 'gl major' : 'gl'} />
            ))}
          </g>
        )}

        {/* 2. Optional background trace image */}
        {data.underlay?.src && (
          <image
            href={data.underlay.src}
            x={data.underlay.x}
            y={data.underlay.y}
            width={data.underlay.w}
            height={data.underlay.h}
            opacity={data.underlay.opacity}
            preserveAspectRatio="xMidYMid meet"
            data-k={interactive && !data.underlay.locked ? 'underlay' : undefined}
            data-id="underlay"
            style={{ pointerEvents: interactive && !data.underlay.locked ? 'auto' : 'none' }}
          />
        )}

        {/* 3. Zones (rooms, lawns, patios, garden beds, driveways) */}
        <g className="pl-zones">
          {data.zones.map(z => {
            const pr = zonePresetOf(z.preset)
            const fill = z.color || (dark ? pr.fillDark : pr.fillLight)
            const stroke = dark ? pr.strokeDark : pr.strokeLight
            const isSel = sel?.kind === 'zone' && sel.id === z.id
            const ptsStr = z.points.map(p => `${p.x},${p.y}`).join(' ')
            const c = polygonCenter(z.points)
            const area = polygonAreaCm2(z.points)
            return (
              <g key={z.id}>
                <polygon
                  points={ptsStr}
                  fill={fill}
                  fillOpacity={data.underlay?.src ? 0.72 : 0.92}
                  stroke={isSel ? 'var(--accent)' : stroke}
                  strokeWidth={isSel ? 2.5 : 1.75}
                  vectorEffect="non-scaling-stroke"
                  data-k="zone"
                  data-id={z.id}
                  className={interactive ? 'pl-hit-zone' : undefined}
                />
                {z.name && (
                  <g pointerEvents="none">
                    <text
                      x={c.x}
                      y={c.y - (interactive ? fontBase * 0.2 : 0)}
                      textAnchor="middle"
                      dominantBaseline="central"
                      fontSize={fontBase * 1.05}
                      fontWeight={600}
                      fill={dark ? '#e4e4ec' : '#262630'}
                      opacity={0.9}
                    >
                      {z.name}
                    </text>
                    {interactive && area > 2000 && (
                      <text
                        x={c.x}
                        y={c.y + fontBase * 1.05}
                        textAnchor="middle"
                        dominantBaseline="central"
                        fontSize={fontBase * 0.85}
                        fill={dark ? '#9b9ba8' : '#646472'}
                      >
                        {fmtArea(area, unit)}
                      </text>
                    )}
                  </g>
                )}
                {/* Edge lengths + draggable vertex handles when zone selected */}
                {interactive && isSel && z.points.map((p, i) => {
                  const next = z.points[(i + 1) % z.points.length]
                  const edgeLen = Math.hypot(next.x - p.x, next.y - p.y)
                  const mx = (p.x + next.x) / 2
                  const my = (p.y + next.y) / 2
                  return (
                    <g key={i}>
                      {edgeLen > 30 && (
                        <text
                          x={mx}
                          y={my - fontBase * 0.55}
                          textAnchor="middle"
                          fontSize={fontBase * 0.8}
                          fontWeight={600}
                          fill="var(--accent-ink)"
                          pointerEvents="none"
                        >
                          {fmtLen(edgeLen, unit)}
                        </text>
                      )}
                      <circle
                        cx={p.x}
                        cy={p.y}
                        r={handleR}
                        fill="var(--surface)"
                        stroke="var(--accent)"
                        strokeWidth={2}
                        vectorEffect="non-scaling-stroke"
                        data-k="vertex"
                        data-id={z.id}
                        data-i={i}
                        className="pl-handle"
                      />
                    </g>
                  )
                })}
              </g>
            )
          })}
        </g>

        {/* 4. Barriers (walls, fences, hedges, doors/gates) */}
        <g className="pl-barriers">
          {data.barriers.map(b => {
            const isSel = sel?.kind === 'barrier' && sel.id === b.id
            const stroke = isSel
              ? 'var(--accent)'
              : b.kind === 'hedge'
                ? (dark ? '#4f8a4b' : '#4d7c47')
                : b.kind === 'fence'
                  ? (dark ? '#a18668' : '#8a6d4f')
                  : b.kind === 'gate'
                    ? (dark ? '#38bdf8' : '#0284c7')
                    : (dark ? '#cbd5e1' : '#334155')
            const sw = b.kind === 'hedge' ? 10 : b.kind === 'wall' ? 6 : b.kind === 'gate' ? 5 : 4
            const dash = b.kind === 'fence' ? '10 6' : b.kind === 'gate' ? '4 4' : undefined
            return (
              <g key={b.id}>
                {/* Wide invisible hit target */}
                {interactive && (
                  <line
                    x1={b.a.x} y1={b.a.y} x2={b.b.x} y2={b.b.y}
                    stroke="transparent"
                    strokeWidth={18}
                    vectorEffect="non-scaling-stroke"
                    data-k="barrier"
                    data-id={b.id}
                    className="pl-hit"
                  />
                )}
                <line
                  x1={b.a.x} y1={b.a.y} x2={b.b.x} y2={b.b.y}
                  stroke={stroke}
                  strokeWidth={sw}
                  strokeLinecap={b.kind === 'hedge' ? 'round' : 'butt'}
                  strokeDasharray={dash}
                  vectorEffect="non-scaling-stroke"
                  pointerEvents="none"
                />
                {interactive && isSel && (
                  <>
                    <circle cx={b.a.x} cy={b.a.y} r={handleR} fill="var(--surface)" stroke="var(--accent)" strokeWidth={2} vectorEffect="non-scaling-stroke" data-k="bend" data-id={b.id} data-i={0} className="pl-handle" />
                    <circle cx={b.b.x} cy={b.b.y} r={handleR} fill="var(--surface)" stroke="var(--accent)" strokeWidth={2} vectorEffect="non-scaling-stroke" data-k="bend" data-id={b.id} data-i={1} className="pl-handle" />
                  </>
                )}
              </g>
            )
          })}
        </g>

        {/* 5. Device Coverage Zones (cones & radial rings) */}
        {showCoverage && (
          <g className="pl-coverage">
            {data.nodes.map(n => {
              const cov = n.coverage
              if (!cov || cov.shape === 'none' || cov.radius <= 0) return null
              const bp = blueprintOf(n.blueprint)
              const col = cov.color || bp.color
              const isSel = sel?.kind === 'node' && sel.id === n.id
              const handle = isSel && interactive ? coverageHandlePos(n) : null
              return (
                <g key={`cov-${n.id}`}>
                  {cov.shape === 'circle' ? (
                    <circle
                      cx={n.x}
                      cy={n.y}
                      r={cov.radius}
                      fill={col}
                      fillOpacity={isSel ? 0.19 : 0.11}
                      stroke={col}
                      strokeOpacity={isSel ? 0.78 : 0.42}
                      strokeWidth={isSel ? 1.8 : 1.2}
                      strokeDasharray="6 4"
                      vectorEffect="non-scaling-stroke"
                      pointerEvents="none"
                    />
                  ) : (
                    <path
                      d={conePath(n.x, n.y, cov.radius, cov.heading ?? 90, cov.angle ?? 100)}
                      fill={col}
                      fillOpacity={isSel ? 0.24 : 0.14}
                      stroke={col}
                      strokeOpacity={isSel ? 0.85 : 0.48}
                      strokeWidth={isSel ? 1.8 : 1.2}
                      strokeDasharray={isSel ? undefined : '5 3'}
                      vectorEffect="non-scaling-stroke"
                      pointerEvents="none"
                    />
                  )}
                  {/* Interactive aim / radius drag handle */}
                  {handle && (
                    <g>
                      <line
                        x1={n.x} y1={n.y} x2={handle.x} y2={handle.y}
                        stroke={col}
                        strokeWidth={1.2}
                        strokeDasharray="3 3"
                        vectorEffect="non-scaling-stroke"
                        pointerEvents="none"
                      />
                      <circle
                        cx={handle.x}
                        cy={handle.y}
                        r={handleR * 1.15}
                        fill={col}
                        stroke="var(--surface)"
                        strokeWidth={2}
                        vectorEffect="non-scaling-stroke"
                        data-k="covhandle"
                        data-id={n.id}
                        className="pl-handle-aim"
                      >
                        <title>Drag to aim or resize coverage</title>
                      </circle>
                    </g>
                  )}
                </g>
              )
            })}
          </g>
        )}

        {/* 6. Visual Device Links (triggers, network, power, notes) */}
        {showLinks && (
          <g className="pl-links">
            {data.links.map(l => {
              const a = nodeMap.get(l.from)
              const b = nodeMap.get(l.to)
              if (!a || !b) return null
              const pairKey = [l.from, l.to].sort().join('::')
              const idx = pairIndex.get(pairKey) || 0
              pairIndex.set(pairKey, idx + 1)
              const dirSign = l.from < l.to ? 1 : -1
              const offset = idx === 0 ? 32 * dirSign : (idx % 2 === 1 ? -46 : 62) * dirSign
              const geom = linkGeometry(a, b, offset)
              const lk = linkKindOf(l.kind)
              const isSel = sel?.kind === 'link' && sel.id === l.id
              const stroke = isSel ? 'var(--accent)' : lk.color
              const arrowSize = Math.min(18, Math.max(8, 9 * inv))
              return (
                <g key={l.id}>
                  {interactive && (
                    <path
                      d={geom.d}
                      fill="none"
                      stroke="transparent"
                      strokeWidth={18}
                      vectorEffect="non-scaling-stroke"
                      data-k="link"
                      data-id={l.id}
                      className="pl-hit"
                    />
                  )}
                  <path
                    d={geom.d}
                    fill="none"
                    stroke={stroke}
                    strokeWidth={isSel ? 3 : 2.1}
                    strokeDasharray={lk.dash}
                    strokeLinecap="round"
                    vectorEffect="non-scaling-stroke"
                    pointerEvents="none"
                  />
                  {/* Directional arrowhead */}
                  <g transform={`translate(${geom.end.x}, ${geom.end.y}) rotate(${geom.angleDeg})`} pointerEvents="none">
                    <polygon
                      points={`0,0 ${-arrowSize},${-arrowSize * 0.52} ${-arrowSize},${arrowSize * 0.52}`}
                      fill={stroke}
                    />
                  </g>
                  {interactive && l.label && (
                    <g transform={`translate(${geom.mid.x}, ${geom.mid.y})`} data-k="link" data-id={l.id} className="pl-hit">
                      <rect
                        x={-(l.label.length * fontBase * 0.3 + fontBase * 0.65)}
                        y={-fontBase * 0.78}
                        width={l.label.length * fontBase * 0.6 + fontBase * 1.3}
                        height={fontBase * 1.56}
                        rx={fontBase * 0.75}
                        fill={dark ? '#1c1c22' : '#ffffff'}
                        stroke={isSel ? 'var(--accent)' : stroke}
                        strokeWidth={isSel ? 1.8 : 1.1}
                        vectorEffect="non-scaling-stroke"
                      />
                      <text
                        x={0}
                        y={0}
                        textAnchor="middle"
                        dominantBaseline="central"
                        fontSize={fontBase * 0.82}
                        fontWeight={600}
                        fill={dark ? '#e4e4ec' : '#1e293b'}
                      >
                        {l.label}
                      </text>
                    </g>
                  )}
                </g>
              )
            })}
          </g>
        )}

        {/* 7. Text Annotations / Labels */}
        <g className="pl-labels">
          {data.labels.map(lb => {
            const isSel = sel?.kind === 'label' && sel.id === lb.id
            const padX = fontBase * 0.65
            const w = Math.max(fontBase * 3, lb.text.length * fontBase * 0.56 + padX * 2)
            const h = fontBase * 1.7
            return (
              <g key={lb.id} transform={`translate(${lb.x}, ${lb.y})`} data-k="label" data-id={lb.id} className={interactive ? 'pl-hit-node' : undefined}>
                <rect
                  x={-w / 2}
                  y={-h / 2}
                  width={w}
                  height={h}
                  rx={fontBase * 0.45}
                  fill={dark ? 'rgba(24,24,27,0.88)' : 'rgba(255,255,255,0.92)'}
                  stroke={isSel ? 'var(--accent)' : (dark ? '#3f3f46' : '#cbd5e1')}
                  strokeWidth={isSel ? 2 : 1}
                  vectorEffect="non-scaling-stroke"
                />
                <text
                  x={0}
                  y={0}
                  textAnchor="middle"
                  dominantBaseline="central"
                  fontSize={fontBase * 0.88}
                  fontWeight={550}
                  fill={dark ? '#e4e4ec' : '#334155'}
                  pointerEvents="none"
                >
                  {lb.text}
                </text>
              </g>
            )
          })}
        </g>

        {/* 8. Device Nodes (connected real devices + planned/future devices) */}
        <g className="pl-nodes">
          {data.nodes.map(n => {
            const dev = n.device_id ? devMap.get(n.device_id) : undefined
            const bp = blueprintOf(dev ? dev.kind : n.blueprint)
            const name = n.label || dev?.name || bp.name
            const isSel = sel?.kind === 'node' && sel.id === n.id
            const isLinkSrc = linkSourceId === n.id
            const isPlanned = !dev && n.planned !== false
            const dotCol = stateDotColor(dev)
            const reading = interactive && showReadings ? primaryReading(dev, kinds || null) : ''
            const iconPath = PIN_PATH[bp.icon] || PIN_PATH.cpu
            const icoScale = (pinR * 1.02) / 24
            return (
              <g
                key={n.id}
                transform={`translate(${n.x}, ${n.y})`}
                data-k="node"
                data-id={n.id}
                className={interactive ? 'pl-hit-node' : undefined}
              >
                {/* Selection / link-source ring */}
                {(isSel || isLinkSrc) && (
                  <circle
                    r={pinR + 6 * inv}
                    fill="none"
                    stroke="var(--accent)"
                    strokeWidth={2.2}
                    strokeDasharray={isLinkSrc ? '4 3' : undefined}
                    vectorEffect="non-scaling-stroke"
                  />
                )}
                {/* Pin body */}
                <circle
                  r={pinR}
                  fill={dark ? '#1c1c23' : '#ffffff'}
                  stroke={isSel ? 'var(--accent)' : bp.color}
                  strokeWidth={isPlanned ? 1.8 : 2.3}
                  strokeDasharray={isPlanned ? '4 3' : undefined}
                  vectorEffect="non-scaling-stroke"
                />
                {/* Soft inner color tint */}
                <circle r={pinR * 0.82} fill={bp.color} fillOpacity={isPlanned ? 0.1 : 0.16} pointerEvents="none" />
                {/* Device icon */}
                <g transform={`translate(${-12 * icoScale}, ${-12 * icoScale}) scale(${icoScale})`} pointerEvents="none">
                  <path
                    d={iconPath}
                    fill="none"
                    stroke={bp.color}
                    strokeWidth={2}
                    strokeLinecap="round"
                    strokeLinejoin="round"
                  />
                </g>
                {/* Live state dot (top-right) for connected real devices */}
                {dev && dotCol && (
                  <circle
                    cx={pinR * 0.72}
                    cy={-pinR * 0.72}
                    r={pinR * 0.3}
                    fill={dotCol}
                    stroke={dark ? '#18181b' : '#ffffff'}
                    strokeWidth={2}
                    vectorEffect="non-scaling-stroke"
                    pointerEvents="none"
                  />
                )}
                {/* Label & optional live reading below pin */}
                {interactive && (
                  <g transform={`translate(0, ${pinR + fontBase * 0.95})`} pointerEvents="none">
                    <rect
                      x={-(Math.max(name.length, reading.length) * fontBase * 0.31 + fontBase * 0.6)}
                      y={-fontBase * 0.65}
                      width={Math.max(name.length, reading.length) * fontBase * 0.62 + fontBase * 1.2}
                      height={reading ? fontBase * 2.35 : fontBase * 1.35}
                      rx={fontBase * 0.42}
                      fill={dark ? 'rgba(20,20,25,0.88)' : 'rgba(255,255,255,0.92)'}
                      stroke={isSel ? 'var(--accent)' : (dark ? 'rgba(255,255,255,0.12)' : 'rgba(15,23,42,0.1)')}
                      strokeWidth={1}
                      vectorEffect="non-scaling-stroke"
                    />
                    <text
                      x={0}
                      y={0}
                      textAnchor="middle"
                      dominantBaseline="central"
                      fontSize={fontBase * 0.88}
                      fontWeight={600}
                      fill={dark ? '#f1f1f6' : '#17171c'}
                    >
                      {name}
                    </text>
                    {reading && (
                      <text
                        x={0}
                        y={fontBase * 1.05}
                        textAnchor="middle"
                        dominantBaseline="central"
                        fontSize={fontBase * 0.78}
                        fontWeight={600}
                        fill={bp.color}
                      >
                        {reading}
                      </text>
                    )}
                  </g>
                )}
              </g>
            )
          })}
        </g>

        {/* 9. Active drawing drafts */}
        {draft && (
          <g pointerEvents="none">
            {draft.kind === 'rect' && draft.pts.length >= 1 && draft.cur && (
              <rect
                x={Math.min(draft.pts[0].x, draft.cur.x)}
                y={Math.min(draft.pts[0].y, draft.cur.y)}
                width={Math.abs(draft.cur.x - draft.pts[0].x)}
                height={Math.abs(draft.cur.y - draft.pts[0].y)}
                className="pl-draft"
              />
            )}
            {draft.kind === 'poly' && draft.pts.length >= 1 && (
              <>
                <polyline
                  points={[...draft.pts, ...(draft.cur ? [draft.cur] : [])].map(p => `${p.x},${p.y}`).join(' ')}
                  className="pl-draft-line"
                />
                {draft.pts.map((p, i) => (
                  <circle key={i} cx={p.x} cy={p.y} r={handleR * 0.9} className="pl-draft-pt" />
                ))}
              </>
            )}
            {draft.kind === 'barrier' && draft.pts.length >= 1 && draft.cur && (
              <line
                x1={draft.pts[0].x} y1={draft.pts[0].y}
                x2={draft.cur.x} y2={draft.cur.y}
                className="pl-draft-line"
              />
            )}
            {draft.kind === 'link' && draft.pts.length >= 1 && draft.cur && (
              <line
                x1={draft.pts[0].x} y1={draft.pts[0].y}
                x2={draft.cur.x} y2={draft.cur.y}
                className="pl-draft-line"
              />
            )}
          </g>
        )}
      </g>
    </svg>
  )
}
