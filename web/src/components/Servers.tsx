// Settings → Servers: your SSH sign-ins for a Smart button press that runs a command.
import React, { useState } from 'react'
import { api, V1 } from '../lib/api'
import type { SSHServer } from '../lib/types'
import { Icon } from './icons'
import { Confirm, CopyField, Empty, Field, Loading, Modal, Segmented, Spinner, errMsg, useAsync, useToast } from './ui'

export function Servers() {
  const { toast } = useToast()
  const { data, reload } = useAsync(() => api.get<SSHServer[]>(`${V1}/servers`), [])
  const [edit, setEdit] = useState<SSHServer | 'new' | null>(null)
  const [del, setDel] = useState<SSHServer | null>(null)
  const [testing, setTesting] = useState<number | null>(null)
  const test = async (s: SSHServer) => {
    setTesting(s.id)
    try {
      const r = await api.post<{ ok: boolean; message: string; took_ms: number }>(`${V1}/servers/${s.id}/test`)
      toast(`${r.message} (${r.took_ms} ms)`, r.ok ? 'ok' : 'err')
      reload()
    } catch (e) { toast(errMsg(e), 'err') } finally { setTesting(null) }
  }
  const trust = async (s: SSHServer) => {
    try { await api.post(`${V1}/servers/${s.id}/trust-again`); toast(`The next sign-in learns ${s.name}'s identity again`); reload() } catch (e) { toast(errMsg(e), 'err') }
  }
  return (
    <div className="stack loose">
      <div className="callout info"><Icon name="info" size={15} /><div>A Smart button press can run a command on one of these over SSH (the button's <b>What a press does → Run a command</b>). Passwords and keys are stored encrypted and never shown again. For this box itself use <code>host.docker.internal</code>.</div></div>
      <div className="row"><button type="button" className="btn primary" onClick={() => setEdit('new')}><Icon name="plus" size={15} />Add a server</button></div>
      {!data ? <Loading /> : data.length === 0 ? <Empty icon="server" title="No servers yet">Add one to run commands on it from a button.</Empty> :
        <div className="srv-list">
          {data.map(s => (
            <div key={s.id} className="srv-row">
              <Icon name="server" size={16} className="muted" />
              <div className="grow srv-main">
                <div className="ellipsis"><b>{s.name}</b></div>
                <div className="muted small ellipsis mono">{s.username}@{s.host}{s.port !== 22 ? `:${s.port}` : ''} · {s.has_key ? 'key' : ''}{s.has_key && s.has_password ? ' + ' : ''}{s.has_password ? 'password' : ''}{s.host_key ? '' : ' · not signed in yet'}</div>
              </div>
              <button type="button" className="btn sm" disabled={testing !== null} onClick={() => test(s)}>{testing === s.id ? <Spinner /> : <Icon name="check" size={14} />}Test</button>
              <button type="button" className="btn sm ghost icon-only" aria-label={`Edit ${s.name}`} onClick={() => setEdit(s)}><Icon name="edit" size={14} /></button>
              <button type="button" className="btn sm ghost icon-only danger-text" aria-label={`Delete ${s.name}`} onClick={() => setDel(s)}><Icon name="trash" size={14} /></button>
              {s.host_key && <button type="button" className="btn sm ghost srv-trust" onClick={() => trust(s)} title="After reinstalling the server">Trust it again</button>}
            </div>
          ))}
        </div>}
      {edit && <ServerModal server={edit === 'new' ? undefined : edit} onClose={() => setEdit(null)} onSaved={() => { reload(); setEdit(null) }} />}
      {del && <Confirm title={`Delete ${del.name}?`} message="A button that runs a command on it fails until you pick another server." confirmLabel="Delete" onCancel={() => setDel(null)}
        onConfirm={async () => { try { await api.del(`${V1}/servers/${del.id}`); reload() } catch (e) { toast(errMsg(e), 'err') } setDel(null) }} />}
    </div>
  )
}

type How = 'password' | 'key' | 'generate'

function ServerModal({ server, onClose, onSaved }: { server?: SSHServer; onClose: () => void; onSaved: (s: SSHServer) => void }) {
  const { toast } = useToast()
  const [f, setF] = useState({ name: server?.name || '', host: server?.host || '', port: String(server?.port || 22), username: server?.username || '', password: '', private_key: '' })
  const [how, setHow] = useState<How>(server?.has_key ? 'key' : server ? 'password' : 'generate')
  const [busy, setBusy] = useState(false)
  const [saved, setSaved] = useState<SSHServer | null>(null)
  const set = (k: keyof typeof f, v: string) => setF(x => ({ ...x, [k]: v }))
  const save = async (e: React.FormEvent) => {
    e.preventDefault()
    setBusy(true)
    const body: Record<string, unknown> = { name: f.name, host: f.host, port: Number(f.port) || 22, username: f.username }
    if (how === 'password' && f.password) body.password = f.password
    if (how === 'password' && f.password && server?.has_key) body.clear_key = true
    if (how === 'key' && f.private_key) { body.private_key = f.private_key; if (f.password) body.password = f.password }
    if (how === 'generate' && !(server?.has_key && server.public_key)) body.generate_key = true
    if (how === 'generate' && server?.has_password) body.clear_password = true
    try {
      const s = server ? await api.put<SSHServer>(`${V1}/servers/${server.id}`, body) : await api.post<SSHServer>(`${V1}/servers`, body)
      toast(server ? 'Server saved' : 'Server added')
      if (body.generate_key) setSaved(s); else onSaved(s)
    } catch (err) { toast(errMsg(err), 'err') } finally { setBusy(false) }
  }
  if (saved) return (
    <Modal title={`Allow this key on ${saved.name}`} onClose={() => onSaved(saved)} footer={<button type="button" className="btn primary" onClick={() => onSaved(saved)}>Done</button>}>
      <div className="stack">
        <p>Add this line to <code>~/.ssh/authorized_keys</code> of <b>{saved.username}</b> on the server, then press <b>Test</b>:</p>
        <CopyField value={saved.public_key} label="Public key" />
        <p className="muted small">Or on the server: <code>echo '{saved.public_key}' &gt;&gt; ~/.ssh/authorized_keys</code>. The private half never leaves Devices.</p>
      </div>
    </Modal>
  )
  return (
    <Modal title={server ? `Edit ${server.name}` : 'Add a server'} onClose={onClose}
      footer={<><button type="button" className="btn" onClick={onClose}>Cancel</button><button type="submit" form="srv-form" className="btn primary" disabled={busy}>{busy && <Spinner />}Save</button></>}>
      <form id="srv-form" onSubmit={save} className="stack">
        <Field label="Name"><input value={f.name} onChange={e => set('name', e.target.value)} placeholder="Home server" maxLength={80} required autoFocus /></Field>
        <div className="two-col tight">
          <Field label="Address" help="This box itself: host.docker.internal"><input value={f.host} onChange={e => set('host', e.target.value)} placeholder="192.168.1.10" required spellCheck={false} /></Field>
          <Field label="SSH port"><input type="number" min={1} max={65535} value={f.port} onChange={e => set('port', e.target.value)} /></Field>
        </div>
        <Field label="User name"><input value={f.username} onChange={e => set('username', e.target.value)} placeholder="admin" required autoComplete="off" spellCheck={false} /></Field>
        <Field label="Sign in with">
          <Segmented value={how} onChange={setHow} label="Sign in with" options={[{ value: 'generate', label: server?.public_key ? 'The saved key' : 'Make a key here' }, { value: 'key', label: 'Paste a key' }, { value: 'password', label: 'Password' }]} />
        </Field>
        {how === 'generate' && <p className="muted small">{server?.public_key ? <>Allowed key: <code className="srv-pub">{server.public_key}</code></> : 'Devices makes a key and shows the public half to add to the server. Safest: no password is stored.'}</p>}
        {how === 'key' && <>
          <Field label="Private key" help={server?.has_key ? 'Leave empty to keep the saved key.' : 'The whole key, from -----BEGIN to END-----.'}><textarea className="mono" rows={4} value={f.private_key} onChange={e => set('private_key', e.target.value)} spellCheck={false} placeholder="-----BEGIN OPENSSH PRIVATE KEY-----" /></Field>
          <Field label="Passphrase (if the key has one)"><input type="password" value={f.password} onChange={e => set('password', e.target.value)} autoComplete="new-password" /></Field>
        </>}
        {how === 'password' && <Field label="Password" help={server?.has_password ? 'Leave empty to keep the saved password.' : undefined}><input type="password" value={f.password} onChange={e => set('password', e.target.value)} autoComplete="new-password" required={!server?.has_password} /></Field>}
      </form>
    </Modal>
  )
}
