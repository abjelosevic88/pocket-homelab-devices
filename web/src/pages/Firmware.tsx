// Firmware: per kind of device, the releases and which devices get one.
import { useEffect, useMemo, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { api, V1 } from '../lib/api'
import { kindIcon, seenLabel, useKinds } from '../lib/devices'
import type { Device, Firmware, Kind, OtaState, UpdateAllResult } from '../lib/types'
import { Icon } from '../components/icons'
import { Empty, Field, Loading, Modal, Segmented, Spinner, useAsync, useToast } from '../components/ui'
import { Select } from '../components/Select'
import { useCrumb, useOnChange } from '../components/Layout'
import { compareVersions, OtaLine, ReleasesCard, releasesFor } from '../components/Firmware'

const otaOf = (d: Device) => (d.status as { ota?: OtaState }).ota
const fwOf = (d: Device) => String((d.status as { fw?: string }).fw || '')

/** Why a device cannot take an update now ('' = it can); the server checks again. */
function blocked(d: Device): string {
  const ota = otaOf(d)
  if (d.demo) return 'a demo device'
  if (!d.last_seen_at) return 'not checked in yet'
  if (!ota) return 'its firmware cannot update itself (0.1.2 or later can)'
  if (ota.key === false) return 'no signing key in its firmware'
  if (ota.state === 'busy') return 'updating now'
  return ''
}

export default function FirmwarePage() {
  const { kind: kindParam } = useParams()
  const navigate = useNavigate()
  const kinds = useKinds()
  const otaKinds = useMemo(() => (kinds || []).filter(k => k.ota), [kinds])
  const kind = otaKinds.find(k => k.id === kindParam) || otaKinds[0]
  useCrumb('Firmware')
  const { data: all, reload: reloadFw } = useAsync(() => api.get<Firmware[]>(`${V1}/firmware`), [])
  const { data: devices, reload: reloadDevices } = useAsync(() => api.get<Device[]>(`${V1}/devices`), [])
  useOnChange(reloadDevices)
  useEffect(() => {
    const t = setInterval(() => { if (!document.hidden) reloadDevices() }, 8000)
    return () => clearInterval(t)
  }, [reloadDevices])
  if (!kinds || !all || !devices) return <Loading />
  if (!kind) return <div className="page"><Empty title="No device updates its own firmware" icon="cpu">None of the kinds of devices here can update itself yet.</Empty></div>
  const count = (k: Kind) => devices.filter(d => d.kind === k.id).length
  return (
    <div className="page fw-page">
      <div className="page-head">
        <div className="grow"><h2>Firmware</h2><p className="muted small">Releases for each kind of device, and which of your devices get one.</p></div>
      </div>
      {otaKinds.length > 1 && (
        <div className="scroll-x"><Segmented size="sm" value={kind.id} onChange={id => navigate(`/firmware/${id}`, { replace: true })} label="Kind of device"
          options={otaKinds.map(k => ({ value: k.id, label: `${k.name} (${count(k)})` }))} /></div>
      )}
      <div className="fw-kind-head">
        <span className="dev-ico"><Icon name={kindIcon(kind.icon)} size={20} /></span>
        <div><h3>{kind.name}</h3><p className="muted small">{count(kind) === 1 ? 'One device' : `${count(kind)} devices`} of this kind</p></div>
      </div>
      <ReleasesCard kind={kind} list={releasesFor(all, kind.id)} reload={reloadFw} />
      <DevicesCard key={kind.id} kind={kind} releases={releasesFor(all, kind.id)} devices={devices.filter(d => d.kind === kind.id)} reload={reloadDevices} />
    </div>
  )
}

function DevicesCard({ kind, releases, devices, reload }: { kind: Kind; releases: Firmware[]; devices: Device[]; reload: () => void }) {
  const [pick, setPick] = useState(releases[0] ? String(releases[0].id) : '')
  const rel = releases.find(f => String(f.id) === pick) || releases[0]
  const [force, setForce] = useState(false)
  const older = (d: Device) => !!rel && (compareVersions(fwOf(d), rel.version) ?? 0) < 0
  const can = (d: Device) => !blocked(d) && (force || older(d))
  const [sel, setSel] = useState<Set<number>>(() => new Set())
  const [touched, setTouched] = useState(false)
  // until the person picks, the devices on an older version are chosen
  useEffect(() => { if (!touched) setSel(new Set(devices.filter(d => !blocked(d) && older(d)).map(d => d.id))) }, [rel?.id, devices.map(d => d.id + fwOf(d)).join(), touched]) // eslint-disable-line react-hooks/exhaustive-deps
  const [plan, setPlan] = useState<UpdateAllResult | null>(null)
  const [busy, setBusy] = useState(false)
  const { toast } = useToast()
  const chosen = devices.filter(d => sel.has(d.id))
  const toggle = (id: number) => { setTouched(true); setSel(s => { const n = new Set(s); if (n.has(id)) n.delete(id); else n.add(id); return n }) }
  const choose = (ids: number[]) => { setTouched(true); setSel(new Set(ids)) }
  const ask = async () => {
    if (!rel || chosen.length === 0) return
    setBusy(true)
    try { setPlan(await api.post<UpdateAllResult>(`${V1}/firmware/${rel.id}/update`, { dry_run: true, force, device_ids: chosen.map(d => d.id) })) } catch (e) { toast((e as Error).message, 'err') } finally { setBusy(false) }
  }
  const run = async () => {
    if (!rel || !plan) return
    setPlan(null)
    setBusy(true)
    try {
      const r = await api.post<UpdateAllResult>(`${V1}/firmware/${rel.id}/update`, { confirm: true, force, device_ids: plan.queued.map(x => x.id) })
      toast(r.queued.length ? `${rel.version} goes to ${r.queued.map(x => x.name).join(', ')} at the next check-in` : 'Nothing was sent')
      setTouched(false)
      reload()
      window.dispatchEvent(new CustomEvent('pdev:changed'))
    } catch (e) { toast((e as Error).message, 'err') } finally { setBusy(false) }
  }
  return (
    <section className="card fw-devices">
      <div className="card-head"><h3><Icon name="cpu" size={16} />Devices</h3></div>
      {devices.length === 0 ? <p className="muted fw-empty">You have no {kind.name} yet.</p> : (<>
        <div className="fw-bar">
          <Field label="Firmware" group>
            {releases.length ? <Select value={rel ? String(rel.id) : ''} onChange={v => { setPick(v); setTouched(false) }} ariaLabel="Firmware"
              options={releases.map((x, i) => ({ value: String(x.id), label: `${x.version}${i === 0 ? ' (newest)' : ''}`, hint: x.file }))} /> : <span className="muted">upload a release first</span>}
          </Field>
          <label className="check-row"><input type="checkbox" checked={force} onChange={e => setForce(e.target.checked)} /><span>Force (same or older version too)</span></label>
          <span className="grow" />
          <span className="fw-pick muted small">Choose:
            <button type="button" className="linkish" onClick={() => choose(devices.filter(can).map(d => d.id))}>all that can</button>·
            <button type="button" className="linkish" onClick={() => choose(devices.filter(d => !blocked(d) && older(d)).map(d => d.id))}>older ones</button>·
            <button type="button" className="linkish" onClick={() => choose([])}>none</button>
          </span>
        </div>
        <div className="fw-table" role="table" aria-label={`${kind.name} devices`}>
          <div className="fw-tr fw-th" role="row"><span /><span>Device</span><span>Running</span><span>Slot</span><span>Update</span><span>Last check-in</span></div>
          {devices.map(d => {
            const why = blocked(d)
            const fw = fwOf(d)
            const cmp = rel ? compareVersions(fw, rel.version) : null
            return (
              <label key={d.id} className={`fw-tr ${why ? 'is-off' : ''} ${sel.has(d.id) ? 'is-on' : ''}`} role="row" title={why || undefined}>
                <span><input type="checkbox" checked={sel.has(d.id)} disabled={!!why} onChange={() => toggle(d.id)} aria-label={`Update ${d.name}`} /></span>
                <span className="fw-name"><Link to={`/devices/${d.id}`} onClick={e => e.stopPropagation()}><b>{d.name}</b></Link>{d.location && <span className="muted small"> · {d.location}</span>}{why && <div className="muted small">{why}</div>}</span>
                <span className="mono">{fw || '—'}{cmp !== null && rel && <span className={`tag ${cmp < 0 ? 'warn' : ''} fw-cmp`}>{cmp < 0 ? 'older' : cmp === 0 ? 'current' : 'newer'}</span>}</span>
                <span className="mono">{otaOf(d)?.slot || '—'}</span>
                <span><OtaLine ota={otaOf(d)} /></span>
                <span className="muted small"><span className={`dot-state ${d.state}`} /> {seenLabel(d)}</span>
              </label>
            )
          })}
        </div>
        <div className="fw-foot">
          <span className="muted small grow">{chosen.length === 0 ? 'Nothing chosen' : chosen.length === devices.length ? `All ${chosen.length} chosen` : `${chosen.length} of ${devices.length} chosen`}</span>
          <button type="button" className="btn primary" disabled={!rel || chosen.length === 0 || busy} onClick={ask}>{busy ? <Spinner /> : <Icon name="download" size={15} />}Update {chosen.length === 1 ? chosen[0].name : `${chosen.length} devices`}{rel ? ` to ${rel.version}` : ''}</button>
        </div>
      </>)}
      {plan && rel && <Modal title={`Update to ${rel.version}`} onClose={() => setPlan(null)} footer={<>
        <button type="button" className="btn ghost" onClick={() => setPlan(null)}>Cancel</button>
        <button type="button" className="btn primary" disabled={plan.queued.length === 0} onClick={run}>{plan.queued.length === 1 ? `Update ${plan.queued[0].name}` : `Update ${plan.queued.length} devices`}</button>
      </>}>
        <div className="stack">
          {plan.queued.length > 0
            ? <div className="fw-plan">{plan.queued.map(x => <span key={x.id} className="tag">{x.name} <span className="muted mono">{x.fw || '?'} → {rel.version}</span></span>)}</div>
            : <p className="muted">None of the chosen devices can take it now.</p>}
          {plan.skipped.length > 0 && <div className="muted small">Left out: {plan.skipped.map(x => `${x.name} (${x.why})`).join('; ')}</div>}
          {force && <p className="small"><b>Force</b> is on: devices install it even when they already run this version or a newer one.</p>}
          <div className="callout warn"><Icon name="rotate" size={15} /><div>{kind.presses ? <>Each button takes it with its <b>next press</b> (that can take days) and stays on for up to 3 minutes while it downloads.</> : <>Each device restarts into the new firmware at its next check-in.</>} One that cannot reach this server goes back to its old slot by itself.</div></div>
        </div>
      </Modal>}
    </section>
  )
}
