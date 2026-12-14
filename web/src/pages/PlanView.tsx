// Single space plan page: full-bleed interactive canvas editor with plan header,
// unit toggle, rename/notes dialog, duplicate and delete.
import { useCallback, useEffect, useState } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { api, V1 } from '../lib/api'
import { PLAN_KIND_META, type Plan, type PlanKind, type PlanUnit } from '../lib/planner'
import { Icon } from '../components/icons'
import { announceChange, useCrumb, useDevices } from '../components/Layout'
import { PlanEditor } from '../components/planner/PlanEditor'
import { Confirm, Field, Loading, MenuButton, Modal, Segmented, errMsg, useToast } from '../components/ui'

export default function PlanViewPage() {
  const { id } = useParams()
  const navigate = useNavigate()
  const { toast } = useToast()
  const { devices } = useDevices()

  const [plan, setPlan] = useState<Plan | null>(null)
  const [err, setErr] = useState('')
  const [editingMeta, setEditingMeta] = useState(false)
  const [deleting, setDeleting] = useState(false)

  const load = useCallback(() => {
    if (!id) return
    api
      .get<Plan>(`${V1}/plans/${id}`)
      .then(p => {
        setPlan(p)
        setErr('')
      })
      .catch(e => setErr(errMsg(e)))
  }, [id])

  useEffect(() => { load() }, [load])
  useCrumb(plan?.name)

  const saveMeta = async (patch: { name?: string; kind?: PlanKind; unit?: PlanUnit; notes?: string }) => {
    if (!plan) return
    try {
      const updated = await api.put<Plan>(`${V1}/plans/${plan.id}`, { ...patch, revision: plan.revision })
      setPlan(updated)
      announceChange()
      setEditingMeta(false)
    } catch (e) {
      toast(errMsg(e), 'err')
    }
  }

  const duplicate = async () => {
    if (!plan) return
    try {
      const cp = await api.post<Plan>(`${V1}/plans/${plan.id}/duplicate`)
      announceChange()
      toast(`Duplicated “${plan.name}”`)
      navigate(`/planner/${cp.id}`)
    } catch (e) {
      toast(errMsg(e), 'err')
    }
  }

  const remove = async () => {
    if (!plan) return
    try {
      await api.del(`${V1}/plans/${plan.id}`)
      announceChange()
      toast('Plan deleted')
      navigate('/planner')
    } catch (e) {
      toast(errMsg(e), 'err')
    }
  }

  if (err) {
    return (
      <div className="pl-page pl-pad">
        <div className="callout bad">
          <Icon name="alert" size={16} />
          <span className="grow">{err}</span>
          <button type="button" className="btn sm" onClick={() => navigate('/planner')}>Back to Planner</button>
        </div>
      </div>
    )
  }

  if (!plan) {
    return (
      <div className="pl-page pl-pad">
        <Loading />
      </div>
    )
  }

  const meta = PLAN_KIND_META[plan.kind] || PLAN_KIND_META.home

  return (
    <div className="pl-page">
      <div className="pl-head">
        <div className="pl-head-title">
          <span className="pl-head-ico"><Icon name={meta.icon} size={15} /></span>
          <h2 className="ellipsis">{plan.name}</h2>
          <span className="pill">{meta.label}</span>
          {plan.notes && <span className="muted small ellipsis pl-head-notes">{plan.notes}</span>}
        </div>
        <div className="row">
          <Segmented<PlanUnit>
            size="sm"
            label="Measurement unit"
            value={plan.unit}
            onChange={unit => saveMeta({ unit })}
            options={[
              { value: 'm', label: 'm' },
              { value: 'ft', label: 'ft' },
            ]}
          />
          <MenuButton
            label="Plan options"
            align="right"
            width={190}
            items={[
              { label: 'Rename & details', icon: 'edit', onSelect: () => setEditingMeta(true) },
              { label: 'Duplicate plan', icon: 'copy', onSelect: duplicate },
              'sep',
              { label: 'Delete plan', icon: 'trash', danger: true, onSelect: () => setDeleting(true) },
            ]}
          >
            <Icon name="more" size={17} />
          </MenuButton>
        </div>
      </div>

      <PlanEditor
        plan={plan}
        devices={devices || []}
        onSaved={updated => setPlan(updated)}
      />

      {editingMeta && (
        <PlanMetaModal
          plan={plan}
          onClose={() => setEditingMeta(false)}
          onSave={saveMeta}
        />
      )}

      {deleting && (
        <Confirm
          title={`Delete “${plan.name}”?`}
          message="This removes the canvas layout and visual links. Your real Pocket devices are not affected."
          confirmLabel="Delete plan"
          onCancel={() => setDeleting(false)}
          onConfirm={remove}
        />
      )}
    </div>
  )
}

function PlanMetaModal({
  plan,
  onClose,
  onSave,
}: {
  plan: Plan
  onClose: () => void
  onSave: (patch: { name: string; kind: PlanKind; unit: PlanUnit; notes: string }) => Promise<void>
}) {
  const [name, setName] = useState(plan.name)
  const [kind, setKind] = useState<PlanKind>(plan.kind)
  const [unit, setUnit] = useState<PlanUnit>(plan.unit)
  const [notes, setNotes] = useState(plan.notes)
  const [busy, setBusy] = useState(false)

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!name.trim()) return
    setBusy(true)
    await onSave({ name: name.trim(), kind, unit, notes: notes.trim() })
    setBusy(false)
  }

  return (
    <Modal
      title="Plan details"
      onClose={onClose}
      footer={
        <>
          <button type="button" className="btn" onClick={onClose}>Cancel</button>
          <button type="submit" form="plan-meta-form" className="btn primary" disabled={busy || !name.trim()}>
            {busy ? 'Saving…' : 'Save'}
          </button>
        </>
      }
    >
      <form id="plan-meta-form" className="stack" onSubmit={submit}>
        <Field label="Name">
          <input autoFocus value={name} onChange={e => setName(e.target.value)} maxLength={100} />
        </Field>
        <Field label="Space type" group>
          <Segmented<PlanKind>
            label="Space type"
            value={kind}
            onChange={setKind}
            options={[
              { value: 'home', label: 'Home' },
              { value: 'garden', label: 'Garden' },
              { value: 'mixed', label: 'Home & garden' },
            ]}
          />
        </Field>
        <Field label="Units" group>
          <Segmented<PlanUnit>
            label="Units"
            value={unit}
            onChange={setUnit}
            options={[
              { value: 'm', label: 'Metres (m)' },
              { value: 'ft', label: 'Feet (ft)' },
            ]}
          />
        </Field>
        <Field label="Notes">
          <textarea rows={3} value={notes} onChange={e => setNotes(e.target.value)} maxLength={2000} />
        </Field>
      </form>
    </Modal>
  )
}
