// Visual space planner: data types, device blueprints, zone presets,
// starter templates and lightweight 2D geometry (world units = cm, 100 = 1 m).
import type { IconName } from '../components/icons'

export interface Pt { x: number; y: number }

export type PlanKind = 'home' | 'garden' | 'mixed'
export type PlanUnit = 'm' | 'ft'

export type ZonePreset =
  | 'room' | 'wet' | 'hall' | 'garage'
  | 'lawn' | 'patio' | 'garden' | 'driveway' | 'water' | 'shed'

export interface PlanZone {
  id: string
  name: string
  preset: ZonePreset
  points: Pt[]
  color?: string
}

export type BarrierKind = 'wall' | 'fence' | 'hedge' | 'gate'

export interface PlanBarrier {
  id: string
  kind: BarrierKind
  a: Pt
  b: Pt
}

export type CoverageShape = 'none' | 'cone' | 'circle'

export interface PlanCoverage {
  shape: CoverageShape
  radius: number   // cm (e.g. 500 = 5 m)
  angle?: number   // degrees for cone (15..300)
  heading?: number // degrees (0 = right, 90 = down, 180 = left, 270 = up)
  color?: string   // optional hex override
}

export interface PlanNode {
  id: string
  device_id?: number | null
  blueprint: string
  label: string
  x: number
  y: number
  planned?: boolean
  notes?: string
  coverage?: PlanCoverage
}

export type LinkKind = 'trigger' | 'network' | 'power' | 'note'

export interface PlanLink {
  id: string
  from: string
  to: string
  kind: LinkKind
  label?: string
  notes?: string
}

export interface PlanLabel {
  id: string
  text: string
  x: number
  y: number
}

export interface PlanUnderlay {
  src: string
  x: number
  y: number
  w: number
  h: number
  opacity: number
  locked?: boolean
}

export interface PlanData {
  zones: PlanZone[]
  barriers: PlanBarrier[]
  nodes: PlanNode[]
  links: PlanLink[]
  labels: PlanLabel[]
  underlay?: PlanUnderlay | null
}

export interface Plan {
  id: number
  name: string
  kind: PlanKind
  notes: string
  unit: PlanUnit
  data: PlanData
  revision: number
  created_at: string
  updated_at: string
}

export interface ViewTransform { k: number; tx: number; ty: number }

// ---- normalization ----

export function emptyPlanData(): PlanData {
  return { zones: [], barriers: [], nodes: [], links: [], labels: [], underlay: null }
}

export function normalizePlanData(raw: unknown): PlanData {
  const o = (raw && typeof raw === 'object' ? raw : {}) as Partial<PlanData>
  return {
    zones: Array.isArray(o.zones) ? o.zones.filter(z => z && Array.isArray(z.points) && z.points.length >= 3) : [],
    barriers: Array.isArray(o.barriers) ? o.barriers.filter(b => b && b.a && b.b) : [],
    nodes: Array.isArray(o.nodes) ? o.nodes.filter(n => n && typeof n.x === 'number' && typeof n.y === 'number') : [],
    links: Array.isArray(o.links) ? o.links.filter(l => l && l.from && l.to) : [],
    labels: Array.isArray(o.labels) ? o.labels.filter(l => l && typeof l.x === 'number' && typeof l.y === 'number') : [],
    underlay: o.underlay && typeof o.underlay === 'object' && o.underlay.src ? o.underlay : null,
  }
}

export function uid(prefix: string): string {
  return `${prefix}-${Math.random().toString(36).slice(2, 9)}`
}

// ---- zone presets ----

export interface ZonePresetInfo {
  id: ZonePreset
  label: string
  group: 'Indoor' | 'Outdoor'
  fillLight: string
  fillDark: string
  strokeLight: string
  strokeDark: string
}

export const ZONE_PRESETS: ZonePresetInfo[] = [
  { id: 'room', label: 'Room', group: 'Indoor', fillLight: '#f3e8d8', fillDark: '#2b2620', strokeLight: '#475569', strokeDark: '#94a3b8' },
  { id: 'wet', label: 'Kitchen / Bath', group: 'Indoor', fillLight: '#e4eff6', fillDark: '#1c2a33', strokeLight: '#475569', strokeDark: '#94a3b8' },
  { id: 'hall', label: 'Hallway', group: 'Indoor', fillLight: '#eceef2', fillDark: '#23262d', strokeLight: '#475569', strokeDark: '#94a3b8' },
  { id: 'garage', label: 'Garage', group: 'Indoor', fillLight: '#e5e7eb', fillDark: '#26282c', strokeLight: '#4b5563', strokeDark: '#9ca3af' },
  { id: 'lawn', label: 'Lawn / Yard', group: 'Outdoor', fillLight: '#dcf0d5', fillDark: '#1b2b1d', strokeLight: '#4d7c47', strokeDark: '#6ca166' },
  { id: 'patio', label: 'Patio / Deck', group: 'Outdoor', fillLight: '#efe2ce', fillDark: '#2e271e', strokeLight: '#8c7455', strokeDark: '#a68d6c' },
  { id: 'garden', label: 'Garden beds', group: 'Outdoor', fillLight: '#cde4c3', fillDark: '#1e301b', strokeLight: '#3f6e38', strokeDark: '#699c62' },
  { id: 'driveway', label: 'Driveway / Path', group: 'Outdoor', fillLight: '#e3e5e8', fillDark: '#26282e', strokeLight: '#64748b', strokeDark: '#94a3b8' },
  { id: 'water', label: 'Pool / Pond', group: 'Outdoor', fillLight: '#d2eef8', fillDark: '#162d38', strokeLight: '#0284c7', strokeDark: '#38bdf8' },
  { id: 'shed', label: 'Shed / Outbuilding', group: 'Outdoor', fillLight: '#e8ddd2', fillDark: '#2c2520', strokeLight: '#78614e', strokeDark: '#a38974' },
]

export function zonePresetOf(id: string): ZonePresetInfo {
  return ZONE_PRESETS.find(z => z.id === id) || ZONE_PRESETS[0]
}

export const BARRIER_KINDS: { id: BarrierKind; label: string; help: string }[] = [
  { id: 'wall', label: 'Wall', help: 'Solid interior or exterior wall' },
  { id: 'fence', label: 'Fence', help: 'Yard or garden boundary fence' },
  { id: 'hedge', label: 'Hedge', help: 'Shrubs or green border' },
  { id: 'gate', label: 'Door / Gate', help: 'Entry door or driveway gate' },
]

export const LINK_KINDS: { id: LinkKind; label: string; color: string; dash?: string; help: string }[] = [
  { id: 'trigger', label: 'Command / Rule', color: '#0369a1', help: 'One device triggers or controls another' },
  { id: 'network', label: 'Network / WiFi', color: '#0d9488', dash: '7 4', help: 'WiFi, Ethernet, Zigbee or mesh link' },
  { id: 'power', label: 'Power / Cable', color: '#d97706', dash: '3 4', help: 'PoE, 12V/24V valve line, or mains' },
  { id: 'note', label: 'Visual link', color: '#64748b', dash: '2 3', help: 'General relationship or grouping' },
]

export function linkKindOf(k: LinkKind) {
  return LINK_KINDS.find(x => x.id === k) || LINK_KINDS[0]
}

// ---- device blueprint catalog ----

export interface Blueprint {
  id: string
  name: string
  category: 'Pocket hardware' | 'Security & outdoor' | 'Network & power' | 'Automation & dumb'
  icon: IconName
  color: string
  defaultCoverage?: PlanCoverage
  summary: string
}

export const BLUEPRINTS: Blueprint[] = [
  // Pocket Devices built-in kinds
  { id: 'ntp-clock', name: 'NTP Clock', category: 'Pocket hardware', icon: 'alarm-clock', color: '#0369a1', summary: 'Wall or desk clock with alarm and weather' },
  { id: 'climate-sensor', name: 'Climate sensor', category: 'Pocket hardware', icon: 'thermometer', color: '#16a34a', defaultCoverage: { shape: 'circle', radius: 300 }, summary: 'Temperature and humidity sensor' },
  { id: 'air-quality', name: 'Air quality', category: 'Pocket hardware', icon: 'wind', color: '#0d9488', defaultCoverage: { shape: 'circle', radius: 300 }, summary: 'CO₂ and air quality monitor' },
  { id: 'motion-sensor', name: 'Motion sensor', category: 'Pocket hardware', icon: 'activity', color: '#d97706', defaultCoverage: { shape: 'cone', radius: 500, angle: 100, heading: 90 }, summary: 'Passive infrared motion detector' },
  { id: 'contact-sensor', name: 'Door / Window', category: 'Pocket hardware', icon: 'door', color: '#6366f1', summary: 'Magnetic open/close contact sensor' },
  { id: 'leak-sensor', name: 'Leak sensor', category: 'Pocket hardware', icon: 'droplet', color: '#0284c7', defaultCoverage: { shape: 'circle', radius: 120 }, summary: 'Water leak and freeze detector' },
  { id: 'smart-button', name: 'Smart button', category: 'Pocket hardware', icon: 'circle', color: '#7c3aed', summary: 'Physical push button (short & long press)' },
  { id: 'smart-plug', name: 'Smart plug', category: 'Pocket hardware', icon: 'plug', color: '#ea580c', summary: 'Switchable power outlet with metering' },

  // Security & outdoor (planned / future hardware)
  { id: 'camera', name: 'Camera', category: 'Security & outdoor', icon: 'camera', color: '#0369a1', defaultCoverage: { shape: 'cone', radius: 650, angle: 110, heading: 90 }, summary: 'Indoor or outdoor camera with field of view' },
  { id: 'light', name: 'Light / Floodlight', category: 'Security & outdoor', icon: 'lightbulb', color: '#eab308', defaultCoverage: { shape: 'cone', radius: 450, angle: 110, heading: 90 }, summary: 'Porch light, path light, or floodlight' },
  { id: 'sprinkler', name: 'Sprinkler / Valve', category: 'Security & outdoor', icon: 'droplet', color: '#0891b2', defaultCoverage: { shape: 'cone', radius: 350, angle: 120, heading: 0 }, summary: 'Garden irrigation zone or water valve' },
  { id: 'soil-sensor', name: 'Soil moisture', category: 'Security & outdoor', icon: 'sprout', color: '#15803d', defaultCoverage: { shape: 'circle', radius: 180 }, summary: 'Garden bed or lawn moisture probe' },
  { id: 'gate-ctrl', name: 'Gate / Garage', category: 'Security & outdoor', icon: 'shield', color: '#475569', summary: 'Driveway gate or garage door controller' },

  // Network & power
  { id: 'wifi-ap', name: 'WiFi AP / Router', category: 'Network & power', icon: 'wifi', color: '#0284c7', defaultCoverage: { shape: 'circle', radius: 850 }, summary: 'Wireless access point or mesh node' },
  { id: 'hub', name: 'Server / Hub', category: 'Network & power', icon: 'server', color: '#334155', defaultCoverage: { shape: 'circle', radius: 550 }, summary: 'Home server, Zigbee/Thread bridge, or PoE switch' },
  { id: 'power-point', name: 'Power / Solar', category: 'Network & power', icon: 'zap', color: '#d97706', summary: 'Mains outlet, fuse box, or solar battery' },

  // Automation & dumb devices
  { id: 'relay', name: 'Relay / Dumb switch', category: 'Automation & dumb', icon: 'sliders', color: '#6d28d9', summary: 'Dry-contact relay, pump, fan, or dumb switch' },
  { id: 'generic', name: 'Custom device', category: 'Automation & dumb', icon: 'cpu', color: '#64748b', summary: 'Any other smart or dumb device' },
]

export function blueprintOf(id: string): Blueprint {
  return BLUEPRINTS.find(b => b.id === id) || BLUEPRINTS[BLUEPRINTS.length - 1]
}

export const PLAN_KIND_META: Record<PlanKind, { label: string; icon: IconName }> = {
  home: { label: 'Home', icon: 'home' },
  garden: { label: 'Garden', icon: 'sprout' },
  mixed: { label: 'Home & garden', icon: 'map' },
}

// ---- starter templates ----

export type StarterKey = 'blank' | 'home' | 'garden'

export function starterData(key: StarterKey): PlanData {
  const rect = (x: number, y: number, w: number, h: number): Pt[] => [
    { x, y }, { x: x + w, y }, { x: x + w, y: y + h }, { x, y: y + h },
  ]
  if (key === 'home') {
    return {
      zones: [
        { id: uid('z'), name: 'Living room', preset: 'room', points: rect(0, 0, 500, 400) },
        { id: uid('z'), name: 'Bedroom', preset: 'room', points: rect(500, 0, 380, 340) },
        { id: uid('z'), name: 'Kitchen', preset: 'wet', points: rect(0, 400, 320, 280) },
        { id: uid('z'), name: 'Bathroom', preset: 'wet', points: rect(320, 400, 200, 280) },
        { id: uid('z'), name: 'Hallway', preset: 'hall', points: rect(520, 340, 360, 200) },
      ],
      barriers: [{ id: uid('b'), kind: 'gate', a: { x: 660, y: 540 }, b: { x: 750, y: 540 } }],
      nodes: [],
      links: [],
      labels: [],
      underlay: null,
    }
  }
  if (key === 'garden') {
    return {
      zones: [
        { id: uid('z'), name: 'House', preset: 'room', points: rect(0, 0, 700, 300) },
        { id: uid('z'), name: 'Patio', preset: 'patio', points: rect(80, 300, 440, 200) },
        { id: uid('z'), name: 'Lawn', preset: 'lawn', points: rect(0, 500, 860, 500) },
        { id: uid('z'), name: 'Garden beds', preset: 'garden', points: rect(860, 400, 320, 400) },
        { id: uid('z'), name: 'Driveway', preset: 'driveway', points: rect(700, 0, 480, 400) },
        { id: uid('z'), name: 'Shed', preset: 'shed', points: rect(900, 820, 260, 180) },
      ],
      barriers: [
        { id: uid('b'), kind: 'fence', a: { x: 0, y: 1000 }, b: { x: 1180, y: 1000 } },
        { id: uid('b'), kind: 'fence', a: { x: 1180, y: 0 }, b: { x: 1180, y: 1000 } },
        { id: uid('b'), kind: 'hedge', a: { x: 0, y: 300 }, b: { x: 0, y: 1000 } },
        { id: uid('b'), kind: 'gate', a: { x: 860, y: 0 }, b: { x: 1080, y: 0 } },
      ],
      nodes: [],
      links: [],
      labels: [],
      underlay: null,
    }
  }
  return emptyPlanData()
}

// ---- geometry helpers ----

export function snap(n: number, step = 10): number {
  return step <= 0 ? Math.round(n) : Math.round(n / step) * step
}

export function dist(a: Pt, b: Pt): number {
  return Math.hypot(b.x - a.x, b.y - a.y)
}

export function rectPoints(a: Pt, b: Pt): Pt[] {
  const x1 = Math.min(a.x, b.x), x2 = Math.max(a.x, b.x)
  const y1 = Math.min(a.y, b.y), y2 = Math.max(a.y, b.y)
  return [{ x: x1, y: y1 }, { x: x2, y: y1 }, { x: x2, y: y2 }, { x: x1, y: y2 }]
}

export function polygonAreaCm2(pts: Pt[]): number {
  if (pts.length < 3) return 0
  let s = 0
  for (let i = 0; i < pts.length; i++) {
    const a = pts[i], b = pts[(i + 1) % pts.length]
    s += a.x * b.y - b.x * a.y
  }
  return Math.abs(s) / 2
}

export function polygonCenter(pts: Pt[]): Pt {
  if (!pts.length) return { x: 0, y: 0 }
  let x = 0, y = 0
  for (const p of pts) { x += p.x; y += p.y }
  return { x: x / pts.length, y: y / pts.length }
}

export function pointInPolygon(p: Pt, pts: Pt[]): boolean {
  let inside = false
  for (let i = 0, j = pts.length - 1; i < pts.length; j = i++) {
    const xi = pts[i].x, yi = pts[i].y, xj = pts[j].x, yj = pts[j].y
    const intersect = (yi > p.y) !== (yj > p.y) && p.x < ((xj - xi) * (p.y - yi)) / (yj - yi + 1e-9) + xi
    if (intersect) inside = !inside
  }
  return inside
}

export function planBounds(d: PlanData): { minX: number; minY: number; maxX: number; maxY: number } | null {
  let minX = Infinity, minY = Infinity, maxX = -Infinity, maxY = -Infinity
  const eat = (x: number, y: number, pad = 0) => {
    if (x - pad < minX) minX = x - pad
    if (y - pad < minY) minY = y - pad
    if (x + pad > maxX) maxX = x + pad
    if (y + pad > maxY) maxY = y + pad
  }
  for (const z of d.zones) for (const p of z.points) eat(p.x, p.y)
  for (const b of d.barriers) { eat(b.a.x, b.a.y); eat(b.b.x, b.b.y) }
  for (const n of d.nodes) eat(n.x, n.y, 80)
  for (const l of d.labels) eat(l.x, l.y, 40)
  if (d.underlay) { eat(d.underlay.x, d.underlay.y); eat(d.underlay.x + d.underlay.w, d.underlay.y + d.underlay.h) }
  if (!isFinite(minX)) return null
  return { minX, minY, maxX, maxY }
}

export function fitView(d: PlanData, W: number, H: number, pad = 48): ViewTransform {
  const b = planBounds(d)
  if (!b) return { k: 0.55, tx: W / 2 - 260, ty: H / 2 - 200 }
  const bw = Math.max(200, b.maxX - b.minX)
  const bh = Math.max(200, b.maxY - b.minY)
  const k = Math.max(0.08, Math.min(2.2, Math.min((W - pad * 2) / bw, (H - pad * 2) / bh)))
  const cx = (b.minX + b.maxX) / 2
  const cy = (b.minY + b.maxY) / 2
  return { k, tx: W / 2 - cx * k, ty: H / 2 - cy * k }
}

export function conePath(cx: number, cy: number, radius: number, headingDeg: number, angleDeg: number): string {
  const half = Math.max(5, Math.min(175, angleDeg / 2))
  const a1 = ((headingDeg - half) * Math.PI) / 180
  const a2 = ((headingDeg + half) * Math.PI) / 180
  const x1 = cx + Math.cos(a1) * radius
  const y1 = cy + Math.sin(a1) * radius
  const x2 = cx + Math.cos(a2) * radius
  const y2 = cy + Math.sin(a2) * radius
  const largeArc = angleDeg > 180 ? 1 : 0
  return `M ${cx} ${cy} L ${x1} ${y1} A ${radius} ${radius} 0 ${largeArc} 1 ${x2} ${y2} Z`
}

export function coverageHandlePos(n: PlanNode): Pt | null {
  const c = n.coverage
  if (!c || c.shape === 'none' || c.radius <= 0) return null
  const rad = (((c.shape === 'cone' ? (c.heading ?? 90) : 0)) * Math.PI) / 180
  return { x: n.x + Math.cos(rad) * c.radius, y: n.y + Math.sin(rad) * c.radius }
}

/** Quadratic Bezier curve between two node centres, trimmed slightly at both ends so arrowheads sit cleanly next to pins. */
export function linkGeometry(a: Pt, b: Pt, curveOffset = 0): { d: string; mid: Pt; end: Pt; angleDeg: number } {
  const dx = b.x - a.x, dy = b.y - a.y
  const len = Math.hypot(dx, dy) || 1
  const ux = dx / len, uy = dy / len
  const trim = Math.min(34, len * 0.28)
  const sx = a.x + ux * trim, sy = a.y + uy * trim
  const ex = b.x - ux * trim, ey = b.y - uy * trim
  const mx = (sx + ex) / 2, my = (sy + ey) / 2
  const bow = curveOffset !== 0 ? curveOffset : Math.min(44, len * 0.12)
  const cx = mx - uy * bow
  const cy = my + ux * bow
  // point on quadratic bezier at t = 0.5
  const mid = { x: 0.25 * sx + 0.5 * cx + 0.25 * ex, y: 0.25 * sy + 0.5 * cy + 0.25 * ey }
  // tangent at t = 1 is (end - ctrl)
  const angleDeg = (Math.atan2(ey - cy, ex - cx) * 180) / Math.PI
  return { d: `M ${sx} ${sy} Q ${cx} ${cy} ${ex} ${ey}`, mid, end: { x: ex, y: ey }, angleDeg }
}

// ---- units ----

const CM_PER_FT = 30.48

export function fmtLen(cm: number, unit: PlanUnit): string {
  if (unit === 'ft') {
    const ft = cm / CM_PER_FT
    return `${ft >= 10 ? ft.toFixed(1) : ft.toFixed(1).replace(/\.0$/, '')} ft`
  }
  const m = cm / 100
  return `${m.toFixed(m >= 10 ? 1 : 2).replace(/\.?0+$/, '')} m`
}

export function fmtArea(cm2: number, unit: PlanUnit): string {
  if (unit === 'ft') {
    const sqft = cm2 / (CM_PER_FT * CM_PER_FT)
    return `${Math.round(sqft)} ft²`
  }
  const sqm = cm2 / 10000
  return `${sqm >= 10 ? sqm.toFixed(1).replace(/\.0$/, '') : sqm.toFixed(1)} m²`
}

export function cmToUnit(cm: number, unit: PlanUnit): number {
  return unit === 'ft' ? Math.round((cm / CM_PER_FT) * 10) / 10 : Math.round((cm / 100) * 100) / 100
}

export function unitToCm(val: number, unit: PlanUnit): number {
  return Math.round(unit === 'ft' ? val * CM_PER_FT : val * 100)
}

// ---- trace image compression ----

export async function compressUnderlayFile(file: File): Promise<{ src: string; w: number; h: number }> {
  const url = URL.createObjectURL(file)
  try {
    const img = await new Promise<HTMLImageElement>((res, rej) => {
      const el = new Image()
      el.onload = () => res(el)
      el.onerror = () => rej(new Error('Could not read that image'))
      el.src = url
    })
    const maxDim = 1500
    const scale = Math.min(1, maxDim / Math.max(img.width, img.height))
    const cw = Math.max(1, Math.round(img.width * scale))
    const ch = Math.max(1, Math.round(img.height * scale))
    const canvas = document.createElement('canvas')
    canvas.width = cw
    canvas.height = ch
    const ctx = canvas.getContext('2d')
    if (!ctx) throw new Error('Canvas unavailable')
    ctx.fillStyle = '#ffffff'
    ctx.fillRect(0, 0, cw, ch)
    ctx.drawImage(img, 0, 0, cw, ch)
    const src = canvas.toDataURL('image/jpeg', 0.78)
    // Default physical width = 12 m (1200 cm), height scaled by aspect ratio
    const worldW = 1200
    const worldH = Math.round((ch / cw) * worldW)
    return { src, w: worldW, h: worldH }
  } finally {
    URL.revokeObjectURL(url)
  }
}
