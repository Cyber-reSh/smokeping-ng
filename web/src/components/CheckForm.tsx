import { useEffect, useState } from 'preact/hooks'
import { api, type Check, type CheckTestResult, type Path, type PathGroup, type PathSelection, type SettingItem, type Target } from '../api'
import { CHECK_KINDS, CHECK_PRESETS, DNS_TYPES } from '../defaults'
import { fieldsOf, KIND_FIELDS, resultText, settingsOf, type Fields } from '../checks'
import { fmtMs } from '../graph/legend'
import { t } from '../i18n'
import { pathOf, useApp } from '../state'
import { Alert } from './Alert'
import { PathPicker } from './PathPicker'
import { selectionFrom } from '../selection'

const VERSIONS: Array<{ id: string; label: string }> = [
  { id: '', label: 'Follow the setting' },
  { id: 'auto', label: 'Automatic' },
  { id: '4', label: 'IPv4 only' },
  { id: '6', label: 'IPv6 only' },
]
const METHODS = ['GET', 'HEAD', 'POST']
const SCHEMES = ['https', 'http']

/** The global setting a field follows when it stays empty. */
function followed(kind: string, key: string): string {
  switch (key) {
    case 'count': return `probe.${kind}.count`
    case 'packetSize': return 'probe.icmp.packet_size'
    case 'ipVersion': return `probe.${kind}.ip_version`
    case 'sourceAddress': return `probe.${kind}.source_address`
    case 'okStatus': return 'probe.http.ok_status'
    case 'followRedirects': return 'probe.http.follow_redirects'
    case 'verifyCertificate': return 'probe.http.verify_certificate'
    case 'server': return 'probe.dns.resolver'
    default: return ''
  }
}

interface Props {
  target: Target
  /** The check to edit; a missing one means a new check. */
  check?: Check
  /** A check to copy: the form starts with its values and saves a new check on the chosen host. */
  source?: Check
  /** The global settings, for the hints under the fields. */
  globals: SettingItem[]
  onClose: () => void
}

/** Adds a check or edits one: the kind, the fields of the kind with the global setting each follows, a test round. */
export function CheckForm({ target, check, source, globals, onClose }: Props) {
  const app = useApp()
  const start = check ?? source
  const [kind, setKind] = useState(start?.kind ?? 'icmp')
  const [step, setStep] = useState(start?.stepSeconds ? String(start.stepSeconds) : '')
  const [f, setF] = useState<Fields>(fieldsOf(start?.kind ?? 'icmp', start?.settings))
  const [hostId, setHostId] = useState(target.id)
  const hosts = app.targets.filter((x) => x.kind === 'host')
  const onHost = hosts.find((x) => x.id === hostId) ?? target
  const [error, setError] = useState<unknown>(null)
  const [result, setResult] = useState<CheckTestResult | null>(null)
  const [busy, setBusy] = useState(false)
  // null follows the host and its folders; a folder check hands down what holds for the folder.
  const [selection, setSelection] = useState<PathSelection | null>(start?.selection ?? null)
  const onFolder = target.kind === 'folder'
  const [choices, setChoices] = useState<{ paths: Path[]; groups: PathGroup[] }>({ paths: [], groups: [] })
  useEffect(() => { api.paths().then(setChoices).catch(() => undefined) }, [])
  // The choice of paths shows once there is more than the server to choose from.
  const picking = choices.paths.length > 1 || choices.groups.length > 0

  const global = (key: string) => globals.find((i) => i.key === key)?.value ?? ''
  const hint = (key: string, unit = '') => {
    const source = followed(kind, key)
    if (!source) return null
    const v = global(source)
    return <span class="muted small">{v === '' ? t('empty: let the system choose') : t('empty: {value}{unit}', { value: v, unit })}</span>
  }
  const set = (key: string, value: string) => { setF({ ...f, [key]: value }); setResult(null) }
  const input = (key: string) => (e: Event) => set(key, (e.currentTarget as HTMLInputElement).value)

  const changeKind = (next: string) => {
    setKind(next)
    setF(fieldsOf(next, undefined))
    setResult(null)
    setError(null)
  }
  const preset = (id: string) => {
    const p = CHECK_PRESETS.find((x) => x.id === id)
    if (!p) return
    setKind('http')
    setF({ ...fieldsOf('http', undefined), ...p.fields })
    setResult(null)
    setError(null)
  }

  const run = async (work: () => Promise<void>) => {
    setBusy(true)
    setError(null)
    try { await work() } catch (e) { setError(e) } finally { setBusy(false) }
  }
  const stepNumber = () => {
    if (!step.trim()) return 0
    const n = Number(step)
    if (!Number.isInteger(n)) throw new Error(t('Counts, sizes, ports and steps are whole numbers. Enter digits only, or leave the field empty to follow the setting.'))
    return n
  }

  const save = (e: Event) => {
    e.preventDefault()
    void run(async () => {
      if (picking && selection && selection.paths.length === 0 && selection.groups.length === 0) {
        throw new Error(t('Tick at least one path, or the check measures nothing.'))
      }
      const body = { stepSeconds: stepNumber(), settings: settingsOf(kind, f), ...(picking ? { selection } : {}) }
      if (check) await api.patchCheck(check.id, body)
      else if (source) await api.createCheck(hostId, { kind, ...body, copyFrom: source.id })
      else await api.createCheck(target.id, { kind, ...body })
      await app.reload()
      onClose()
    })
  }
  const test = () => {
    setResult(null)
    void run(async () => {
      setResult(await api.testCheck({ targetId: source ? hostId : target.id, checkId: (check ?? source)?.id, kind, settings: settingsOf(kind, f) }))
    })
  }
  const clear = () => run(async () => {
    if (!check) return
    await api.patchCheck(check.id, { stepSeconds: 0, settings: {} })
    await app.reload()
    onClose()
  })

  const has = (key: string) => (KIND_FIELDS[kind] ?? []).includes(key)
  const text = (key: string, label: string, props: Record<string, unknown> = {}) => has(key) && (
    <label>{label}
      <input type="text" value={f[key] ?? ''} spellcheck={false} onInput={input(key)} {...props} />
      {hint(key)}
    </label>
  )
  const number = (key: string, label: string, props: Record<string, unknown> = {}) => has(key) && (
    <label>{label}
      <input type="number" inputMode="numeric" value={f[key] ?? ''} onInput={input(key)} {...props} />
      {hint(key)}
    </label>
  )
  const choice = (key: string, label: string, options: Array<{ id: string; label: string }>) => has(key) && (
    <label>{label}
      <select value={f[key] ?? ''} onChange={input(key)}>
        {options.map((o) => <option key={o.id} value={o.id}>{o.label}</option>)}
      </select>
      {hint(key)}
    </label>
  )
  const area = (key: string, label: string, rows: number, note: string) => has(key) && (
    <label class="wide">{label}
      <textarea rows={rows} value={f[key] ?? ''} spellcheck={false} onInput={input(key)} />
      <span class="muted small">{note}</span>
    </label>
  )
  const countLabel = { icmp: t('Pings per round'), tcp: t('Connections per round'), http: t('Requests per round'), dns: t('Queries per round') }[kind] ?? t('Attempts per round')
  const plain = (list: string[]) => list.map((x) => ({ id: x, label: x }))

  return (
    <form class="check-form" aria-label={t('Check settings')} onSubmit={save} noValidate>
      {source && <h3>{t('Copy of {label}', { label: source.label })}</h3>}
      {!check && !source && (
        <div class="presets">
          <span class="muted small">{t('Start from')}</span>
          {CHECK_PRESETS.map((p) => <button type="button" key={p.id} onClick={() => preset(p.id)}>{t(p.label)}</button>)}
        </div>
      )}
      <p class="muted small">{t('Leave a field empty to follow the global setting named under it. Changes apply from the next round.')}</p>
      <div class="check-grid">
        {source && (
          <div class="field">
            <label for="check-host">{t('Host')}</label>
            <select id="check-host" value={hostId} onChange={(e) => { setHostId(Number((e.currentTarget as HTMLSelectElement).value)); setResult(null) }}>
              {hosts.map((h) => <option key={h.id} value={h.id}>{pathOf(app.targets, h.id)}</option>)}
            </select>
          </div>
        )}
        <div class="field">
          <label for="check-kind">{t('Kind')}</label>
          <select id="check-kind" value={kind} disabled={!!check || !!source} onChange={(e) => changeKind((e.currentTarget as HTMLSelectElement).value)}>
            {CHECK_KINDS.map((k) => <option key={k.id} value={k.id}>{t(k.label)}</option>)}
          </select>
        </div>
        <label>{t('Step in seconds')}
          <input type="number" inputMode="numeric" value={step} min={5} onInput={(e) => { setStep((e.currentTarget as HTMLInputElement).value); setResult(null) }} />
          <span class="muted small">{t('empty: {value}{unit}', { value: global('check.step_seconds'), unit: ' s' })}</span>
        </label>
        {choice('scheme', t('Scheme'), plain(SCHEMES))}
        {number('port', t('Port'), { min: 1, max: 65535, placeholder: kind === 'http' ? (f.scheme === 'http' ? '80' : '443') : '22' })}
        {text('path', t('Path'), { placeholder: '/' })}
        {choice('method', t('Method'), plain(METHODS))}
        {text('name', t('Name'), { placeholder: onHost.address })}
        {choice('type', t('Record type'), plain(DNS_TYPES))}
        {text('server', t('Server'), { placeholder: '192.0.2.53' })}
        {text('expect', t('Expected value'), { placeholder: '192.0.2.10' })}
        {text('serverName', t('Server name'), { placeholder: 'www.example.org' })}
        {text('okStatus', t('Accepted statuses'), { placeholder: '200-399, 401' })}
        {text('expectText', t('Expected text'))}
        {number('followRedirects', t('Redirects to follow'), { min: 0, max: 20 })}
        {choice('verifyCertificate', t('Certificate check'), [{ id: '', label: t('Follow the setting') }, { id: 'on', label: t('On') }, { id: 'off', label: t('Off') }])}
        {number('count', countLabel, { min: 1, max: 100 })}
        {number('packetSize', t('Packet size in bytes'), { min: 16, max: 1400 })}
        {choice('ipVersion', t('IP version'), VERSIONS.map((v) => ({ id: v.id, label: t(v.label) })))}
        {text('sourceAddress', t('Source address'), { placeholder: '192.0.2.10' })}
      </div>
      {picking && (
        <PathPicker
          value={selection}
          onChange={setSelection}
          paths={choices.paths}
          groups={choices.groups}
          followLabel={onFolder ? t('Use the paths of the folder') : t('Use the paths of the host')}
          inherited={selectionFrom(app.targets, onHost.id)}
        />
      )}
      {area('headers', t('Headers'), 3, t('One header per line, written Name: value. A saved value is shown as •••••• and stays as it is until you type a new one.'))}
      {area('body', t('Body'), 4, t('Sent with the request. Use it with the method POST.'))}
      <div class="actions">
        <button type="submit" class="primary" disabled={busy}>{t('Save check')}</button>
        {!onFolder && <button type="button" disabled={busy} onClick={test}>{t('Test now')}</button>}
        <button type="button" disabled={busy} onClick={onClose}>{t('Cancel')}</button>
        {check && kind === 'icmp' && <button type="button" disabled={busy} onClick={clear}>{t('Follow the global settings')}</button>}
      </div>
      {onFolder && <p class="muted small">{t('Test it on a host of the folder.')}</p>}
      {result && <p class={`test-result ${result.rtts.length ? 'ok' : 'bad'}`} role="status">{resultText(result, fmtMs)}</p>}
      <Alert error={error} />
    </form>
  )
}
