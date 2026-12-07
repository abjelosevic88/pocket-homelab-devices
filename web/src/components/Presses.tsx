// Press devices (the Smart button): what a press does, the press log and
// the battery trend.
import { useEffect, useMemo, useState } from 'react'
import { Link } from 'react-router-dom'
import { api, V1 } from '../lib/api'
import { ago } from '../lib/format'
import { when } from '../lib/devices'
import type { BatteryPoint, DeviceDetail, Kind, Press, PressAction, PressConfig, PressStats } from '../lib/types'
import { Icon } from './icons'
import { Field, Loading, Segmented, Spinner, Switch, useAsync, useToast } from './ui'
import { LineChart } from './Chart'
import { Select } from './Select'

const LED_COLOR: Record<string, string> = { green: 'var(--success)', red: 'var(--danger)', orange: 'var(--warning)', off: 'var(--border-strong)' }

/** The LED as the button shows it: a dot in the colour, blinking when it blinks. */
function Led({ res }: { res: Record<string, unknown> }) {
  const ok = res.ok !== false
  const led = String(res.led || (ok ? 'green' : 'red'))
  const blink = res.pattern === 'blink'
  return <span className={`led-dot ${blink ? 'blink' : ''}`} style={{ background: LED_COLOR[led] || LED_COLOR.green }} title={`${led}${blink ? ', blinking' : ''}${res.ms ? `, ${res.ms} ms` : ''}`} />
}

function battLabel(p: Press): string {
  const parts = [p.battery_pct != null ? `${p.battery_pct} %` : '', p.battery_mv != null ? `${p.battery_mv} mV` : ''].filter(Boolean)
  return parts.length ? parts.join(' · ') : '—'
}

// ---- the log ----

export function usePresses(id: number, stamp: string) {
  return useAsync(() => api.get<{ presses: Press[]; last_30_days: PressStats }>(`${V1}/devices/${id}/presses?limit=50`), [id, stamp])
}

export function PressLog({ presses, kind, compact = false, lowMV }: { presses: Press[]; kind: Kind; compact?: boolean; lowMV?: number }) {
  if (presses.length === 0) return <p className="muted small press-empty">No press yet. Press the button once: it shows up here within a second.</p>
  return (
    <div className="press-log" role="table" aria-label={`${kind.name} presses`}>
      {!compact && <div className="press-tr press-th" role="row"><span>When</span><span>Press</span><span>Result</span><span>Battery</span><span>WiFi</span><span>Firmware</span></div>}
      {presses.map(p => {
        const res = (p.result || {}) as Record<string, unknown>
        const low = (p.battery_pct != null && p.battery_pct < 15) || (lowMV !== undefined && p.battery_mv != null && p.battery_mv < lowMV)
        return (
          <div key={p.id} className={`press-tr ${p.ok ? '' : 'is-bad'}`} role="row">
            <span title={when(p.at)}><b>{ago(p.at)}</b><span className="muted small mono"> #{p.seq}</span>
              {p.lost > 0 && <span className="tag warn press-flag" title="The press counter jumped: these presses never reached the server">{p.lost} lost</span>}
              {p.restarted && <span className="tag press-flag" title="The press counter started again (settings erased)">counter reset</span>}
            </span>
            <span>{p.long ? <span className="tag info">long</span> : <span className="muted">short</span>} <span className="muted small">{p.held_ms} ms</span></span>
            <span className="press-res"><Led res={res} /><span>{p.ok ? (ACTION_OK[p.action] || 'Logged') : 'Failed'}</span>{(p.msg || res.msg) ? <span className="muted small"> · {String(res.msg || p.msg)}</span> : null}{p.action !== 'none' && p.action !== '' && <span className="muted small"> · {p.took_ms} ms</span>}</span>
            {!compact && <span className={low ? 'bad' : ''}>{battLabel(p)}{p.charging && <Icon name="plug" size={12} className="press-chg" />}</span>}
            {!compact && <span className="muted small">{p.rssi != null ? `${p.rssi} dBm` : '—'}</span>}
            {!compact && <span className="mono small">{p.fw || '—'}</span>}
          </div>
        )
      })}
    </div>
  )
}

// ---- battery trend ----

function BatteryTrend({ id }: { id: number }) {
  const [days, setDays] = useState(30)
  const { data } = useAsync(() => api.get<BatteryPoint[]>(`${V1}/devices/${id}/battery?days=${days}`), [id, days])
  const useMV = useMemo(() => !!data && data.some(p => p.mv != null), [data])
  const pts = (data || []).map(p => ({ x: p.at, y: useMV ? p.mv ?? null : p.pct ?? null }))
  return (
    <section className="card press-trend">
      <div className="card-head"><h3><Icon name="battery" size={16} />Battery</h3><span className="grow" />
        <Segmented size="sm" value={days} onChange={setDays} label="Period" options={[{ value: 7, label: '7 days' }, { value: 30, label: '30 days' }, { value: 90, label: '90 days' }]} />
      </div>
      <div className="card-body">
        {!data ? <Loading /> : pts.length < 2 ? <p className="muted small">The trend appears after a few presses (each press reports the battery).</p>
          : <LineChart points={pts} height={170} kind="area" color="var(--success)" format={v => useMV ? `${Math.round(v)} mV` : `${Math.round(v)} %`} />}
      </div>
    </section>
  )
}

// ---- what a press does ----

const EMPTY: PressAction = { type: 'none' }
const ACTION_OK: Record<string, string> = { webhook: 'Webhook OK', wake: 'Woken', command: 'Ran' }

type RemoteList = { connected: boolean; error?: string; open_url?: string; machines?: RemoteMachine[]; commands?: RemoteCommand[] }
type RemoteMachine = { id: number; name: string; kind: string; mac_address: string; status?: { state: string } }
type RemoteCommand = { id: number; machine_id: number; machine_name: string; name: string }

/** Pick a computer to wake or a saved command to run, from the person's Pocket Remote. */
function RemotePicker({ value, set }: { value: PressAction; set: (p: Partial<PressAction>) => void }) {
  const wake = value.type === 'wake'
  const { data, reload } = useAsync(() => api.get<RemoteList>(`${V1}/remote/${wake ? 'machines' : 'commands'}`), [wake])
  if (!data) return <Loading label="Asking Pocket Remote…" />
  const open = data.open_url ? <a href={wake ? data.open_url : `${data.open_url.replace(/\/$/, '')}/commands`} target="_blank" rel="noreferrer">Pocket Remote</a> : 'Pocket Remote'
  if (!data.connected || data.error) return (
    <div className="press-remote-off">
      <p className="small"><Icon name="alert" size={14} /> {data.error || 'Pocket Remote is not connected.'}</p>
      <p className="muted small">{data.connected ? <>Check {open}, then </> : <>Connect it in <Link to="/settings/apps">Settings → Connected apps</Link>, then </>}<button type="button" className="btn sm ghost" onClick={reload}>try again</button></p>
    </div>
  )
  if (wake) {
    const ms = data.machines || []
    const cur = ms.find(m => m.id === value.machine_id)
    return <>
      <Field label="Computer" help={<>Pocket Remote sends the Wake-on-LAN signal from the server's network. {cur && !cur.mac_address ? <b>Add this computer's network card (MAC) address in {open} (Edit → Wake) first.</b> : <>Computers and their MAC addresses are in {open}.</>}</>}>
        <Select ariaLabel="Computer" value={value.machine_id ? String(value.machine_id) : ''} placeholder={ms.length ? 'Choose a computer…' : 'No computers in Pocket Remote yet'}
          onChange={v => { const m = ms.find(x => String(x.id) === v); set({ machine_id: Number(v), machine_name: m?.name || '' }) }}
          options={ms.map(m => ({ value: String(m.id), label: m.name, hint: m.mac_address ? (m.status?.state === 'online' ? 'on now' : '') : 'no MAC address yet' }))} />
      </Field>
      {value.machine_id && !cur ? <p className="small bad">{value.machine_name || 'The chosen computer'} is no longer in Pocket Remote: pick another.</p> : null}
    </>
  }
  const cs = data.commands || []
  const cur = cs.find(c => c.id === value.command_id)
  return <>
    <Field label="Command" help={<>Runs over SSH on its computer, with that computer's sign-in. Save and edit commands in {open} → Commands; Devices sees only their names.</>}>
      <Select ariaLabel="Command" value={value.command_id ? String(value.command_id) : ''} placeholder={cs.length ? 'Choose a command…' : 'No saved commands in Pocket Remote yet'}
        onChange={v => { const c = cs.find(x => String(x.id) === v); set({ command_id: Number(v), command_name: c?.name || '' }) }}
        options={cs.map(c => ({ value: String(c.id), label: c.name, group: c.machine_name }))} />
    </Field>
    {value.command_id && !cur ? <p className="small bad">{value.command_name || 'The chosen command'} is no longer in Pocket Remote: pick another.</p> : null}
  </>
}

function ActionEditor({ value, onChange, onTest, testing }: { value: PressAction; onChange: (a: PressAction) => void; onTest: () => void; testing: boolean }) {
  const set = (p: Partial<PressAction>) => onChange({ ...value, ...p })
  const hook = value.type === 'webhook'
  const remote = value.type === 'wake' || value.type === 'command'
  const acts = hook || remote
  return (
    <div className="stack press-action">
      <Segmented value={value.type} onChange={t => set({ type: t, method: value.method || 'POST', timeout_ms: value.timeout_ms || 1500 })} label="What it does"
        options={[{ value: 'none', label: 'Only log it' }, { value: 'webhook', label: 'Call a webhook' }, { value: 'wake', label: 'Wake a computer' }, { value: 'command', label: 'Run a command' }]} />
      {remote && <>
        <RemotePicker value={value} set={set} />
        <Field label="Wait for Pocket Remote" help={value.type === 'command' ? '200 to 2000 ms. A command still running then counts as started (the LED shows it worked) and goes on to the end; its outcome is in Pocket Remote → Commands.' : '200 to 2000 ms. The button waits with its WiFi on.'}>
          <span className="num-field"><input type="number" min={200} max={2000} step={100} value={value.timeout_ms || 1500} onChange={e => set({ timeout_ms: Number(e.target.value) })} /><span className="muted small">ms</span></span>
        </Field>
      </>}
      {hook && <>
        <div className="press-url">
          <Field label="Method" group><Select value={value.method || 'POST'} onChange={m => set({ method: m })} ariaLabel="Method" options={['POST', 'GET', 'PUT', 'PATCH', 'DELETE'].map(m => ({ value: m, label: m }))} /></Field>
          <Field label="Address" group><input value={value.url || ''} onChange={e => set({ url: e.target.value })} placeholder="http://homeassistant.local:8123/api/webhook/door" spellCheck={false} /></Field>
        </div>
        <Field label="Header (optional)" help="One line, e.g. Authorization: Bearer abc"><input value={value.header || ''} onChange={e => set({ header: e.target.value })} placeholder="Name: value" spellCheck={false} /></Field>
        {value.method !== 'GET' && <Field label="Body (optional)" help="JSON is sent as application/json, anything else as text."><textarea rows={3} className="mono" value={value.body || ''} onChange={e => set({ body: e.target.value })} placeholder='{"device":"{device}","seq":{seq},"long":{long},"battery":{battery}}' spellCheck={false} /></Field>}
        <p className="muted small">Fill-ins for the address, header and body: <code>{'{device}'}</code> <code>{'{device_id}'}</code> <code>{'{seq}'}</code> <code>{'{long}'}</code> <code>{'{held_ms}'}</code> <code>{'{battery}'}</code> <code>{'{battery_mv}'}</code> <code>{'{time}'}</code>. A 2xx answer is OK, anything else (or no answer in time) is a failure.</p>
        <Field label="Wait for the webhook" help="200 to 2000 ms. The button waits with its WiFi on, so keep it short."><span className="num-field"><input type="number" min={200} max={2000} step={100} value={value.timeout_ms || 1500} onChange={e => set({ timeout_ms: Number(e.target.value) })} /><span className="muted small">ms</span></span></Field>
      </>}
      <div className="press-leds">
        <LedRow title={acts ? 'LED when it worked' : 'LED'} led={value.ok_led || ''} pattern={value.ok_pattern || ''} def="green" onChange={(l, p) => set({ ok_led: l, ok_pattern: p })} />
        {acts && <LedRow title="LED when it failed" led={value.fail_led || ''} pattern={value.fail_pattern || ''} def="red" onChange={(l, p) => set({ fail_led: l, fail_pattern: p })} />}
        <div className="led-row"><span className="led-row-title">Show it for</span><span className="num-field"><input type="number" min={0} max={10000} step={100} value={value.ms || 0} onChange={e => set({ ms: Number(e.target.value) })} /><span className="muted small">ms</span></span><span className="muted small">0 = the button's own “Show the result for”</span></div>
      </div>
      {acts && <div className="row"><button type="button" className="btn sm" disabled={testing || (hook ? !value.url : value.type === 'wake' ? !value.machine_id : !value.command_id)} onClick={onTest}>{testing ? <Spinner /> : <Icon name="send" size={14} />}Try it now</button>
        <span className="muted small">{hook ? 'Calls the webhook once with the last press, logs nothing.' : value.type === 'wake' ? 'Really wakes the computer now; logs nothing here.' : 'Really runs the command now; logs nothing here.'}</span></div>}
    </div>
  )
}

const LEDS = ['green', 'orange', 'red', 'off']

/** One LED choice: colour and solid / blinking, as segmented buttons. "" = the button's default. */
function LedRow({ title, led, pattern, def, onChange }: { title: string; led: string; pattern: string; def: string; onChange: (led: string, pattern: string) => void }) {
  const cur = led || def
  return (
    <div className="led-row">
      <span className="led-row-title">{title}</span>
      <Segmented size="sm" value={cur} label={title} onChange={v => onChange(v === def ? '' : v, pattern)}
        options={LEDS.map(l => ({ value: l, label: <span className="led-opt"><span className="led-dot" style={{ background: LED_COLOR[l] }} />{l}</span> }))} />
      <Segmented size="sm" value={pattern || 'solid'} label={`${title}: pattern`} onChange={v => onChange(led, v === 'solid' ? '' : v)}
        options={[{ value: 'solid', label: 'solid' }, { value: 'blink', label: 'blinking' }]} />
    </div>
  )
}

function ActionCard({ id }: { id: number }) {
  const { toast } = useToast()
  const { data, reload } = useAsync(() => api.get<PressConfig>(`${V1}/devices/${id}/press-action`), [id])
  const [cfg, setCfg] = useState<PressConfig | null>(null)
  const [busy, setBusy] = useState(false)
  const [testing, setTesting] = useState<'' | 'short' | 'long'>('')
  useEffect(() => { if (data) setCfg(data) }, [data])
  if (!cfg) return <section className="card"><div className="card-body"><Loading /></div></section>
  const split = cfg.long !== null && cfg.long !== undefined
  const dirty = JSON.stringify(cfg) !== JSON.stringify(data)
  const save = async () => {
    setBusy(true)
    try { const r = await api.put<PressConfig>(`${V1}/devices/${id}/press-action`, cfg); setCfg(r); reload(); toast('Saved: the next press does this') } catch (e) { toast((e as Error).message, 'err') } finally { setBusy(false) }
  }
  const test = async (long: boolean) => {
    setTesting(long ? 'long' : 'short')
    try {
      const r = await api.post<{ ok: boolean; msg: string; took_ms: number }>(`${V1}/devices/${id}/press-action/test`, { long, action: long && split ? cfg.long : cfg.short })
      toast(`${r.ok ? 'It worked' : 'It failed'}: ${r.msg || 'OK'} (${r.took_ms} ms)`, r.ok ? 'ok' : 'err')
    } catch (e) { toast((e as Error).message, 'err') } finally { setTesting('') }
  }
  return (
    <section className="card press-card">
      <div className="card-head"><h3><Icon name="zap" size={16} />What a press does</h3><span className="grow" />
        <Switch checked={split} onChange={v => setCfg({ ...cfg, long: v ? { ...(cfg.short || EMPTY) } : null })} label="Long presses do something else" size="sm" />
        <span className="small">Long press does something else</span>
      </div>
      <div className="card-body stack loose">
        <div>
          {split && <h4 className="press-sub">Short press</h4>}
          <ActionEditor value={cfg.short || EMPTY} onChange={a => setCfg({ ...cfg, short: a })} onTest={() => test(false)} testing={testing === 'short'} />
        </div>
        {split && cfg.long && <div>
          <h4 className="press-sub">Long press</h4>
          <ActionEditor value={cfg.long} onChange={a => setCfg({ ...cfg, long: a })} onTest={() => test(true)} testing={testing === 'long'} />
        </div>}
        <p className="muted small">It runs on every press while the button waits, and the LED shows how it went. Every press is also sent to your other Pocket apps (event <code>devices.press</code>).</p>
        {dirty && <div className="row"><button type="button" className="btn primary" disabled={busy} onClick={save}>{busy ? <Spinner /> : <Icon name="check" size={15} />}Save</button><button type="button" className="btn ghost" onClick={() => setCfg(data)}>Undo</button></div>}
      </div>
    </section>
  )
}

// ---- the tab ----

export function PressesTab({ d, kind }: { d: DeviceDetail; kind: Kind }) {
  const dev = d.device
  const { data } = usePresses(dev.id, dev.last_seen_at)
  const lowMV = Number(d.settings.find(s => s.key === 'bat_low_mv')?.reported || 0) || undefined
  return (
    <div className="stack loose">
      <ActionCard id={dev.id} />
      {data && <PressSummary stats={data.last_30_days} />}
      <BatteryTrend id={dev.id} />
      <section className="card press-logcard">
        <div className="card-head"><h3><Icon name="history" size={16} />Presses</h3><span className="muted small">newest first</span></div>
        <div className="card-body flush">{!data ? <Loading /> : <PressLog presses={data.presses} kind={kind} lowMV={lowMV} />}</div>
      </section>
    </div>
  )
}

export function PressSummary({ stats }: { stats: PressStats }) {
  return (
    <div className="press-stats">
      <span><b>{stats.presses}</b> presses in 30 days</span>
      <span><b>{stats.long}</b> long</span>
      {stats.failed > 0 && <span className="bad"><b>{stats.failed}</b> failed</span>}
      {stats.lost > 0 ? <span className="warn-text" title="The press counter jumped: these presses never reached the server (no WiFi, server not answering, battery)"><Icon name="alert" size={13} /><b>{stats.lost}</b> lost</span> : <span className="muted">none lost</span>}
    </div>
  )
}
