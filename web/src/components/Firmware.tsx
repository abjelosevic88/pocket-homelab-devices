// Firmware updates (OTA): the store of releases (Settings → Firmware) and the
// firmware card of a device that updates itself.
import { useEffect, useMemo, useRef, useState } from 'react'
import { api, ApiError, V1 } from '../lib/api'
import { useApp } from '../lib/app-context'
import { fmtBytes, ago } from '../lib/format'
import { when } from '../lib/devices'
import type { Command, DeviceDetail, Firmware, Kind, OtaState, UpdateAllResult } from '../lib/types'
import { Icon } from './icons'
import { Confirm, Empty, Field, Loading, Modal, Spinner, useAsync, useToast } from './ui'
import { Select } from './Select'

/** Compares the numbers of two versions ("0.1.2", "v0.1.10-dirty"); null when either has none. */
export function compareVersions(a?: string, b?: string): number | null {
  const pa = a?.match(/\d+(?:\.\d+)*/)?.[0], pb = b?.match(/\d+(?:\.\d+)*/)?.[0]
  if (!pa || !pb) return null
  const xa = pa.split('.').map(Number), xb = pb.split('.').map(Number)
  for (let i = 0; i < Math.max(xa.length, xb.length); i++) {
    const d = (xa[i] || 0) - (xb[i] || 0)
    if (d) return d < 0 ? -1 : 1
  }
  return 0
}

/** Releases of one kind, highest version first (newest upload when equal). */
export function releasesFor(list: Firmware[], kind: string): Firmware[] {
  return list.filter(f => f.kind === kind).sort((a, b) => -(compareVersions(a.version, b.version) ?? 0) || b.uploaded_at.localeCompare(a.uploaded_at))
}

const otaOf = (d: DeviceDetail) => (d.device.status as { ota?: OtaState }).ota
const fwOf = (d: DeviceDetail) => String((d.device.status as { fw?: string }).fw || '')

// ---- the device's firmware card ----

export function FirmwareCard({ d, kind, reload }: { d: DeviceDetail; kind: Kind; reload: () => void }) {
  const dev = d.device
  const ota = otaOf(d)
  const fw = fwOf(d)
  const { data: store, reload: reloadStore } = useAsync(() => api.get<Firmware[]>(`${V1}/firmware`), [])
  const { data: cmds, reload: reloadCmds } = useAsync(() => api.get<Command[]>(`${V1}/devices/${dev.id}/commands?limit=20`), [dev.id, dev.last_seen_at, dev.queued])
  const [open, setOpen] = useState(false)
  const releases = useMemo(() => releasesFor(store || [], kind.id), [store, kind.id])
  const newer = releases.find(f => (compareVersions(f.version, fw) ?? 0) > 0)
  const last = cmds?.find(c => c.name === 'ota_update')
  const onWay = last && (last.state === 'queued' || last.state === 'sent')
  const busy = ota?.state === 'busy'
  let why = ''
  if (!dev.last_seen_at) why = 'It has not checked in yet.'
  else if (!ota) why = 'This firmware cannot update itself (it reports no update status). 0.1.2 or later can.'
  else if (ota.key === false) why = 'This firmware has no signing key built in, so it refuses every update.'
  else if (busy) why = 'It is updating right now.'
  else if (onWay) why = 'An update is on its way.'
  else if (store && releases.length === 0) why = 'No firmware in the store yet: upload one under Settings → Firmware.'
  return (
    <section className="card fw-card">
      <div className="card-head">
        <h3><Icon name="cpu" size={16} />Firmware</h3>
        <button type="button" className="btn sm" disabled={!!why} title={why || undefined} onClick={() => { reloadStore(); setOpen(true) }}><Icon name="download" size={14} />Update firmware</button>
      </div>
      <dl className="set-dl">
        <div><dt>Running</dt><dd className="mono">{fw || '—'}{newer && !busy && <span className="tag info fw-newer">{newer.version} in the store</span>}</dd></div>
        <div><dt>Slot</dt><dd className="mono">{ota?.slot || '—'}</dd></div>
        <div><dt>Update</dt><dd><OtaLine ota={ota} /></dd></div>
        {last && <div><dt>Last sent</dt><dd><span className="muted small">{String(last.args.version || '')} · {last.state === 'queued' ? 'waiting for the next check-in' : last.state === 'sent' ? 'sent, no answer yet' : last.state === 'cancelled' ? 'withdrawn' : last.result || last.state}{last.args.force ? ' · forced' : ''} · {ago(last.created_at)}</span></dd></div>}
      </dl>
      {why && dev.last_seen_at && !busy && !onWay && <p className="muted small mt">{why}</p>}
      {open && <UpdateDialog d={d} kind={kind} releases={releases} onClose={() => setOpen(false)} onDone={() => { setOpen(false); reloadCmds(); reload() }} />}
    </section>
  )
}

function OtaLine({ ota }: { ota?: OtaState }) {
  if (!ota) return <span className="muted">not reported</span>
  return (
    <span className="ota-line">
      {ota.state === 'busy' && <span className="ota-busy"><span className="tag pending"><Spinner size={11} />Downloading{ota.percent !== undefined ? ` ${ota.percent} %` : ''}</span>{ota.percent !== undefined && <span className="progress"><span style={{ width: `${Math.max(0, Math.min(100, ota.percent))}%` }} /></span>}</span>}
      {ota.state === 'failed' && <span className="tag bad"><Icon name="alert" size={12} />Failed: {ota.msg || 'no reason given'}</span>}
      {ota.state === 'idle' && !ota.pending && <span className="muted">idle</span>}
      {ota.pending && <span className="tag warn" title="The clock runs the new firmware but has not confirmed it yet. If it cannot reach the server, it goes back to the old slot by itself."><Icon name="hourglass" size={12} />New firmware not yet confirmed</span>}
      {ota.key === false && <span className="tag bad"><Icon name="lock" size={12} />No signing key</span>}
    </span>
  )
}

function UpdateDialog({ d, kind, releases, onClose, onDone }: { d: DeviceDetail; kind: Kind; releases: Firmware[]; onClose: () => void; onDone: () => void }) {
  const dev = d.device
  const { toast } = useToast()
  const fw = fwOf(d)
  const [pick, setPick] = useState(releases[0] ? String(releases[0].id) : '')
  const [force, setForce] = useState(false)
  const [busy, setBusy] = useState(false)
  const f = releases.find(x => String(x.id) === pick)
  const cmp = f ? compareVersions(f.version, fw) : null
  const base = (dev.last_base || d.server_url || '').replace(/\/+$/, '')
  const send = async () => {
    if (!f) return
    setBusy(true)
    try {
      await api.post(`${V1}/devices/${dev.id}/firmware`, { firmware_id: f.id, force, confirm: true })
      toast(`${f.version} goes to ${dev.name} at its next check-in`)
      onDone()
    } catch (e) { toast((e as Error).message, 'err') } finally { setBusy(false) }
  }
  return (
    <Modal title={`Update ${dev.name}`} onClose={onClose} footer={<>
      <button type="button" className="btn ghost" onClick={onClose}>Cancel</button>
      <button type="button" className="btn primary" disabled={!f || busy} onClick={send}>{busy ? <Spinner /> : <Icon name="download" size={15} />}Update to {f?.version || '…'}</button>
    </>}>
      <div className="stack">
        <Field label="Firmware" group>
          <Select value={pick} onChange={setPick} ariaLabel="Firmware" options={releases.map((x, i) => ({ value: String(x.id), label: `${x.version}${i === 0 ? ' (newest)' : ''}`, hint: `${x.file} · ${fmtBytes(x.size)}` }))} />
        </Field>
        <p className="muted small">It runs <b className="mono">{fw || 'an unknown version'}</b> now{f && cmp !== null && cmp <= 0 ? <> — <b>{f.version}</b> is {cmp === 0 ? 'the same version' : 'older'}; the clock may skip it unless you force it</> : null}.</p>
        <label className="check-row"><input type="checkbox" checked={force} onChange={e => setForce(e.target.checked)} /><span>Force: install it even if it is the same or an older version</span></label>
        {f && <p className="muted small">The {kind.name} fetches <code className="wrap-any">{base}/fw/{f.file}</code> (and its <code>.sig</code>), the address it uses for its check-ins.</p>}
        <div className="callout warn"><Icon name="rotate" size={15} /><div>The clock restarts into the new firmware. A firmware that cannot reach this server goes back to the old slot by itself. The update starts at its next check-in.</div></div>
      </div>
    </Modal>
  )
}

/** How a command line shows an ota_update. */
export function otaArgs(c: Command): string {
  const a = c.args as { version?: string; url?: string; force?: boolean }
  return [a.version, a.url, a.force ? 'forced' : ''].filter(Boolean).join(' · ')
}

// ---- the store (Settings → Firmware) ----

export function FirmwareStore() {
  const { user } = useApp()
  const { toast } = useToast()
  const admin = user?.role === 'admin'
  const { data, error, reload } = useAsync(() => api.get<Firmware[]>(`${V1}/firmware`), [])
  const [busy, setBusy] = useState(false)
  const [drag, setDrag] = useState(false)
  const [del, setDel] = useState<Firmware | null>(null)
  const [all, setAll] = useState<{ f: Firmware; plan: UpdateAllResult } | null>(null)
  const input = useRef<HTMLInputElement>(null)
  useEffect(() => { if (!drag) return; const off = () => setDrag(false); window.addEventListener('dragend', off); return () => window.removeEventListener('dragend', off) }, [drag])

  const send = async (files: File[]) => {
    const fd = new FormData()
    files.forEach(f => fd.append('files', f, f.name))
    setBusy(true)
    try {
      const res = await fetch(`${V1}/firmware`, { method: 'POST', body: fd, credentials: 'same-origin' })
      const j = await res.json().catch(() => ({}))
      if (!res.ok) throw new ApiError(res.status, j.error || res.statusText, j)
      toast(`Stored ${j.file} (${j.version})`)
      reload()
    } catch (e) { toast((e as Error).message, 'err') } finally { setBusy(false); if (input.current) input.current.value = '' }
  }
  const remove = async (f: Firmware) => {
    setDel(null)
    try { await api.del(`${V1}/firmware/${f.id}`); toast(`Deleted ${f.file}`); reload() } catch (e) { toast((e as Error).message, 'err') }
  }
  const planAll = async (f: Firmware) => {
    try { setAll({ f, plan: await api.post<UpdateAllResult>(`${V1}/firmware/${f.id}/update-all`, { dry_run: true }) }) } catch (e) { toast((e as Error).message, 'err') }
  }
  const runAll = async (force: boolean) => {
    if (!all) return
    const f = all.f
    setAll(null)
    try {
      const r = await api.post<UpdateAllResult>(`${V1}/firmware/${f.id}/update-all`, { confirm: true, force })
      toast(r.queued.length ? `${f.version} goes to ${r.queued.map(x => x.name).join(', ')}` : 'No device needed it')
      window.dispatchEvent(new CustomEvent('pdev:changed'))
    } catch (e) { toast((e as Error).message, 'err') }
  }
  if (error) return <div className="callout danger"><Icon name="alert" size={15} /><span>{error}</span></div>
  if (!data) return <Loading />
  return (
    <div className="stack loose">
      {admin && (
        <section className={`set-section fw-drop ${drag ? 'is-drag' : ''}`} onDragOver={e => { e.preventDefault(); setDrag(true) }} onDragLeave={() => setDrag(false)}
          onDrop={e => { e.preventDefault(); setDrag(false); send(Array.from(e.dataTransfer.files)) }}>
          <div className="set-section-head"><h3><Icon name="upload" size={16} />Upload a release</h3></div>
          <div className="set-section-body">
            <p className="muted">Choose or drop both files together: <code>&lt;name&gt;.bin</code> and <code>&lt;name&gt;.bin.sig</code> (from <code>scripts/ota-sign.py</code>). They are kept byte for byte; the clock checks the signature itself with the key built into its firmware.</p>
            <label className="btn primary mt">{busy ? <Spinner /> : <Icon name="upload" size={15} />}{busy ? 'Uploading…' : 'Choose .bin and .bin.sig…'}
              <input ref={input} type="file" multiple accept=".bin,.sig,application/octet-stream,text/plain" hidden disabled={busy} onChange={e => e.target.files && send(Array.from(e.target.files))} />
            </label>
          </div>
        </section>
      )}
      {data.length === 0 ? <Empty title="No firmware yet" icon="cpu">{admin ? 'Upload a release above.' : 'An admin uploads releases here.'}</Empty> : (
        <section className="set-section fw-list-sec">
          <div className="set-section-head"><h3><Icon name="archive" size={16} />Releases</h3></div>
          <div className="fw-list">
            {data.map(f => (
              <div key={f.id} className="fw-row">
                <div className="grow">
                  <div><b className="mono">{f.version}</b> <span className="muted small">{f.project}</span></div>
                  <div className="muted small"><a href={`/fw/${encodeURIComponent(f.file)}`} className="mono">{f.file}</a> · {fmtBytes(f.size)} · <a href={`/fw/${encodeURIComponent(f.file)}.sig`}>.sig</a></div>
                  <div className="muted small mono wrap-any" title="SHA-256 of the .bin">sha256 {f.sha256}</div>
                  <div className="muted small">{f.uploaded_by ? `${f.uploaded_by}, ` : ''}{when(f.uploaded_at)}</div>
                </div>
                <div className="row">
                  <button type="button" className="btn sm" onClick={() => planAll(f)} title="Every clock on an older version gets it at its next check-in">Update all clocks…</button>
                  {admin && <button type="button" className="btn ghost sm icon-only" aria-label="Delete" title="Delete" onClick={() => setDel(f)}><Icon name="trash" size={14} /></button>}
                </div>
              </div>
            ))}
          </div>
        </section>
      )}
      {del && <Confirm title={`Delete ${del.file}?`} confirmLabel="Delete" message="Both files are removed and no longer served. A clock in the middle of downloading it fails and keeps its old firmware." onCancel={() => setDel(null)} onConfirm={() => remove(del)} />}
      {all && <UpdateAllDialog f={all.f} plan={all.plan} onClose={() => setAll(null)} onRun={runAll} />}
    </div>
  )
}

function UpdateAllDialog({ f, plan, onClose, onRun }: { f: Firmware; plan: UpdateAllResult; onClose: () => void; onRun: (force: boolean) => void }) {
  return (
    <Modal title={`Update all clocks to ${f.version}`} onClose={onClose} footer={<>
      <button type="button" className="btn ghost" onClick={onClose}>Cancel</button>
      <button type="button" className="btn primary" disabled={plan.queued.length === 0} onClick={() => onRun(false)}>Update {plan.queued.length === 1 ? 'one clock' : `${plan.queued.length} clocks`}</button>
    </>}>
      <div className="stack">
        {plan.queued.length > 0
          ? <p>{plan.queued.map(x => <span key={x.id} className="tag">{x.name} <span className="muted mono">{x.fw}</span></span>)}</p>
          : <p className="muted">No clock runs an older version, or every one is busy.</p>}
        {plan.skipped.length > 0 && <div className="muted small">Left out: {plan.skipped.map(x => `${x.name} (${x.why})`).join('; ')}</div>}
        <div className="callout warn"><Icon name="rotate" size={15} /><div>Each clock restarts into the new firmware at its next check-in. One that cannot reach this server goes back to its old slot by itself.</div></div>
      </div>
    </Modal>
  )
}
