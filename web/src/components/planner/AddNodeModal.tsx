// Modal to drop either a connected Pocket device or a planned/future/dumb device onto the canvas.
import { useMemo, useState } from 'react'
import type { Device } from '../../lib/types'
import { stateLabel } from '../../lib/devices'
import { BLUEPRINTS, fmtLen, type Blueprint, type PlanUnit } from '../../lib/planner'
import { Icon } from '../icons'
import { Modal, Tabs } from '../ui'

export interface NodePick {
  device_id?: number | null
  blueprint: string
  label: string
  planned: boolean
  coverage?: Blueprint['defaultCoverage']
}

export function AddNodeModal({
  devices,
  placedDeviceIds,
  unit,
  onPick,
  onClose,
}: {
  devices: Device[]
  placedDeviceIds: Set<number>
  unit: PlanUnit
  onPick: (pick: NodePick) => void
  onClose: () => void
}) {
  const [tab, setTab] = useState<'yours' | 'catalog'>(() => (devices.length > 0 ? 'yours' : 'catalog'))
  const [q, setQ] = useState('')
  const query = q.trim().toLowerCase()

  const filteredDevices = useMemo(() => {
    if (!query) return devices
    return devices.filter(d =>
      d.name.toLowerCase().includes(query) ||
      d.location.toLowerCase().includes(query) ||
      d.kind_name.toLowerCase().includes(query),
    )
  }, [devices, query])

  const groupedBlueprints = useMemo(() => {
    const groups: [Blueprint['category'], Blueprint[]][] = []
    for (const bp of BLUEPRINTS) {
      if (query && !bp.name.toLowerCase().includes(query) && !bp.summary.toLowerCase().includes(query) && !bp.category.toLowerCase().includes(query)) {
        continue
      }
      const g = groups.find(x => x[0] === bp.category)
      if (g) g[1].push(bp)
      else groups.push([bp.category, [bp]])
    }
    return groups
  }, [query])

  return (
    <Modal title="Place a device on the plan" onClose={onClose} size="lg" className="pl-add-modal">
      <Tabs
        value={tab}
        onChange={setTab}
        tabs={[
          { id: 'yours', label: `Your devices (${devices.length})`, icon: 'cpu' },
          { id: 'catalog', label: 'Planned & other gear', icon: 'camera' },
        ]}
      />

      <div className="pl-add-search">
        <Icon name="search" size={15} />
        <input
          type="search"
          placeholder={tab === 'yours' ? 'Filter your devices by name or room…' : 'Search cameras, sprinklers, WiFi AP, relays…'}
          value={q}
          onChange={e => setQ(e.target.value)}
        />
      </div>

      {tab === 'yours' ? (
        <div className="pl-add-list">
          {filteredDevices.length === 0 ? (
            <p className="muted small pl-add-empty">
              {devices.length === 0
                ? 'You have not added any real devices yet. Switch to "Planned & other gear" to sketch your network ahead of time.'
                : 'No devices match that filter.'}
            </p>
          ) : (
            filteredDevices.map(d => {
              const bp = BLUEPRINTS.find(b => b.id === d.kind)
              const already = placedDeviceIds.has(d.id)
              return (
                <button
                  key={d.id}
                  type="button"
                  className="pl-add-row"
                  onClick={() =>
                    onPick({
                      device_id: d.id,
                      blueprint: d.kind,
                      label: d.name,
                      planned: false,
                      coverage: bp?.defaultCoverage ? { ...bp.defaultCoverage } : undefined,
                    })
                  }
                >
                  <span className="pl-add-ico" style={{ '--c': bp?.color || 'var(--accent)' } as React.CSSProperties}>
                    <Icon name={bp?.icon || 'cpu'} size={17} />
                  </span>
                  <span className="grow">
                    <span className="pl-add-name">
                      <span className={`dot-state ${d.state}`} />
                      {d.name}
                    </span>
                    <span className="muted small">
                      {[d.location, d.kind_name, stateLabel(d)].filter(Boolean).join(' · ')}
                    </span>
                  </span>
                  {already ? <span className="pill">On plan</span> : <span className="pl-add-cta">Place</span>}
                </button>
              )
            })
          )}
        </div>
      ) : (
        <div className="pl-add-catalog">
          {groupedBlueprints.map(([cat, items]) => (
            <div key={cat} className="pl-cat-sec">
              <h4 className="pl-cat-h">{cat}</h4>
              <div className="pl-cat-grid">
                {items.map(bp => (
                  <button
                    key={bp.id}
                    type="button"
                    className="pl-cat-tile"
                    onClick={() =>
                      onPick({
                        device_id: null,
                        blueprint: bp.id,
                        label: bp.name,
                        planned: true,
                        coverage: bp.defaultCoverage ? { ...bp.defaultCoverage } : undefined,
                      })
                    }
                  >
                    <span className="pl-add-ico lg" style={{ '--c': bp.color } as React.CSSProperties}>
                      <Icon name={bp.icon} size={18} />
                    </span>
                    <span className="pl-cat-name">{bp.name}</span>
                    <span className="pl-cat-sub">
                      {bp.defaultCoverage
                        ? bp.defaultCoverage.shape === 'cone'
                          ? `${bp.defaultCoverage.angle ?? 100}° · ${fmtLen(bp.defaultCoverage.radius, unit)}`
                          : `${fmtLen(bp.defaultCoverage.radius, unit)} radius`
                        : bp.summary.split(',')[0]}
                    </span>
                  </button>
                ))}
              </div>
            </div>
          ))}
          {groupedBlueprints.length === 0 && <p className="muted small pl-add-empty">Nothing matches that search.</p>}
        </div>
      )}
    </Modal>
  )
}
