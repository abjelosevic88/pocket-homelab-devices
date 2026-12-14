// Interactive 2D visual planner canvas: sketch home & garden zones, draw walls
// and fences, place connected or planned devices with adjustable coverage cones,
// visually link devices together, trace over an underlay photo, undo/redo and autosave.
import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { api, ApiError, V1 } from '../../lib/api'
import { useApp } from '../../lib/app-context'
import { useKinds } from '../../lib/devices'
import type { Device } from '../../lib/types'
import {
  BARRIER_KINDS,
  BLUEPRINTS,
  LINK_KINDS,
  ZONE_PRESETS,
  dist,
  fitView,
  normalizePlanData,
  pointInPolygon,
  polygonCenter,
  rectPoints,
  snap,
  uid,
  type BarrierKind,
  type LinkKind,
  type Plan,
  type PlanBarrier,
  type PlanData,
  type PlanLabel,
  type PlanLink,
  type PlanNode,
  type PlanUnderlay,
  type PlanZone,
  type Pt,
  type ViewTransform,
  type ZonePreset,
} from '../../lib/planner'
import { Icon } from '../icons'
import { Select } from '../Select'
import { errMsg, modalOpen, useIsMobile, useToast } from '../ui'
import { AddNodeModal, type NodePick } from './AddNodeModal'
import { PlanInspector } from './PlanInspector'
import { PlanSvg, type PlanDraft, type Sel } from './PlanSvg'

export type Tool = 'select' | 'zone' | 'poly' | 'barrier' | 'link' | 'label'

type Drag =
  | { t: 'pan'; sx: number; sy: number; tx: number; ty: number; moved: boolean }
  | { t: 'node'; id: string; start: Pt; orig: Pt; moved: boolean }
  | { t: 'label'; id: string; start: Pt; orig: Pt; moved: boolean }
  | { t: 'zone'; id: string; start: Pt; orig: Pt[]; moved: boolean }
  | { t: 'vertex'; id: string; i: number }
  | { t: 'barrier'; id: string; start: Pt; origA: Pt; origB: Pt; moved: boolean }
  | { t: 'bend'; id: string; i: number }
  | { t: 'cov'; id: string }
  | { t: 'underlay'; start: Pt; ox: number; oy: number }
  | { t: 'rect'; start: Pt; cur: Pt }
  | { t: 'drawbarrier'; start: Pt; cur: Pt }

const MAX_HISTORY = 100

function useDarkTheme(): boolean {
  const { themeMode } = useApp()
  const [dark, setDark] = useState(() => document.documentElement.getAttribute('data-theme') === 'dark')
  useEffect(() => {
    const sync = () => setDark(document.documentElement.getAttribute('data-theme') === 'dark')
    sync()
    const obs = new MutationObserver(sync)
    obs.observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] })
    return () => obs.disconnect()
  }, [themeMode])
  return dark
}

export function PlanEditor({
  plan,
  devices,
  onSaved,
}: {
  plan: Plan
  devices: Device[]
  onSaved: (p: Plan) => void
}) {
  const { toast } = useToast()
  const kinds = useKinds()
  const mobile = useIsMobile()
  const dark = useDarkTheme()

  const [d, setD] = useState<PlanData>(() => normalizePlanData(plan.data))
  const [sel, setSel] = useState<Sel | null>(null)
  const [tool, setTool] = useState<Tool>('select')
  const [zonePreset, setZonePreset] = useState<ZonePreset>(() => (plan.kind === 'garden' ? 'lawn' : 'room'))
  const [barrierKind, setBarrierKind] = useState<BarrierKind>(() => (plan.kind === 'garden' ? 'fence' : 'wall'))
  const [linkKind, setLinkKind] = useState<LinkKind>('trigger')
  const [linkFrom, setLinkFrom] = useState<string | null>(null)
  const [draft, setDraft] = useState<PlanDraft | null>(null)

  const [past, setPast] = useState<PlanData[]>([])
  const [future, setFuture] = useState<PlanData[]>([])
  const [save, setSave] = useState<'saved' | 'dirty' | 'saving' | 'error'>('saved')
  const [adding, setAdding] = useState(false)
  const [panelOpen, setPanelOpen] = useState(!mobile)
  const [showCoverage, setShowCoverage] = useState(true)
  const [showLinks, setShowLinks] = useState(true)
  const [showGrid, setShowGrid] = useState(true)
  const [snapOn, setSnapOn] = useState(true)

  const wrapRef = useRef<HTMLDivElement>(null)
  const svgRef = useRef<SVGSVGElement>(null)
  const [size, setSize] = useState<{ w: number; h: number; ready: boolean }>({ w: 800, h: 520, ready: false })
  const [view, setView] = useState<ViewTransform | null>(null)

  const drag = useRef<Drag | null>(null)
  const before = useRef<PlanData | null>(null)
  const pointers = useRef(new Map<number, Pt>())
  const pinch = useRef<{ d: number; k: number; cx: number; cy: number; tx: number; ty: number } | null>(null)
  const rev = useRef(plan.revision)
  const lastSaved = useRef(JSON.stringify(normalizePlanData(plan.data)))
  const step = snapOn ? 10 : 0

  // Reset editor state when switching plans
  useEffect(() => {
    const nd = normalizePlanData(plan.data)
    setD(nd)
    setPast([])
    setFuture([])
    setSel(null)
    setTool('select')
    setDraft(null)
    setLinkFrom(null)
    setZonePreset(plan.kind === 'garden' ? 'lawn' : 'room')
    setBarrierKind(plan.kind === 'garden' ? 'fence' : 'wall')
    rev.current = plan.revision
    lastSaved.current = JSON.stringify(nd)
    setSave('saved')
    setView(null)
  }, [plan.id]) // eslint-disable-line react-hooks/exhaustive-deps

  // Track canvas container dimensions
  useEffect(() => {
    const el = wrapRef.current
    if (!el) return
    const measure = () => {
      const r = el.getBoundingClientRect()
      if (r.width > 40 && r.height > 40) setSize({ w: Math.round(r.width), h: Math.round(r.height), ready: true })
    }
    measure()
    const ro = new ResizeObserver(measure)
    ro.observe(el)
    return () => ro.disconnect()
  }, [])

  // Fit plan on initial measure
  useEffect(() => {
    if (!view && size.ready) setView(fitView(d, size.w, size.h, mobile ? 28 : 56))
  }, [view, size.ready, size.w, size.h, d, mobile])

  // Debounced autosave
  useEffect(() => {
    const json = JSON.stringify(d)
    if (json === lastSaved.current) return
    setSave('dirty')
    const t = window.setTimeout(async () => {
      setSave('saving')
      try {
        const updated = await api.put<Plan>(`${V1}/plans/${plan.id}`, { data: d, revision: rev.current })
        rev.current = updated.revision
        lastSaved.current = json
        setSave('saved')
        onSaved(updated)
      } catch (e) {
        setSave('error')
        toast(e instanceof ApiError && e.status === 409 ? errMsg(e) : 'Could not save: ' + errMsg(e), 'err')
      }
    }, 650)
    return () => window.clearTimeout(t)
  }, [d, plan.id]) // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    const warn = (e: BeforeUnloadEvent) => {
      if (JSON.stringify(d) !== lastSaved.current) e.preventDefault()
    }
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [d])

  // History helpers
  const commit = useCallback((next: PlanData) => {
    setPast(p => [...p.slice(-MAX_HISTORY), d])
    setFuture([])
    setD(next)
  }, [d])

  const undo = useCallback(() => {
    if (!past.length) return
    setFuture(f => [d, ...f])
    setD(past[past.length - 1])
    setPast(p => p.slice(0, -1))
  }, [d, past])

  const redo = useCallback(() => {
    if (!future.length) return
    setPast(p => [...p, d])
    setD(future[0])
    setFuture(f => f.slice(1))
  }, [d, future])

  const v = view || { k: 0.6, tx: 100, ty: 80 }
  const toWorld = (cx: number, cy: number): Pt => {
    const r = svgRef.current!.getBoundingClientRect()
    return { x: (cx - r.left - v.tx) / v.k, y: (cy - r.top - v.ty) / v.k }
  }
  const sp = (p: Pt): Pt => ({ x: snap(p.x, step), y: snap(p.y, step) })

  const zoomAt = (factor: number, sx = size.w / 2, sy = size.h / 2) => {
    setView(cur => {
      const c = cur || v
      const k = Math.max(0.08, Math.min(3.5, c.k * factor))
      return { k, tx: sx - ((sx - c.tx) * k) / c.k, ty: sy - ((sy - c.ty) * k) / c.k }
    })
  }
  const fit = () => setView(fitView(d, size.w, size.h, mobile ? 28 : 56))

  // Item mutations
  const updateNode = (id: string, patch: Partial<PlanNode>, history = true) => {
    const next = { ...d, nodes: d.nodes.map(n => (n.id === id ? { ...n, ...patch } : n)) }
    if (history) commit(next); else setD(next)
  }
  const updateZone = (id: string, patch: Partial<PlanZone>, history = true) => {
    const next = { ...d, zones: d.zones.map(z => (z.id === id ? { ...z, ...patch } : z)) }
    if (history) commit(next); else setD(next)
  }
  const updateBarrier = (id: string, patch: Partial<PlanBarrier>, history = true) => {
    const next = { ...d, barriers: d.barriers.map(b => (b.id === id ? { ...b, ...patch } : b)) }
    if (history) commit(next); else setD(next)
  }
  const updateLink = (id: string, patch: Partial<PlanLink>, history = true) => {
    const next = { ...d, links: d.links.map(l => (l.id === id ? { ...l, ...patch } : l)) }
    if (history) commit(next); else setD(next)
  }
  const updateLabel = (id: string, patch: Partial<PlanLabel>, history = true) => {
    const next = { ...d, labels: d.labels.map(lb => (lb.id === id ? { ...lb, ...patch } : lb)) }
    if (history) commit(next); else setD(next)
  }
  const updateUnderlay = (underlay: PlanUnderlay | null) => commit({ ...d, underlay })

  const removeSel = useCallback(() => {
    if (!sel) return
    if (sel.kind === 'node') {
      commit({
        ...d,
        nodes: d.nodes.filter(n => n.id !== sel.id),
        links: d.links.filter(l => l.from !== sel.id && l.to !== sel.id),
      })
    } else if (sel.kind === 'zone') {
      commit({ ...d, zones: d.zones.filter(z => z.id !== sel.id) })
    } else if (sel.kind === 'barrier') {
      commit({ ...d, barriers: d.barriers.filter(b => b.id !== sel.id) })
    } else if (sel.kind === 'link') {
      commit({ ...d, links: d.links.filter(l => l.id !== sel.id) })
    } else if (sel.kind === 'label') {
      commit({ ...d, labels: d.labels.filter(lb => lb.id !== sel.id) })
    }
    setSel(null)
  }, [sel, d, commit])

  const duplicateSel = () => {
    if (!sel) return
    if (sel.kind === 'node') {
      const n = d.nodes.find(x => x.id === sel.id)
      if (!n) return
      const copy: PlanNode = {
        ...n,
        id: uid('n'),
        device_id: null,
        planned: true,
        label: n.label + ' 2',
        x: n.x + 60,
        y: n.y + 60,
        coverage: n.coverage ? { ...n.coverage } : undefined,
      }
      commit({ ...d, nodes: [...d.nodes, copy] })
      setSel({ kind: 'node', id: copy.id })
    } else if (sel.kind === 'zone') {
      const z = d.zones.find(x => x.id === sel.id)
      if (!z) return
      const copy: PlanZone = {
        ...z,
        id: uid('z'),
        name: z.name + ' 2',
        points: z.points.map(p => ({ x: p.x + 80, y: p.y + 80 })),
      }
      commit({ ...d, zones: [...d.zones, copy] })
      setSel({ kind: 'zone', id: copy.id })
    }
  }

  const viewCenterWorld = (): Pt => ({
    x: snap((size.w / 2 - v.tx) / v.k, 10),
    y: snap((size.h / 2 - v.ty) / v.k, 10),
  })

  const placeNode = (pick: NodePick) => {
    let at = viewCenterWorld()
    if (sel?.kind === 'zone') {
      const z = d.zones.find(x => x.id === sel.id)
      if (z) at = polygonCenter(z.points)
    }
    // Slight offset if another node sits right on that spot
    while (d.nodes.some(n => dist(n, at) < 30)) at = { x: at.x + 40, y: at.y + 30 }
    const node: PlanNode = {
      id: uid('n'),
      device_id: pick.device_id ?? null,
      blueprint: pick.blueprint,
      label: pick.label,
      x: snap(at.x, 10),
      y: snap(at.y, 10),
      planned: pick.planned,
      coverage: pick.coverage ? { ...pick.coverage } : undefined,
    }
    commit({ ...d, nodes: [...d.nodes, node] })
    setSel({ kind: 'node', id: node.id })
    setTool('select')
    setAdding(false)
    if (mobile) setPanelOpen(true)
  }

  const quickPlaceDevice = (dev: Device) => {
    const bp = BLUEPRINTS.find(b => b.id === dev.kind)
    placeNode({
      device_id: dev.id,
      blueprint: dev.kind,
      label: dev.name,
      planned: false,
      coverage: bp?.defaultCoverage ? { ...bp.defaultCoverage } : undefined,
    })
  }

  const addZoneBySize = (name: string, preset: ZonePreset, wCm: number, hCm: number) => {
    const c = viewCenterWorld()
    const x = snap(c.x - wCm / 2, 10)
    const y = snap(c.y - hCm / 2, 10)
    const z: PlanZone = {
      id: uid('z'),
      name,
      preset,
      points: [{ x, y }, { x: x + wCm, y }, { x: x + wCm, y: y + hCm }, { x, y: y + hCm }],
    }
    commit({ ...d, zones: [...d.zones, z] })
    setSel({ kind: 'zone', id: z.id })
  }

  const startLinkFrom = (nodeId: string) => {
    const src = d.nodes.find(n => n.id === nodeId)
    if (!src) return
    setTool('link')
    setLinkFrom(nodeId)
    setDraft({ kind: 'link', pts: [{ x: src.x, y: src.y }], cur: { x: src.x, y: src.y }, fromNodeId: nodeId, linkKind })
  }

  // Finish polygon draft
  const finishPoly = useCallback((pts: Pt[]) => {
    if (pts.length >= 3) {
      const z: PlanZone = {
        id: uid('z'),
        name: ZONE_PRESETS.find(p => p.id === zonePreset)?.label || 'Zone',
        preset: zonePreset,
        points: pts,
      }
      commit({ ...d, zones: [...d.zones, z] })
      setSel({ kind: 'zone', id: z.id })
    }
    setDraft(null)
    setTool('select')
  }, [commit, d, zonePreset])

  // Keyboard shortcuts
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const t = e.target as HTMLElement
      if (t.closest('input, textarea, select, [contenteditable="true"]') || modalOpen()) return
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'z') {
        e.preventDefault()
        if (e.shiftKey) redo(); else undo()
        return
      }
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'y') { e.preventDefault(); redo(); return }
      if (e.metaKey || e.ctrlKey || e.altKey) return
      switch (e.key.toLowerCase()) {
        case 'escape':
          setDraft(null); setLinkFrom(null); setTool('select'); setSel(null); break
        case 'v': setTool('select'); setDraft(null); setLinkFrom(null); break
        case 'z': setTool('zone'); setDraft(null); setLinkFrom(null); break
        case 'p': setTool('poly'); setDraft(null); setLinkFrom(null); break
        case 'w': setTool('barrier'); setDraft(null); setLinkFrom(null); break
        case 'l': setTool('link'); setDraft(null); setLinkFrom(null); break
        case 't': setTool('label'); setDraft(null); setLinkFrom(null); break
        case 'a': e.preventDefault(); setAdding(true); break
        case '0': e.preventDefault(); fit(); break
        case 'r':
          if (sel?.kind === 'node') {
            const n = d.nodes.find(x => x.id === sel.id)
            if (n?.coverage?.shape === 'cone') {
              updateNode(n.id, { coverage: { ...n.coverage, heading: ((n.coverage.heading ?? 90) + 45) % 360 } })
            }
          }
          break
        case 'backspace':
        case 'delete':
          if (sel) { e.preventDefault(); removeSel() }
          break
        case 'enter':
          if (tool === 'poly' && draft?.kind === 'poly' && draft.pts.length >= 3) {
            e.preventDefault(); finishPoly(draft.pts)
          }
          break
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }) // eslint-disable-line react-hooks/exhaustive-deps

  // Pointer handling
  const hitOf = (el: Element | null) => {
    const h = el?.closest('[data-k]') as HTMLElement | SVGElement | null
    return h ? { k: h.getAttribute('data-k')!, id: h.getAttribute('data-id')!, i: Number(h.getAttribute('data-i') || 0) } : null
  }

  const onPointerDown = (e: React.PointerEvent<SVGSVGElement>) => {
    if (!view) return
    svgRef.current?.setPointerCapture(e.pointerId)
    pointers.current.set(e.pointerId, { x: e.clientX, y: e.clientY })
    if (pointers.current.size === 2) {
      const [a, b] = [...pointers.current.values()]
      const r = svgRef.current!.getBoundingClientRect()
      pinch.current = { d: dist(a, b), k: v.k, cx: (a.x + b.x) / 2 - r.left, cy: (a.y + b.y) / 2 - r.top, tx: v.tx, ty: v.ty }
      if (drag.current && before.current) { setD(before.current); before.current = null }
      drag.current = null
      return
    }

    const w = toWorld(e.clientX, e.clientY)
    const hit = hitOf(e.target as Element)
    const pan = () => { drag.current = { t: 'pan', sx: e.clientX, sy: e.clientY, tx: v.tx, ty: v.ty, moved: false } }
    if (e.button === 1) { pan(); return }
    before.current = d

    if (tool === 'zone') {
      const s = sp(w)
      drag.current = { t: 'rect', start: s, cur: s }
      setDraft({ kind: 'rect', pts: [s], cur: s })
      return
    }
    if (tool === 'poly') {
      const p = sp(w)
      if (draft?.kind === 'poly' && draft.pts.length >= 3 && dist(p, draft.pts[0]) * v.k < 18) {
        finishPoly(draft.pts)
        return
      }
      setDraft(dr => ({ kind: 'poly', pts: [...(dr?.kind === 'poly' ? dr.pts : []), p], cur: p }))
      return
    }
    if (tool === 'barrier') {
      const s = sp(w)
      drag.current = { t: 'drawbarrier', start: s, cur: s }
      setDraft({ kind: 'barrier', pts: [s], cur: s, barrierKind })
      return
    }
    if (tool === 'label') {
      const p = sp(w)
      const lb: PlanLabel = { id: uid('lb'), text: 'Label', x: p.x, y: p.y }
      commit({ ...d, labels: [...d.labels, lb] })
      setSel({ kind: 'label', id: lb.id })
      setTool('select')
      if (mobile) setPanelOpen(true)
      return
    }
    if (tool === 'link') {
      if (hit?.k === 'node') {
        const clicked = d.nodes.find(n => n.id === hit.id)
        if (!clicked) return
        if (!linkFrom) {
          setLinkFrom(clicked.id)
          setDraft({ kind: 'link', pts: [{ x: clicked.x, y: clicked.y }], cur: w, fromNodeId: clicked.id, linkKind })
        } else if (linkFrom !== clicked.id) {
          const link: PlanLink = { id: uid('l'), from: linkFrom, to: clicked.id, kind: linkKind, label: '' }
          commit({ ...d, links: [...d.links, link] })
          setSel({ kind: 'link', id: link.id })
          setLinkFrom(null)
          setDraft(null)
          setTool('select')
          if (mobile) setPanelOpen(true)
        }
      } else {
        setLinkFrom(null)
        setDraft(null)
      }
      return
    }

    // Select / Pan tool
    if (e.altKey && d.underlay && !d.underlay.locked) {
      drag.current = { t: 'underlay', start: w, ox: d.underlay.x, oy: d.underlay.y }
      return
    }
    if (!hit) {
      setSel(null)
      pan()
      return
    }
    if (hit.k === 'covhandle') {
      drag.current = { t: 'cov', id: hit.id }
      return
    }
    if (hit.k === 'vertex') {
      drag.current = { t: 'vertex', id: hit.id, i: hit.i }
      return
    }
    if (hit.k === 'bend') {
      drag.current = { t: 'bend', id: hit.id, i: hit.i }
      return
    }
    if (hit.k === 'node') {
      const n = d.nodes.find(x => x.id === hit.id)
      if (!n) return
      setSel({ kind: 'node', id: n.id })
      drag.current = { t: 'node', id: n.id, start: w, orig: { x: n.x, y: n.y }, moved: false }
      return
    }
    if (hit.k === 'label') {
      const lb = d.labels.find(x => x.id === hit.id)
      if (!lb) return
      setSel({ kind: 'label', id: lb.id })
      drag.current = { t: 'label', id: lb.id, start: w, orig: { x: lb.x, y: lb.y }, moved: false }
      return
    }
    if (hit.k === 'link') {
      setSel({ kind: 'link', id: hit.id })
      return
    }
    if (hit.k === 'barrier') {
      const b = d.barriers.find(x => x.id === hit.id)
      if (!b) return
      setSel({ kind: 'barrier', id: b.id })
      drag.current = { t: 'barrier', id: b.id, start: w, origA: b.a, origB: b.b, moved: false }
      return
    }
    if (hit.k === 'zone') {
      const z = d.zones.find(x => x.id === hit.id)
      if (!z) return
      setSel({ kind: 'zone', id: z.id })
      drag.current = { t: 'zone', id: z.id, start: w, orig: z.points.map(p => ({ ...p })), moved: false }
      return
    }
    if (hit.k === 'underlay' && d.underlay && !d.underlay.locked) {
      drag.current = { t: 'underlay', start: w, ox: d.underlay.x, oy: d.underlay.y }
      return
    }
    pan()
  }

  const onPointerMove = (e: React.PointerEvent<SVGSVGElement>) => {
    if (!view) return
    if (pointers.current.has(e.pointerId)) pointers.current.set(e.pointerId, { x: e.clientX, y: e.clientY })
    if (pointers.current.size === 2 && pinch.current) {
      const [a, b] = [...pointers.current.values()]
      const r = svgRef.current!.getBoundingClientRect()
      const cx = (a.x + b.x) / 2 - r.left
      const cy = (a.y + b.y) / 2 - r.top
      const k = Math.max(0.08, Math.min(3.5, (pinch.current.k * dist(a, b)) / Math.max(1, pinch.current.d)))
      setView({
        k,
        tx: cx - ((pinch.current.cx - pinch.current.tx) * k) / pinch.current.k,
        ty: cy - ((pinch.current.cy - pinch.current.ty) * k) / pinch.current.k,
      })
      return
    }

    const w = toWorld(e.clientX, e.clientY)
    if (tool === 'poly' && draft?.kind === 'poly') {
      setDraft({ ...draft, cur: sp(w) })
      return
    }
    if (tool === 'link' && draft?.kind === 'link') {
      setDraft({ ...draft, cur: w })
      return
    }

    const g = drag.current
    if (!g) return

    if (g.t === 'pan') {
      const dx = e.clientX - g.sx, dy = e.clientY - g.sy
      if (Math.hypot(dx, dy) > 3) g.moved = true
      setView({ k: v.k, tx: g.tx + dx, ty: g.ty + dy })
      return
    }
    if (g.t === 'rect') {
      const cur = sp(w)
      g.cur = cur
      setDraft({ kind: 'rect', pts: [g.start], cur })
      return
    }
    if (g.t === 'drawbarrier') {
      const cur = sp(w)
      g.cur = cur
      setDraft({ kind: 'barrier', pts: [g.start], cur, barrierKind })
      return
    }
    if (g.t === 'node') {
      const dx = w.x - g.start.x, dy = w.y - g.start.y
      if (Math.hypot(dx, dy) > 2) g.moved = true
      const nx = snap(g.orig.x + dx, step), ny = snap(g.orig.y + dy, step)
      setD(cur => ({ ...cur, nodes: cur.nodes.map(n => (n.id === g.id ? { ...n, x: nx, y: ny } : n)) }))
      return
    }
    if (g.t === 'label') {
      const dx = w.x - g.start.x, dy = w.y - g.start.y
      if (Math.hypot(dx, dy) > 2) g.moved = true
      const nx = snap(g.orig.x + dx, step), ny = snap(g.orig.y + dy, step)
      setD(cur => ({ ...cur, labels: cur.labels.map(lb => (lb.id === g.id ? { ...lb, x: nx, y: ny } : lb)) }))
      return
    }
    if (g.t === 'zone') {
      const dx = snap(w.x - g.start.x, step), dy = snap(w.y - g.start.y, step)
      if (Math.hypot(dx, dy) > 2) g.moved = true
      setD(cur => ({
        ...cur,
        zones: cur.zones.map(z => (z.id === g.id ? { ...z, points: g.orig.map(p => ({ x: p.x + dx, y: p.y + dy })) } : z)),
      }))
      return
    }
    if (g.t === 'vertex') {
      const p = sp(w)
      setD(cur => ({
        ...cur,
        zones: cur.zones.map(z => (z.id === g.id ? { ...z, points: z.points.map((pt, i) => (i === g.i ? p : pt)) } : z)),
      }))
      return
    }
    if (g.t === 'barrier') {
      const dx = snap(w.x - g.start.x, step), dy = snap(w.y - g.start.y, step)
      if (Math.hypot(dx, dy) > 2) g.moved = true
      setD(cur => ({
        ...cur,
        barriers: cur.barriers.map(b => (b.id === g.id ? { ...b, a: { x: g.origA.x + dx, y: g.origA.y + dy }, b: { x: g.origB.x + dx, y: g.origB.y + dy } } : b)),
      }))
      return
    }
    if (g.t === 'bend') {
      const p = sp(w)
      setD(cur => ({
        ...cur,
        barriers: cur.barriers.map(b => (b.id === g.id ? (g.i === 0 ? { ...b, a: p } : { ...b, b: p }) : b)),
      }))
      return
    }
    if (g.t === 'cov') {
      setD(cur => ({
        ...cur,
        nodes: cur.nodes.map(n => {
          if (n.id !== g.id || !n.coverage) return n
          const radius = Math.max(80, Math.min(2500, snap(dist(n, w), 10)))
          const heading = Math.round(((Math.atan2(w.y - n.y, w.x - n.x) * 180) / Math.PI + 360) % 360)
          return { ...n, coverage: { ...n.coverage, radius, heading: n.coverage.shape === 'cone' ? heading : n.coverage.heading } }
        }),
      }))
      return
    }
    if (g.t === 'underlay') {
      const dx = w.x - g.start.x, dy = w.y - g.start.y
      setD(cur => (cur.underlay ? { ...cur, underlay: { ...cur.underlay, x: Math.round(g.ox + dx), y: Math.round(g.oy + dy) } } : cur))
    }
  }

  const onPointerUp = (e: React.PointerEvent<SVGSVGElement>) => {
    pointers.current.delete(e.pointerId)
    if (pointers.current.size < 2) pinch.current = null
    const g = drag.current
    drag.current = null
    if (!g) return

    if (g.t === 'rect') {
      setDraft(null)
      if (Math.abs(g.cur.x - g.start.x) >= 30 && Math.abs(g.cur.y - g.start.y) >= 30) {
        const z: PlanZone = {
          id: uid('z'),
          name: ZONE_PRESETS.find(p => p.id === zonePreset)?.label || 'Zone',
          preset: zonePreset,
          points: rectPoints(g.start, g.cur),
        }
        commit({ ...d, zones: [...d.zones, z] })
        setSel({ kind: 'zone', id: z.id })
        setTool('select')
      }
      before.current = null
      return
    }
    if (g.t === 'drawbarrier') {
      setDraft(null)
      if (dist(g.start, g.cur) >= 20) {
        const b: PlanBarrier = { id: uid('b'), kind: barrierKind, a: g.start, b: g.cur }
        commit({ ...d, barriers: [...d.barriers, b] })
        setSel({ kind: 'barrier', id: b.id })
      }
      before.current = null
      return
    }
    if (g.t !== 'pan' && before.current && JSON.stringify(before.current) !== JSON.stringify(d)) {
      setPast(p => [...p.slice(-MAX_HISTORY), before.current!])
      setFuture([])
    }
    before.current = null
  }

  const onWheel = (e: React.WheelEvent<SVGSVGElement>) => {
    e.preventDefault()
    const r = svgRef.current!.getBoundingClientRect()
    const factor = Math.exp(-e.deltaY * 0.0014)
    zoomAt(factor, e.clientX - r.left, e.clientY - r.top)
  }

  const onDoubleClick = () => {
    if (tool === 'poly' && draft?.kind === 'poly' && draft.pts.length >= 3) {
      finishPoly(draft.pts)
    }
  }

  const placedDeviceIds = useMemo(
    () => new Set(d.nodes.map(n => n.device_id).filter((x): x is number => typeof x === 'number' && x > 0)),
    [d.nodes],
  )

  const hintText = useMemo(() => {
    if (tool === 'zone') return 'Drag across the canvas to draw a rectangular room or garden zone'
    if (tool === 'poly') return draft?.pts.length ? 'Click to add corners · click the first point or double-click to finish · Esc to cancel' : 'Click corners to sketch an L-shaped room or garden outline'
    if (tool === 'barrier') return 'Drag to draw a wall, fence, hedge or gate'
    if (tool === 'link') return linkFrom ? 'Tap the second device to finish the link · Esc to cancel' : 'Tap a starting device, then tap the device it links to'
    if (tool === 'label') return 'Tap anywhere on the canvas to place a text label'
    return mobile
      ? 'Tap to select · drag to pan · pinch to zoom'
      : 'Click to select · drag empty space to pan · scroll to zoom · press A to place a device'
  }, [tool, draft, linkFrom, mobile])

  // Keep unused import lint quiet if needed
  void pointInPolygon

  return (
    <div className="pl-editor">
      {/* Toolbar */}
      <div className="pl-bar">
        <div className="pl-tools" role="toolbar" aria-label="Drawing tools">
          <button type="button" className={`btn ghost sm pl-tbtn ${tool === 'select' ? 'active' : ''}`} onClick={() => { setTool('select'); setDraft(null); setLinkFrom(null) }} title="Select & pan (V)">
            <Icon name="pointer" size={15} /><span>Select</span>
          </button>
          <button type="button" className={`btn ghost sm pl-tbtn ${tool === 'zone' ? 'active' : ''}`} onClick={() => { setTool('zone'); setDraft(null); setLinkFrom(null) }} title="Draw rectangular zone (Z)">
            <Icon name="square" size={15} /><span>Zone</span>
          </button>
          <button type="button" className={`btn ghost sm pl-tbtn ${tool === 'poly' ? 'active' : ''}`} onClick={() => { setTool('poly'); setDraft(null); setLinkFrom(null) }} title="Draw polygon zone (P)">
            <Icon name="polygon" size={15} /><span>Shape</span>
          </button>
          <button type="button" className={`btn ghost sm pl-tbtn ${tool === 'barrier' ? 'active' : ''}`} onClick={() => { setTool('barrier'); setDraft(null); setLinkFrom(null) }} title="Draw wall, fence or hedge (W)">
            <Icon name="segment" size={15} /><span>Wall / Fence</span>
          </button>
          <button type="button" className={`btn ghost sm pl-tbtn ${tool === 'link' ? 'active' : ''}`} onClick={() => { setTool('link'); setDraft(null); setLinkFrom(null) }} title="Visually link two devices (L)">
            <Icon name="link" size={15} /><span>Link</span>
          </button>
          <button type="button" className={`btn ghost sm pl-tbtn ${tool === 'label' ? 'active' : ''}`} onClick={() => { setTool('label'); setDraft(null); setLinkFrom(null) }} title="Add text label (T)">
            <Icon name="type" size={15} /><span>Label</span>
          </button>
        </div>

        {/* Contextual sub-picker for Zone / Barrier / Link tools */}
        {(tool === 'zone' || tool === 'poly') && (
          <div className="pl-subpick">
            <Select
              value={zonePreset}
              onChange={v => setZonePreset(v as ZonePreset)}
              options={ZONE_PRESETS.map(p => ({ value: p.id, label: p.label, group: p.group }))}
            />
          </div>
        )}
        {tool === 'barrier' && (
          <div className="pl-subpick">
            <Select
              value={barrierKind}
              onChange={v => setBarrierKind(v as BarrierKind)}
              options={BARRIER_KINDS.map(b => ({ value: b.id, label: b.label }))}
            />
          </div>
        )}
        {tool === 'link' && (
          <div className="pl-subpick">
            <Select
              value={linkKind}
              onChange={v => setLinkKind(v as LinkKind)}
              options={LINK_KINDS.map(l => ({ value: l.id, label: l.label }))}
            />
          </div>
        )}

        <button type="button" className="btn primary sm" onClick={() => setAdding(true)} title="Place a device (A)">
          <Icon name="plus" size={15} />Device
        </button>

        <span className="pl-sep" />

        <div className="pl-group">
          <button type="button" className="btn ghost icon-only sm" disabled={!past.length} onClick={undo} title="Undo (⌘Z)" aria-label="Undo">
            <Icon name="undo" size={15} />
          </button>
          <button type="button" className="btn ghost icon-only sm" disabled={!future.length} onClick={redo} title="Redo (⌘⇧Z)" aria-label="Redo">
            <Icon name="redo" size={15} />
          </button>
        </div>

        <span className="pl-sep" />

        <div className="pl-group">
          <button type="button" className={`btn ghost icon-only sm ${showCoverage ? 'active' : ''}`} onClick={() => setShowCoverage(x => !x)} title={showCoverage ? 'Hide coverage zones' : 'Show coverage zones'} aria-label="Toggle coverage">
            <Icon name="radio" size={15} />
          </button>
          <button type="button" className={`btn ghost icon-only sm ${showLinks ? 'active' : ''}`} onClick={() => setShowLinks(x => !x)} title={showLinks ? 'Hide device links' : 'Show device links'} aria-label="Toggle links">
            <Icon name="git-branch" size={15} />
          </button>
          <button type="button" className={`btn ghost icon-only sm ${showGrid ? 'active' : ''}`} onClick={() => { setShowGrid(x => !x); setSnapOn(x => !x) }} title={showGrid ? 'Hide grid & snap' : 'Show grid & snap'} aria-label="Toggle grid">
            <Icon name="grid" size={15} />
          </button>
        </div>

        <span className="pl-sep" />

        <div className="pl-group">
          <button type="button" className="btn ghost icon-only sm" onClick={() => zoomAt(0.8)} title="Zoom out" aria-label="Zoom out">
            <Icon name="zoom-out" size={15} />
          </button>
          <button type="button" className="btn ghost icon-only sm" onClick={fit} title="Fit to screen (0)" aria-label="Fit to screen">
            <Icon name="maximize" size={15} />
          </button>
          <button type="button" className="btn ghost icon-only sm" onClick={() => zoomAt(1.25)} title="Zoom in" aria-label="Zoom in">
            <Icon name="zoom-in" size={15} />
          </button>
        </div>

        <span className="spacer" />

        <span className={`pl-save ${save}`}>
          {save === 'saving' ? 'Saving…' : save === 'dirty' ? 'Unsaved' : save === 'error' ? 'Save failed' : 'Saved'}
        </span>

        <button
          type="button"
          className={`btn ghost sm pl-panel-toggle ${panelOpen ? 'active' : ''}`}
          onClick={() => setPanelOpen(p => !p)}
        >
          <Icon name="sliders" size={15} />
          <span>{sel ? 'Details' : 'Panel'}</span>
        </button>
      </div>

      {/* Workspace body: SVG canvas + inspector */}
      <div className="pl-body">
        <div ref={wrapRef} className={`pl-canvas tool-${tool}`}>
          <PlanSvg
            data={d}
            unit={plan.unit}
            view={v}
            width={size.w}
            height={size.h}
            dark={dark}
            devices={devices}
            kinds={kinds}
            sel={sel}
            draft={draft}
            showGrid={showGrid}
            showCoverage={showCoverage}
            showLinks={showLinks}
            showReadings={true}
            interactive={true}
            linkSourceId={linkFrom}
            svgRef={svgRef}
            onPointerDown={onPointerDown}
            onPointerMove={onPointerMove}
            onPointerUp={onPointerUp}
            onWheel={onWheel}
            onDoubleClick={onDoubleClick}
          />

          {/* Empty canvas quick-start overlay */}
          {d.zones.length === 0 && d.nodes.length === 0 && d.barriers.length === 0 && !d.underlay && (
            <div className="pl-empty">
              <p>Start by sketching a room or garden zone, tracing a picture, or dropping your first device.</p>
              <div className="row wrap" style={{ justifyContent: 'center' }}>
                <button type="button" className="btn sm" onClick={() => setTool('zone')}>
                  <Icon name="square" size={14} />Draw a zone
                </button>
                <button type="button" className="btn primary sm" onClick={() => setAdding(true)}>
                  <Icon name="plus" size={14} />Place a device
                </button>
              </div>
            </div>
          )}

          <div className="pl-hint">{hintText}</div>
          {mobile && !panelOpen && (
            <button
              type="button"
              className="btn primary pl-mob-panel-btn"
              onClick={() => setPanelOpen(true)}
            >
              <Icon name="sliders" size={15} />
              {sel ? 'Details' : 'Overview'}
            </button>
          )}
        </div>

        {panelOpen && (
          <aside className="pl-panel" aria-label="Inspector">
            <PlanInspector
              data={d}
              unit={plan.unit}
              devices={devices}
              sel={sel}
              onSelect={setSel}
              onUpdateNode={updateNode}
              onUpdateZone={updateZone}
              onUpdateBarrier={updateBarrier}
              onUpdateLink={updateLink}
              onUpdateLabel={updateLabel}
              onUpdateUnderlay={updateUnderlay}
              onAddZoneBySize={addZoneBySize}
              onQuickPlaceDevice={quickPlaceDevice}
              onStartLinkFrom={startLinkFrom}
              onDuplicateSel={duplicateSel}
              onRemoveSel={removeSel}
              onCloseMobile={mobile ? () => setPanelOpen(false) : undefined}
            />
          </aside>
        )}
      </div>

      {adding && (
        <AddNodeModal
          devices={devices}
          placedDeviceIds={placedDeviceIds}
          unit={plan.unit}
          onPick={placeNode}
          onClose={() => setAdding(false)}
        />
      )}
    </div>
  )
}
