// Moving a device to another WiFi network: a one-time change, not a setting.
// The name and password go out once with the next check-in (a button: the
// next press) and the password is deleted on the server right after.
import React, { useEffect, useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { api, V1 } from '../lib/api'
import { ago } from '../lib/format'
import type { DeviceDetail, Kind, WiFiView } from '../lib/types'
import { Icon } from './icons'
import { Field, Modal, Spinner, useAsync, useToast } from './ui'

const bytes = (s: string) => new TextEncoder().encode(s).length
const HEX64 = /^[0-9A-Fa-f]{64}$/

/** The same rules as the server (and the device): 1–32 bytes; open, 8–63 plain characters or 64 hex digits. */
export function wifiProblem(ssid: string, pass: string, open: boolean): string {
  const n = bytes(ssid)
  if (n === 0) return 'Type the network name.'
  if (n > 32) return `The name is ${n} bytes, at most 32 fit (letters like č or ž take 2).`
  if (/[\t\r\n\0]/.test(ssid)) return 'The name is one line without tabs.'
  if (open) return ''
  if (pass === '****') return 'Type the password itself.'
  if (HEX64.test(pass)) return ''
  if (pass.length < 8 || pass.length > 63) return 'The password is 8 to 63 characters (or a 64-digit hex key). For an open network tick “Open network”.'
  if (/[^\x20-\x7e]/.test(pass)) return 'WiFi passwords use plain letters, digits and signs (no č, ž or emoji).'
  return ''
}

export function WiFiCard({ d, kind, reload }: { d: DeviceDetail; kind: Kind; reload: () => void }) {
  const dev = d.device
  const { toast } = useToast()
  const [sp, setSp] = useSearchParams()
  const { data, reload: reloadWifi } = useAsync(() => api.get<WiFiView>(`${V1}/devices/${dev.id}/wifi`), [dev.id, dev.last_seen_at])
  const [open, setOpen] = useState<null | { ssid: string }>(null)
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    if (sp.get('wifi') === 'move' && data) {
      if (data.can) setOpen({ ssid: '' })
      const n = new URLSearchParams(sp); n.delete('wifi'); setSp(n, { replace: true })
    }
  }, [sp, data, setSp])
  if (!data || !data.supported) return null
  const c = data.change
  const button = data.presses
  const cancel = async () => {
    setBusy(true)
    try { await api.del(`${V1}/devices/${dev.id}/wifi`); toast('Cancelled: nothing was sent, the password is deleted'); reloadWifi(); reload() } catch (e) { toast((e as Error).message, 'err') } finally { setBusy(false) }
  }
  let status: React.ReactNode = null
  if (c) {
    const to = <b>{c.ssid}</b>
    const pwOnly = c.ssid === c.old_ssid
    switch (c.shown) {
      case 'waiting':
        status = <div className="callout warn wifi-st"><Icon name="hourglass" size={15} /><div>
          <b>Waiting for the device.</b> {pwOnly ? <>A new password for {to}</> : <>{to}</>} goes out with its {button ? 'next press' : 'next check-in'}, once. <span className="muted-on">Asked {ago(c.created_at)}; dropped after 7 days if it never comes.</span>
          <div className="row mt"><button type="button" className="btn sm" disabled={busy} onClick={cancel}>{busy ? <Spinner /> : <Icon name="x" size={14} />}Cancel</button></div></div></div>
        break
      case 'sent':
        status = <div className="callout info wifi-st"><Icon name="send" size={15} /><div>
          <b>Sent, waiting for the device on {to}.</b> {button ? <>The button took it with its press {ago(c.sent_at)} and uses it from the next press on: <b>press it once more</b> to confirm.</> : <>Sent {ago(c.sent_at)}; the clock switches at once and should call in on the new network within a minute.</>}
          {c.insecure && <> <span className="bad">The password crossed the network over plain http.</span></>}</div></div>
        break
      case 'unconfirmed':
        status = <div className="callout danger wifi-st"><Icon name="alert" size={15} /><div>
          <b>Not confirmed.</b> Nothing from the clock for 10 minutes since {to} was sent ({ago(c.sent_at)}). If the name or password is wrong it cannot get back by itself: somebody has to be at the clock (after {kind.settings.find(s => s.key === 'ap_fallback_n') ? 'a few refused logins' : 'a while'} it opens its setup mode; a long press of its button does it at once).</div></div>
        break
      case 'done':
        status = <div className="callout ok wifi-st"><Icon name="check" size={15} /><div><b>Done.</b> {pwOnly ? <>The new password for {to} works</> : <>It is on {to}</>} since {ago(c.ended_at)}.</div></div>
        break
      case 'failed':
        status = <div className="callout danger wifi-st"><Icon name="alert" size={15} /><div><b>Did not work.</b> {c.reason}
          {!/changed at the device/.test(c.reason) && data.can && <div className="row mt"><button type="button" className="btn sm" onClick={() => setOpen({ ssid: c.ssid })}><Icon name="send" size={14} />Send it again</button></div>}</div></div>
        break
      default:
        status = <p className="muted small">Last change to {to} {c.shown === 'cancelled' ? 'was cancelled' : c.shown === 'expired' ? 'expired unsent' : 'was replaced'} {ago(c.ended_at || c.created_at)}.</p>
    }
  }
  const waiting = c && (c.shown === 'waiting' || c.shown === 'sent')
  return (
    <section className="card wifi-card">
      <div className="card-head"><h3><Icon name="wifi" size={16} />WiFi network</h3><span className="grow" />
        <button type="button" className="btn sm" disabled={!data.can} title={data.why_not || undefined} onClick={() => setOpen({ ssid: '' })}><Icon name="wifi" size={14} />{waiting ? 'Send another' : 'Move to another network'}</button>
      </div>
      <div className="card-body stack">
        <dl className="set-dl">
          <div><dt>Now on</dt><dd><b>{data.current_ssid || '—'}</b>{data.transport === 'http' && <span className="tag warn wifi-tag" title="This device talks to the server over plain http">plain http</span>}</dd></div>
        </dl>
        {!data.can && data.why_not && <p className="muted small">Cannot be moved from here: {data.why_not}.</p>}
        {status}
      </div>
      {open && <MoveDialog d={d} kind={kind} view={data} start={open.ssid} onClose={() => setOpen(null)} onDone={() => { setOpen(null); reloadWifi(); reload() }} />}
    </section>
  )
}

function MoveDialog({ d, kind, view, start, onClose, onDone }: { d: DeviceDetail; kind: Kind; view: WiFiView; start: string; onClose: () => void; onDone: () => void }) {
  const dev = d.device
  const { toast } = useToast()
  const [ssid, setSsid] = useState(start)
  const [pass, setPass] = useState('')
  const [openNet, setOpenNet] = useState(false)
  const [show, setShow] = useState(false)
  const [insecureOK, setInsecureOK] = useState(false)
  const [busy, setBusy] = useState(false)
  const problem = wifiProblem(ssid, openNet ? '' : pass, openNet)
  const http = view.transport === 'http'
  const button = view.presses
  const send = async () => {
    setBusy(true)
    try {
      await api.post(`${V1}/devices/${dev.id}/wifi`, { ssid, pass: openNet ? '' : pass, open: openNet, confirm: true, insecure_ok: insecureOK })
      setPass('')
      toast(button ? `${ssid} goes to ${dev.name} with its next press` : `${ssid} goes to ${dev.name} at its next check-in`)
      onDone()
    } catch (e) { toast((e as Error).message, 'err') } finally { setBusy(false) }
  }
  return (
    <Modal title={`Move ${dev.name} to another network`} onClose={onClose} footer={<>
      <button type="button" className="btn ghost" onClick={onClose}>Cancel</button>
      <button type="button" className="btn primary" disabled={!!problem || busy || (http && !insecureOK)} onClick={send}>{busy ? <Spinner /> : <Icon name="wifi" size={15} />}Move it</button>
    </>}>
      <div className="stack">
        {view.current_ssid && <p className="muted small">It is on <b>{view.current_ssid}</b> now.</p>}
        <Field label="Network name (SSID)" help={`${bytes(ssid)} of 32 bytes. 2.4 GHz networks only (802.11 b/g/n), no 5 GHz.`}>
          <input value={ssid} onChange={e => setSsid(e.target.value)} autoFocus spellCheck={false} autoComplete="off" />
        </Field>
        <label className="check-row"><input type="checkbox" checked={openNet} onChange={e => setOpenNet(e.target.checked)} /><span>Open network (no password)</span></label>
        {!openNet && <Field label="Password" help="8 to 63 characters, or a 64-digit hex key. Kept encrypted on the server only until it is sent, then deleted.">
          <span className="pw-field">
            <input type={show ? 'text' : 'password'} value={pass} onChange={e => setPass(e.target.value)} spellCheck={false} autoComplete="new-password" />
            <button type="button" className="btn ghost sm" onClick={() => setShow(s => !s)}>{show ? 'Hide' : 'Show'}</button>
          </span>
        </Field>}
        {(ssid || pass) && problem && <p className="bad small">{problem}</p>}
        <div className="callout warn"><Icon name="alert" size={15} /><div>
          <b>Check the name and password twice.</b> A wrong one disconnects the {kind.name}, and it does not go back to {view.current_ssid || 'the old network'} by itself: then <b>somebody has to be at the device</b> to set it up again.
          {button ? <> The button takes it with its <b>next press</b> and uses it from the press after.</> : <> The clock switches at once, at its next check-in.</>}
        </div></div>
        {http && <div className="callout danger"><Icon name="lock" size={15} /><div>
          This {kind.name} talks to the server over plain <b>http</b>: the password crosses your network <b>readable</b>.
          <label className="check-row mt"><input type="checkbox" checked={insecureOK} onChange={e => setInsecureOK(e.target.checked)} /><span>I understand, send it anyway</span></label>
        </div></div>}
        <p className="muted small">Sent once. If it does not work, nothing is retried by itself: you send it again from here.</p>
      </div>
    </Modal>
  )
}

