// Planner overview page: list your visual home/garden device maps with live SVG
// previews, create a new plan from a starter template, duplicate or delete plans.
import { useCallback, useEffect, useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { api, V1 } from '../lib/api'
import { useApp } from '../lib/app-context'
import { ago } from '../lib/format'
import {
  PLAN_KIND_META,
  fitView,
  normalizePlanData,
  starterData,
  type Plan,
  type PlanKind,
  type PlanUnit,
  type StarterKey,
} from '../lib/planner'
import { Icon } from '../components/icons'
import { announceChange, useDevices, useOnChange } from '../components/Layout'
import { PlanSvg } from '../components/planner/PlanSvg'
import { Confirm, Empty, Field, Loading, MenuButton, Modal, PageHeader, Segmented, errMsg, useToast } from '../components/ui'

function useIsDark(): boolean {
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

export default function PlannerPage() {
  const navigate = useNavigate()
  const { toast } = useToast()
  const { devices } = useDevices()
  const dark = useIsDark()

  const [plans, setPlans] = useState<Plan[] | null>(null)
  const [err, setErr] = useState('')
  const [creating, setCreating] = useState<{ open: boolean; starter: StarterKey; kind: PlanKind }>({
    open: false,
    starter: 'home',
    kind: 'home',
  })
  const [deleting, setDeleting] = useState<Plan | null>(null)

  const load = useCallback(() => {
    api
      .get<Plan[]>(`${V1}/plans`)
      .then(ps => {
        setPlans(ps)
        setErr('')
      })
      .catch(e => setErr(errMsg(e)))
  }, [])

  useEffect(() => { load() }, [load])
  useOnChange(load)

  const duplicate = async (p: Plan) => {
    try {
      const cp = await api.post<Plan>(`${V1}/plans/${p.id}/duplicate`)
      announceChange()
      toast(`Duplicated “${p.name}”`)
      navigate(`/planner/${cp.id}`)
    } catch (e) {
      toast(errMsg(e), 'err')
    }
  }

  const remove = async () => {
    if (!deleting) return
    try {
      await api.del(`${V1}/plans/${deleting.id}`)
      setDeleting(null)
      announceChange()
      load()
      toast('Plan deleted')
    } catch (e) {
      toast(errMsg(e), 'err')
    }
  }

  return (
    <div className="page">
      <PageHeader
        title="Planner"
        sub="Sketch your home or garden, place real and planned devices with their coverage, and link how they work together."
        actions={
          <button
            type="button"
            className="btn primary"
            onClick={() => setCreating({ open: true, starter: 'home', kind: 'home' })}
          >
            <Icon name="plus" size={15} strokeWidth={2.2} />New plan
          </button>
        }
      />

      {err && <div className="callout bad"><Icon name="alert" size={16} />{err}</div>}
      {!plans && !err && <Loading />}

      {plans && plans.length === 0 && (
        <Empty icon="map" title="No space plans yet">
          <p>Draw your rooms or garden, drop your sensors, cameras, plugs and switches on the map, and sketch how they connect.</p>
          <div className="row wrap" style={{ justifyContent: 'center', marginTop: 14 }}>
            <button type="button" className="btn primary" onClick={() => setCreating({ open: true, starter: 'home', kind: 'home' })}>
              <Icon name="home" size={15} />Start a home plan
            </button>
            <button type="button" className="btn" onClick={() => setCreating({ open: true, starter: 'garden', kind: 'garden' })}>
              <Icon name="sprout" size={15} />Start a garden plan
            </button>
            <button type="button" className="btn ghost" onClick={() => setCreating({ open: true, starter: 'blank', kind: 'mixed' })}>
              Blank canvas
            </button>
          </div>
        </Empty>
      )}

      {plans && plans.length > 0 && (
        <div className="pl-grid">
          {plans.map(p => {
            const data = normalizePlanData(p.data)
            const view = fitView(data, 360, 210, 18)
            const meta = PLAN_KIND_META[p.kind] || PLAN_KIND_META.home
            const connected = data.nodes.filter(n => n.device_id).length
            const planned = data.nodes.length - connected
            return (
              <article key={p.id} className="pl-card">
                <Link to={`/planner/${p.id}`} className="pl-card-thumb" aria-label={`Open ${p.name}`}>
                  {data.zones.length > 0 || data.nodes.length > 0 || data.barriers.length > 0 ? (
                    <PlanSvg
                      data={data}
                      unit={p.unit}
                      view={view}
                      width={360}
                      height={210}
                      dark={dark}
                      devices={devices}
                      showGrid={true}
                      showCoverage={true}
                      showLinks={true}
                      showReadings={false}
                      interactive={false}
                    />
                  ) : (
                    <div className="pl-card-blank">
                      <Icon name={meta.icon} size={24} />
                      <span>Empty canvas</span>
                    </div>
                  )}
                </Link>

                <div className="pl-card-body">
                  <div className="row">
                    <Link to={`/planner/${p.id}`} className="pl-card-title grow ellipsis">
                      {p.name}
                    </Link>
                    <MenuButton
                      label="Plan actions"
                      align="right"
                      width={180}
                      items={[
                        { label: 'Open', icon: 'map', onSelect: () => navigate(`/planner/${p.id}`) },
                        { label: 'Duplicate', icon: 'copy', onSelect: () => duplicate(p) },
                        'sep',
                        { label: 'Delete', icon: 'trash', danger: true, onSelect: () => setDeleting(p) },
                      ]}
                    >
                      <Icon name="more" size={16} />
                    </MenuButton>
                  </div>

                  <div className="pl-card-meta">
                    <span className="pill">
                      <Icon name={meta.icon} size={12} />
                      {meta.label}
                    </span>
                    <span className="muted small">
                      {[
                        `${data.zones.length} ${data.zones.length === 1 ? 'zone' : 'zones'}`,
                        `${data.nodes.length} ${data.nodes.length === 1 ? 'device' : 'devices'}${planned > 0 ? ` (${planned} planned)` : ''}`,
                        data.links.length > 0 ? `${data.links.length} ${data.links.length === 1 ? 'link' : 'links'}` : '',
                      ]
                        .filter(Boolean)
                        .join(' · ')}
                    </span>
                  </div>

                  {p.notes && <p className="muted small ellipsis pl-card-notes">{p.notes}</p>}
                  <div className="muted small pl-card-foot">Updated {ago(p.updated_at)}</div>
                </div>
              </article>
            )
          })}
        </div>
      )}

      {creating.open && (
        <NewPlanModal
          initialKind={creating.kind}
          initialStarter={creating.starter}
          onClose={() => setCreating(c => ({ ...c, open: false }))}
          onCreated={p => {
            setCreating(c => ({ ...c, open: false }))
            announceChange()
            navigate(`/planner/${p.id}`)
          }}
        />
      )}

      {deleting && (
        <Confirm
          title={`Delete “${deleting.name}”?`}
          message="This removes the canvas layout and visual links. Your real Pocket devices are not affected."
          confirmLabel="Delete plan"
          onCancel={() => setDeleting(null)}
          onConfirm={remove}
        />
      )}
    </div>
  )
}

function NewPlanModal({
  initialKind,
  initialStarter,
  onClose,
  onCreated,
}: {
  initialKind: PlanKind
  initialStarter: StarterKey
  onClose: () => void
  onCreated: (p: Plan) => void
}) {
  const { toast } = useToast()
  const [name, setName] = useState(
    initialStarter === 'garden' ? 'Backyard & garden' : initialStarter === 'home' ? 'Home floor plan' : '',
  )
  const [kind, setKind] = useState<PlanKind>(initialKind)
  const [starter, setStarter] = useState<StarterKey>(initialStarter)
  const [unit, setUnit] = useState<PlanUnit>('m')
  const [notes, setNotes] = useState('')
  const [busy, setBusy] = useState(false)

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!name.trim()) {
      toast('Give the plan a name', 'err')
      return
    }
    setBusy(true)
    try {
      const created = await api.post<Plan>(`${V1}/plans`, {
        name: name.trim(),
        kind,
        unit,
        notes: notes.trim(),
        data: starterData(starter),
      })
      onCreated(created)
    } catch (err) {
      toast(errMsg(err), 'err')
      setBusy(false)
    }
  }

  return (
    <Modal
      title="New space plan"
      onClose={onClose}
      footer={
        <>
          <button type="button" className="btn" onClick={onClose}>Cancel</button>
          <button type="submit" form="new-plan-form" className="btn primary" disabled={busy || !name.trim()}>
            {busy ? 'Creating…' : 'Create plan'}
          </button>
        </>
      }
    >
      <form id="new-plan-form" className="stack" onSubmit={submit}>
        <Field label="Name">
          <input
            autoFocus
            value={name}
            onChange={e => setName(e.target.value)}
            placeholder="Ground floor, Backyard, Garage…"
            maxLength={100}
          />
        </Field>

        <Field label="Space type" group>
          <Segmented<PlanKind>
            label="Space type"
            value={kind}
            onChange={k => {
              setKind(k)
              if (k === 'garden' && starter === 'home') setStarter('garden')
              if (k === 'home' && starter === 'garden') setStarter('home')
            }}
            options={[
              { value: 'home', label: 'Home' },
              { value: 'garden', label: 'Garden' },
              { value: 'mixed', label: 'Home & garden' },
            ]}
          />
        </Field>

        <Field label="Start with" group help="You can reshape, add or delete any zone after creating.">
          <Segmented<StarterKey>
            label="Starter layout"
            value={starter}
            onChange={setStarter}
            options={[
              { value: 'home', label: 'Home rooms' },
              { value: 'garden', label: 'Garden & yard' },
              { value: 'blank', label: 'Blank canvas' },
            ]}
          />
        </Field>

        <Field label="Units" group>
          <Segmented<PlanUnit>
            label="Measurement unit"
            value={unit}
            onChange={setUnit}
            options={[
              { value: 'm', label: 'Metres (m)' },
              { value: 'ft', label: 'Feet (ft)' },
            ]}
          />
        </Field>

        <Field label="Notes (optional)">
          <textarea
            rows={2}
            value={notes}
            onChange={e => setNotes(e.target.value)}
            placeholder="e.g. Ground floor sensors, porch camera, and patio WiFi plan"
          />
        </Field>
      </form>
    </Modal>
  )
}
