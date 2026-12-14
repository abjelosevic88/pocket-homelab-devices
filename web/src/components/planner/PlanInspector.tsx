// Right-hand inspector panel for the space planner: edits the selected zone,
// barrier, device node, visual link, or label — or shows the plan overview,
// quick room/zone builder, unplaced devices, and background trace picture.
import React, { useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import type { Device } from '../../lib/types'
import { stateLabel } from '../../lib/devices'
import {
  BARRIER_KINDS,
  BLUEPRINTS,
  LINK_KINDS,
  ZONE_PRESETS,
  blueprintOf,
  cmToUnit,
  compressUnderlayFile,
  dist,
  fmtArea,
  fmtLen,
  linkKindOf,
  pointInPolygon,
  polygonAreaCm2,
  unitToCm,
  zonePresetOf,
  type BarrierKind,
  type CoverageShape,
  type LinkKind,
  type PlanBarrier,
  type PlanData,
  type PlanLabel,
  type PlanLink,
  type PlanNode,
  type PlanUnderlay,
  type PlanUnit,
  type PlanZone,
  type ZonePreset,
} from '../../lib/planner'
import { Icon } from '../icons'
import { Select } from '../Select'
import { Segmented, Switch, errMsg, useToast } from '../ui'
import type { Sel } from './PlanSvg'

const COV_COLORS = ['#0369a1', '#0891b2', '#16a34a', '#d97706', '#7c3aed', '#dc2626']
const ZONE_COLORS = ['', '#f3e8d8', '#e4eff6', '#dcf0d5', '#cde4c3', '#efe2ce', '#e5e7eb', '#d2eef8']

const LINK_SUGGESTIONS: Record<LinkKind, string[]> = {
  trigger: ['Short press → toggle', 'Motion → turn on', 'Alert → notify', 'Dry soil → water'],
  network: ['WiFi', 'Ethernet', 'Zigbee', 'LoRa'],
  power: ['PoE cable', '230V mains', '12V / 24V line', 'Solar'],
  note: ['Same circuit', 'Backup pair', 'Same room'],
}

export interface PlanInspectorProps {
  data: PlanData
  unit: PlanUnit
  devices: Device[]
  sel: Sel | null
  onSelect: (s: Sel | null) => void
  onUpdateNode: (id: string, patch: Partial<PlanNode>, history?: boolean) => void
  onUpdateZone: (id: string, patch: Partial<PlanZone>, history?: boolean) => void
  onUpdateBarrier: (id: string, patch: Partial<PlanBarrier>, history?: boolean) => void
  onUpdateLink: (id: string, patch: Partial<PlanLink>, history?: boolean) => void
  onUpdateLabel: (id: string, patch: Partial<PlanLabel>, history?: boolean) => void
  onUpdateUnderlay: (u: PlanUnderlay | null) => void
  onAddZoneBySize: (name: string, preset: ZonePreset, wCm: number, hCm: number) => void
  onQuickPlaceDevice: (d: Device) => void
  onStartLinkFrom: (nodeId: string) => void
  onDuplicateSel: () => void
  onRemoveSel: () => void
  onCloseMobile?: () => void
}

export function PlanInspector({
  data,
  unit,
  devices,
  sel,
  onSelect,
  onUpdateNode,
  onUpdateZone,
  onUpdateBarrier,
  onUpdateLink,
  onUpdateLabel,
  onUpdateUnderlay,
  onAddZoneBySize,
  onQuickPlaceDevice,
  onStartLinkFrom,
  onDuplicateSel,
  onRemoveSel,
  onCloseMobile,
}: PlanInspectorProps) {
  const { toast } = useToast()
  const fileRef = useRef<HTMLInputElement>(null)
  const [newZoneName, setNewZoneName] = useState('')
  const [newZonePreset, setNewZonePreset] = useState<ZonePreset>('room')
  const [newZoneW, setNewZoneW] = useState(unit === 'ft' ? '14' : '4')
  const [newZoneD, setNewZoneD] = useState(unit === 'ft' ? '12' : '3.5')
  const [busyImg, setBusyImg] = useState(false)

  const devMap = new Map<number, Device>()
  for (const d of devices) devMap.set(d.id, d)
  const placedIds = new Set(data.nodes.map(n => n.device_id).filter((x): x is number => typeof x === 'number' && x > 0))
  const unplaced = devices.filter(d => !placedIds.has(d.id))

  const handleUploadTrace = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    e.target.value = ''
    if (!file) return
    setBusyImg(true)
    try {
      const img = await compressUnderlayFile(file)
      onUpdateUnderlay({ src: img.src, x: 0, y: 0, w: img.w, h: img.h, opacity: 0.45, locked: false })
      toast('Picture added underneath — trace your zones and devices over it')
    } catch (err) {
      toast(errMsg(err), 'err')
    } finally {
      setBusyImg(false)
    }
  }

  // ---- Node Inspector ----
  if (sel?.kind === 'node') {
    const node = data.nodes.find(n => n.id === sel.id)
    if (!node) return null
    const dev = node.device_id ? devMap.get(node.device_id) : undefined
    const bp = blueprintOf(dev ? dev.kind : node.blueprint)
    const cov = node.coverage || { shape: 'none' as CoverageShape, radius: 400, angle: 100, heading: 90 }
    const nodeLinks = data.links.filter(l => l.from === node.id || l.to === node.id)

    const setCov = (patch: Partial<NonNullable<PlanNode['coverage']>>, history = true) => {
      const next = {
        shape: cov.shape,
        radius: cov.radius || 400,
        angle: cov.angle ?? 100,
        heading: cov.heading ?? 90,
        color: cov.color,
        ...patch,
      }
      onUpdateNode(node.id, { coverage: next.shape === 'none' ? { shape: 'none', radius: next.radius, angle: next.angle, heading: next.heading, color: next.color } : next }, history)
    }

    return (
      <div className="pl-insp">
        <div className="pl-insp-head">
          <span className="pl-insp-ico" style={{ '--c': bp.color } as React.CSSProperties}>
            <Icon name={bp.icon} size={16} />
          </span>
          <h3 className="grow ellipsis">{node.label || bp.name}</h3>
          <button type="button" className="btn ghost icon-only sm" onClick={() => onSelect(null)} title="Back to plan overview">
            <Icon name="x" size={16} />
          </button>
        </div>

        <div className="pl-insp-body">
          {dev ? (
            <div className="pl-dev-card">
              <div className="row">
                <span className={`dot-state ${dev.state}`} />
                <strong className="grow ellipsis">{dev.name}</strong>
                <Link to={`/devices/${dev.id}`} className="btn ghost sm">
                  Open <Icon name="external" size={13} />
                </Link>
              </div>
              <div className="muted small">
                {[dev.location, dev.kind_name, stateLabel(dev)].filter(Boolean).join(' · ')}
              </div>
            </div>
          ) : (
            <div className="pl-insp-sw">
              <span>Planned (not installed yet)</span>
              <Switch checked={node.planned !== false} onChange={v => onUpdateNode(node.id, { planned: v })} label="Planned device" size="sm" />
            </div>
          )}

          <label className="pl-f">
            <span>Label on plan</span>
            <input
              value={node.label}
              onChange={e => onUpdateNode(node.id, { label: e.target.value }, false)}
              onBlur={() => onUpdateNode(node.id, { label: node.label })}
              placeholder={bp.name}
            />
          </label>

          <div className="pl-f">
            <span>Connected Pocket device</span>
            <Select
              value={node.device_id ? String(node.device_id) : ''}
              onChange={val => {
                if (!val) {
                  onUpdateNode(node.id, { device_id: null, planned: true })
                } else {
                  const picked = devMap.get(Number(val))
                  if (picked) {
                    onUpdateNode(node.id, {
                      device_id: picked.id,
                      blueprint: picked.kind,
                      label: picked.name,
                      planned: false,
                    })
                  }
                }
              }}
              clearLabel="Unlink (keep as planned)"
              placeholder="Not linked to a real device"
              options={devices.map(d => ({
                value: String(d.id),
                label: d.name,
                hint: [d.location, d.kind_name].filter(Boolean).join(' · '),
              }))}
            />
          </div>

          {!dev && (
            <div className="pl-f">
              <span>Device type</span>
              <Select
                value={node.blueprint}
                onChange={val => {
                  const nextBp = blueprintOf(val)
                  onUpdateNode(node.id, {
                    blueprint: val,
                    coverage: nextBp.defaultCoverage ? { ...nextBp.defaultCoverage } : node.coverage,
                  })
                }}
                options={BLUEPRINTS.map(b => ({ value: b.id, label: b.name, group: b.category }))}
              />
            </div>
          )}

          <div className="pl-sec">
            <h4>Coverage / field of view</h4>
            <Segmented<CoverageShape>
              size="sm"
              label="Coverage shape"
              value={cov.shape}
              onChange={shape => {
                const rad = cov.radius > 0 ? cov.radius : (bp.defaultCoverage?.radius || 450)
                setCov({ shape, radius: rad, angle: cov.angle ?? bp.defaultCoverage?.angle ?? 100, heading: cov.heading ?? 90 })
              }}
              options={[
                { value: 'none', label: 'Off' },
                { value: 'cone', label: 'Cone' },
                { value: 'circle', label: 'Circle' },
              ]}
            />

            {cov.shape !== 'none' && (
              <>
                <div className="pl-f">
                  <div className="row">
                    <span className="grow">Reach</span>
                    <span className="muted small">{fmtLen(cov.radius, unit)}</span>
                  </div>
                  <input
                    type="range"
                    min={80}
                    max={2500}
                    step={20}
                    value={cov.radius}
                    onChange={e => setCov({ radius: Number(e.target.value) }, false)}
                    onMouseUp={() => setCov({ radius: cov.radius }, true)}
                    onTouchEnd={() => setCov({ radius: cov.radius }, true)}
                  />
                </div>

                {cov.shape === 'cone' && (
                  <>
                    <div className="pl-f">
                      <div className="row">
                        <span className="grow">Field of view angle</span>
                        <span className="muted small">{Math.round(cov.angle ?? 100)}°</span>
                      </div>
                      <input
                        type="range"
                        min={20}
                        max={260}
                        step={5}
                        value={cov.angle ?? 100}
                        onChange={e => setCov({ angle: Number(e.target.value) }, false)}
                        onMouseUp={() => setCov({ angle: cov.angle ?? 100 }, true)}
                        onTouchEnd={() => setCov({ angle: cov.angle ?? 100 }, true)}
                      />
                    </div>
                    <div className="pl-f">
                      <div className="row">
                        <span className="grow">Aim direction</span>
                        <span className="muted small">{Math.round(((cov.heading ?? 90) % 360 + 360) % 360)}°</span>
                      </div>
                      <div className="row">
                        <input
                          type="range"
                          min={0}
                          max={355}
                          step={5}
                          value={((cov.heading ?? 90) % 360 + 360) % 360}
                          onChange={e => setCov({ heading: Number(e.target.value) }, false)}
                          onMouseUp={() => setCov({ heading: cov.heading ?? 90 }, true)}
                          onTouchEnd={() => setCov({ heading: cov.heading ?? 90 }, true)}
                        />
                        <button
                          type="button"
                          className="btn sm"
                          title="Rotate 45°"
                          onClick={() => setCov({ heading: ((cov.heading ?? 90) + 45) % 360 })}
                        >
                          <Icon name="rotate" size={14} />
                        </button>
                      </div>
                      <span className="muted small">Tip: drag the dot at the tip of the cone to aim and resize.</span>
                    </div>
                  </>
                )}

                <div className="pl-swatches">
                  {COV_COLORS.map(c => (
                    <button
                      key={c}
                      type="button"
                      className={`pl-swatch ${(cov.color || bp.color) === c ? 'on' : ''}`}
                      style={{ background: c }}
                      aria-label={`Coverage colour ${c}`}
                      onClick={() => setCov({ color: c })}
                    />
                  ))}
                </div>
              </>
            )}
          </div>

          <div className="pl-sec">
            <div className="row">
              <h4 className="grow">Visual links ({nodeLinks.length})</h4>
              <button type="button" className="btn sm" onClick={() => onStartLinkFrom(node.id)}>
                <Icon name="link" size={13} />Link
              </button>
            </div>
            {nodeLinks.length === 0 ? (
              <p className="muted small">Not linked to another device yet. Use Link to sketch triggers, WiFi or cabling.</p>
            ) : (
              <div className="pl-list">
                {nodeLinks.map(l => {
                  const otherId = l.from === node.id ? l.to : l.from
                  const other = data.nodes.find(x => x.id === otherId)
                  const lk = linkKindOf(l.kind)
                  const dir = l.from === node.id ? '→' : '←'
                  return (
                    <button key={l.id} type="button" className="pl-list-row" onClick={() => onSelect({ kind: 'link', id: l.id })}>
                      <span className="pl-dot" style={{ background: lk.color }} />
                      <span className="grow ellipsis">
                        {dir} {other?.label || 'Device'}
                        {l.label && <small className="muted"> · {l.label}</small>}
                      </span>
                    </button>
                  )
                })}
              </div>
            )}
          </div>

          <label className="pl-f">
            <span>Notes</span>
            <textarea
              rows={2}
              value={node.notes || ''}
              onChange={e => onUpdateNode(node.id, { notes: e.target.value }, false)}
              onBlur={() => onUpdateNode(node.id, { notes: node.notes || '' })}
              placeholder="Mounting height, cable run, planned role…"
            />
          </label>

          <div className="pl-actions">
            <button type="button" className="btn sm" onClick={onDuplicateSel}>
              <Icon name="copy" size={14} />Duplicate
            </button>
            <button type="button" className="btn danger sm" onClick={onRemoveSel}>
              <Icon name="trash" size={14} />Remove
            </button>
          </div>
        </div>
      </div>
    )
  }

  // ---- Link Inspector ----
  if (sel?.kind === 'link') {
    const link = data.links.find(l => l.id === sel.id)
    if (!link) return null
    const fromNode = data.nodes.find(n => n.id === link.from)
    const toNode = data.nodes.find(n => n.id === link.to)
    const lk = linkKindOf(link.kind)
    return (
      <div className="pl-insp">
        <div className="pl-insp-head">
          <span className="pl-insp-ico" style={{ '--c': lk.color } as React.CSSProperties}>
            <Icon name="link" size={16} />
          </span>
          <h3 className="grow">Device link</h3>
          <button type="button" className="btn ghost icon-only sm" onClick={() => onSelect(null)}>
            <Icon name="x" size={16} />
          </button>
        </div>
        <div className="pl-insp-body">
          <div className="pl-link-pair">
            <button type="button" className="pl-chip-btn" onClick={() => fromNode && onSelect({ kind: 'node', id: fromNode.id })}>
              {fromNode?.label || 'Source'}
            </button>
            <Icon name="arrow-right" size={14} className="muted" />
            <button type="button" className="pl-chip-btn" onClick={() => toNode && onSelect({ kind: 'node', id: toNode.id })}>
              {toNode?.label || 'Target'}
            </button>
            <button
              type="button"
              className="btn ghost sm"
              title="Swap direction"
              onClick={() => onUpdateLink(link.id, { from: link.to, to: link.from })}
            >
              Flip
            </button>
          </div>

          <div className="pl-f">
            <span>Link type</span>
            <Select
              value={link.kind}
              onChange={v => onUpdateLink(link.id, { kind: v as LinkKind })}
              options={LINK_KINDS.map(k => ({ value: k.id, label: k.label, hint: k.help }))}
            />
          </div>

          <label className="pl-f">
            <span>Label</span>
            <input
              value={link.label || ''}
              onChange={e => onUpdateLink(link.id, { label: e.target.value }, false)}
              onBlur={() => onUpdateLink(link.id, { label: link.label || '' })}
              placeholder="e.g. Short press → coffee on"
            />
          </label>

          <div className="pl-chips">
            {LINK_SUGGESTIONS[link.kind].map(s => (
              <button key={s} type="button" className="pl-sugg" onClick={() => onUpdateLink(link.id, { label: s })}>
                {s}
              </button>
            ))}
          </div>

          <label className="pl-f">
            <span>Notes (for future command / wiring)</span>
            <textarea
              rows={3}
              value={link.notes || ''}
              onChange={e => onUpdateLink(link.id, { notes: e.target.value }, false)}
              onBlur={() => onUpdateLink(link.id, { notes: link.notes || '' })}
              placeholder="Write what should happen when triggered, or cable/signal notes…"
            />
          </label>

          <div className="pl-actions">
            <button type="button" className="btn danger sm" onClick={onRemoveSel}>
              <Icon name="trash" size={14} />Remove link
            </button>
          </div>
        </div>
      </div>
    )
  }

  // ---- Zone Inspector ----
  if (sel?.kind === 'zone') {
    const zone = data.zones.find(z => z.id === sel.id)
    if (!zone) return null
    const area = polygonAreaCm2(zone.points)
    const insideNodes = data.nodes.filter(n => pointInPolygon({ x: n.x, y: n.y }, zone.points))
    return (
      <div className="pl-insp">
        <div className="pl-insp-head">
          <span className="pl-insp-ico">
            <Icon name="square" size={16} />
          </span>
          <h3 className="grow ellipsis">{zone.name || 'Zone'}</h3>
          <button type="button" className="btn ghost icon-only sm" onClick={() => onSelect(null)}>
            <Icon name="x" size={16} />
          </button>
        </div>
        <div className="pl-insp-body">
          <label className="pl-f">
            <span>Name</span>
            <input
              value={zone.name}
              onChange={e => onUpdateZone(zone.id, { name: e.target.value }, false)}
              onBlur={() => onUpdateZone(zone.id, { name: zone.name })}
              placeholder="Living room, Lawn, Shed…"
            />
          </label>

          <div className="pl-f">
            <span>Area type</span>
            <Select
              value={zone.preset}
              onChange={v => onUpdateZone(zone.id, { preset: v as ZonePreset, color: undefined })}
              options={ZONE_PRESETS.map(p => ({ value: p.id, label: p.label, group: p.group }))}
            />
          </div>

          <div className="pl-stats">
            <span><b>{fmtArea(area, unit)}</b> area</span>
            <span><b>{zone.points.length}</b> corners</span>
            <span><b>{insideNodes.length}</b> devices</span>
          </div>

          <div className="pl-f">
            <span>Tint</span>
            <div className="pl-swatches">
              {ZONE_COLORS.map((c, idx) => (
                <button
                  key={idx}
                  type="button"
                  className={`pl-swatch ${(zone.color || '') === c ? 'on' : ''}`}
                  style={{ background: c || zonePresetOf(zone.preset).fillLight }}
                  title={c ? c : 'Preset default'}
                  onClick={() => onUpdateZone(zone.id, { color: c || undefined })}
                />
              ))}
            </div>
          </div>

          {insideNodes.length > 0 && (
            <div className="pl-sec">
              <h4>Devices in this area</h4>
              <div className="pl-list">
                {insideNodes.map(n => {
                  const bp = blueprintOf(n.blueprint)
                  return (
                    <button key={n.id} type="button" className="pl-list-row" onClick={() => onSelect({ kind: 'node', id: n.id })}>
                      <span className="pl-dot" style={{ background: bp.color }} />
                      <span className="grow ellipsis">{n.label || bp.name}</span>
                    </button>
                  )
                })}
              </div>
            </div>
          )}

          <p className="muted small">Drag any corner dot on the canvas to reshape this area.</p>

          <div className="pl-actions">
            <button type="button" className="btn sm" onClick={onDuplicateSel}>
              <Icon name="copy" size={14} />Duplicate
            </button>
            <button type="button" className="btn danger sm" onClick={onRemoveSel}>
              <Icon name="trash" size={14} />Remove
            </button>
          </div>
        </div>
      </div>
    )
  }

  // ---- Barrier Inspector ----
  if (sel?.kind === 'barrier') {
    const b = data.barriers.find(x => x.id === sel.id)
    if (!b) return null
    return (
      <div className="pl-insp">
        <div className="pl-insp-head">
          <span className="pl-insp-ico"><Icon name="segment" size={16} /></span>
          <h3 className="grow">Boundary / Wall</h3>
          <button type="button" className="btn ghost icon-only sm" onClick={() => onSelect(null)}><Icon name="x" size={16} /></button>
        </div>
        <div className="pl-insp-body">
          <Segmented<BarrierKind>
            size="sm"
            label="Boundary type"
            value={b.kind}
            onChange={kind => onUpdateBarrier(b.id, { kind })}
            options={BARRIER_KINDS.map(k => ({ value: k.id, label: k.label }))}
          />
          <div className="pl-stats">
            <span>Length <b>{fmtLen(dist(b.a, b.b), unit)}</b></span>
          </div>
          <p className="muted small">Drag either endpoint on the canvas to adjust.</p>
          <div className="pl-actions">
            <button type="button" className="btn danger sm" onClick={onRemoveSel}>
              <Icon name="trash" size={14} />Remove
            </button>
          </div>
        </div>
      </div>
    )
  }

  // ---- Label Inspector ----
  if (sel?.kind === 'label') {
    const lb = data.labels.find(x => x.id === sel.id)
    if (!lb) return null
    return (
      <div className="pl-insp">
        <div className="pl-insp-head">
          <span className="pl-insp-ico"><Icon name="type" size={16} /></span>
          <h3 className="grow">Text label</h3>
          <button type="button" className="btn ghost icon-only sm" onClick={() => onSelect(null)}><Icon name="x" size={16} /></button>
        </div>
        <div className="pl-insp-body">
          <label className="pl-f">
            <span>Text</span>
            <input
              value={lb.text}
              onChange={e => onUpdateLabel(lb.id, { text: e.target.value }, false)}
              onBlur={() => onUpdateLabel(lb.id, { text: lb.text })}
              placeholder="Water tap, North, Fuse box…"
            />
          </label>
          <div className="pl-actions">
            <button type="button" className="btn danger sm" onClick={onRemoveSel}>
              <Icon name="trash" size={14} />Remove
            </button>
          </div>
        </div>
      </div>
    )
  }

  // ---- Plan Overview (nothing selected) ----
  const connectedCount = data.nodes.filter(n => n.device_id && devMap.has(n.device_id)).length
  const plannedCount = data.nodes.length - connectedCount

  return (
    <div className="pl-insp">
      <div className="pl-insp-head">
        <span className="pl-insp-ico"><Icon name="map" size={16} /></span>
        <h3 className="grow">Overview</h3>
        {onCloseMobile && (
          <button type="button" className="btn ghost icon-only sm pl-insp-close" onClick={onCloseMobile} aria-label="Close panel">
            <Icon name="x" size={16} />
          </button>
        )}
      </div>

      <div className="pl-insp-body">
        <div className="pl-stats">
          <span><b>{data.zones.length}</b> zones</span>
          <span><b>{connectedCount}</b> connected</span>
          <span><b>{plannedCount}</b> planned</span>
          <span><b>{data.links.length}</b> links</span>
        </div>

        {/* Zones list */}
        {data.zones.length > 0 && (
          <div className="pl-sec">
            <h4>Zones ({data.zones.length})</h4>
            <div className="pl-list">
              {data.zones.map(z => {
                const pr = zonePresetOf(z.preset)
                return (
                  <button key={z.id} type="button" className="pl-list-row" onClick={() => onSelect({ kind: 'zone', id: z.id })}>
                    <span className="pl-zone-swatch" style={{ background: z.color || pr.fillLight }} />
                    <span className="grow ellipsis">{z.name || pr.label}</span>
                    <span className="muted small">{fmtArea(polygonAreaCm2(z.points), unit)}</span>
                  </button>
                )
              })}
            </div>
          </div>
        )}

        {/* Quick add zone by size */}
        <form
          className="pl-sec"
          onSubmit={e => {
            e.preventDefault()
            const w = Math.max(0.5, Number(newZoneW) || 4)
            const d = Math.max(0.5, Number(newZoneD) || 3.5)
            onAddZoneBySize(newZoneName.trim() || zonePresetOf(newZonePreset).label, newZonePreset, unitToCm(w, unit), unitToCm(d, unit))
            setNewZoneName('')
          }}
        >
          <h4>Add a room or zone by size</h4>
          <input
            value={newZoneName}
            onChange={e => setNewZoneName(e.target.value)}
            placeholder="Living room, Lawn, Shed…"
          />
          <Select
            value={newZonePreset}
            onChange={v => setNewZonePreset(v as ZonePreset)}
            options={ZONE_PRESETS.map(p => ({ value: p.id, label: p.label, group: p.group }))}
          />
          <div className="pl-size-grid">
            <label className="pl-f">
              <span>Width ({unit})</span>
              <input type="number" step="0.1" min="0.5" max="200" value={newZoneW} onChange={e => setNewZoneW(e.target.value)} />
            </label>
            <label className="pl-f">
              <span>Depth ({unit})</span>
              <input type="number" step="0.1" min="0.5" max="200" value={newZoneD} onChange={e => setNewZoneD(e.target.value)} />
            </label>
          </div>
          <button type="submit" className="btn sm">
            <Icon name="plus" size={14} />Add zone
          </button>
        </form>

        {/* Devices on this plan */}
        {data.nodes.length > 0 && (
          <div className="pl-sec">
            <h4>Devices on plan ({data.nodes.length})</h4>
            <div className="pl-list">
              {data.nodes.map(n => {
                const dev = n.device_id ? devMap.get(n.device_id) : undefined
                const bp = blueprintOf(dev ? dev.kind : n.blueprint)
                return (
                  <button key={n.id} type="button" className="pl-list-row" onClick={() => onSelect({ kind: 'node', id: n.id })}>
                    {dev ? <span className={`dot-state ${dev.state}`} /> : <span className="pl-dot dashed" style={{ borderColor: bp.color }} />}
                    <span className="grow ellipsis">{n.label || dev?.name || bp.name}</span>
                    {!dev && <span className="muted small">planned</span>}
                  </button>
                )
              })}
            </div>
          </div>
        )}

        {/* Unplaced real devices */}
        {unplaced.length > 0 && (
          <div className="pl-sec">
            <h4>Your devices not on this plan</h4>
            <div className="pl-chips">
              {unplaced.slice(0, 12).map(d => (
                <button key={d.id} type="button" className="pl-sugg" onClick={() => onQuickPlaceDevice(d)}>
                  + {d.name}
                </button>
              ))}
            </div>
          </div>
        )}

        {/* Trace over a picture */}
        <div className="pl-sec">
          <h4>Trace over a picture</h4>
          <p className="muted small">Put a floor plan, hand sketch, or satellite garden screenshot under the canvas and draw over it.</p>
          <input ref={fileRef} type="file" accept="image/*" hidden onChange={handleUploadTrace} />
          {data.underlay?.src ? (
            <>
              <div className="pl-f">
                <div className="row">
                  <span className="grow">Opacity</span>
                  <span className="muted small">{Math.round(data.underlay.opacity * 100)}%</span>
                </div>
                <input
                  type="range"
                  min={0.1}
                  max={0.95}
                  step={0.05}
                  value={data.underlay.opacity}
                  onChange={e => onUpdateUnderlay({ ...data.underlay!, opacity: Number(e.target.value) })}
                />
              </div>
              <label className="pl-f">
                <span>Picture width ({unit})</span>
                <input
                  type="number"
                  step="0.5"
                  min="1"
                  max="500"
                  value={cmToUnit(data.underlay.w, unit)}
                  onChange={e => {
                    const nextW = Math.max(100, unitToCm(Number(e.target.value) || 12, unit))
                    const ratio = data.underlay!.h / Math.max(1, data.underlay!.w)
                    onUpdateUnderlay({ ...data.underlay!, w: nextW, h: Math.round(nextW * ratio) })
                  }}
                />
              </label>
              <div className="pl-insp-sw">
                <span>Lock picture in place</span>
                <Switch
                  checked={!!data.underlay.locked}
                  onChange={locked => onUpdateUnderlay({ ...data.underlay!, locked })}
                  label="Lock picture"
                  size="sm"
                />
              </div>
              <div className="pl-actions">
                <button type="button" className="btn sm" disabled={busyImg} onClick={() => fileRef.current?.click()}>
                  <Icon name="image" size={14} />Replace
                </button>
                <button type="button" className="btn danger sm" onClick={() => onUpdateUnderlay(null)}>
                  <Icon name="trash" size={14} />Remove
                </button>
              </div>
            </>
          ) : (
            <button type="button" className="btn sm" disabled={busyImg} onClick={() => fileRef.current?.click()}>
              <Icon name="image" size={14} />{busyImg ? 'Preparing…' : 'Choose a picture'}
            </button>
          )}
        </div>
      </div>
    </div>
  )
}
