import { useEffect, useState } from 'preact/hooks'
import { Button, cn } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { inputClass } from '../ui/Feedback'
import { api, type Check, type CheckTestResult, type Path, type PathGroup, type PathSelection, type SettingItem, type Target } from '../api'
import { CHECK_KINDS, CHECK_PRESETS, DNS_TYPES } from '../defaults'
import { fieldsOf, LOGIN_KINDS, labelOf, resultText, settingsOf, visibleFields, type Fields } from '../checks'
import { fmtMs } from '../graph/legend'
import { t } from '../i18n'
import { pathOf, useApp } from '../state'
import { Alert } from './Alert'
import { PlacePicker } from './PlacePicker'
import { StageBar } from './StageBar'
import { selectionFrom } from '../selection'

const VERSIONS: Array<{ id: string; label: string }> = [
  { id: '', label: 'Follow the setting' },
  { id: 'auto', label: 'Automatic' },
  { id: '4', label: 'IPv4 only' },
  { id: '6', label: 'IPv6 only' },
]
const METHODS = ['GET', 'HEAD', 'POST']
const SCHEMES = ['https', 'http']

/** How far a sign-in check goes. The empty one is what every check did before depths existed. */
const DEPTHS: Array<{ id: string; label: string; help: string }> = [
  { id: '', label: 'Sign in with the credentials below', help: 'Measures the time until the server accepts the sign-in.' },
  { id: 'ready', label: 'Stop when the server is ready', help: 'Connects and goes as far as the server is ready for a sign-in: encryption, greeting or host key. Sends no user name and no password.' },
  { id: 'reject', label: 'Sign in with wrong credentials', help: 'Measures how long the server needs to refuse. A refusal is the expected result; a server that accepts makes the round lost.' },
]

/** The encryption choices of each sign-in kind, with the port that goes with each. The words go through t(). */
const TLS_CHOICES: Record<string, Array<{ id: string; label: string }>> = {
  imap: [{ id: 'implicit', label: 'TLS from the start (port 993)' }, { id: 'starttls', label: 'STARTTLS (port 143)' }],
  pop3: [{ id: 'implicit', label: 'TLS from the start (port 995)' }, { id: 'starttls', label: 'STLS (port 110)' }, { id: 'none', label: 'None (no password is sent)' }],
  smtp: [{ id: 'implicit', label: 'TLS from the start (port 465)' }, { id: 'starttls', label: 'STARTTLS (ports 587 and 25)' }, { id: 'none', label: 'None (no password is sent)' }],
  ftp: [{ id: 'implicit', label: 'FTPS from the start (port 990)' }, { id: 'starttls', label: 'AUTH TLS (port 21)' }, { id: 'none', label: 'None (no password is sent)' }],
}

/** How a TLS check starts TLS: right away, or with the command of a protocol, which also decides the port. */
const STARTTLS_CHOICES = [
  { id: '', label: 'Follow the first byte: TLS right away' },
  { id: 'smtp', label: 'STARTTLS of SMTP (port 25 or 587)' },
  { id: 'imap', label: 'STARTTLS of IMAP (port 143)' },
  { id: 'pop3', label: 'STLS of POP3 (port 110)' },
  { id: 'ftp', label: 'AUTH TLS of FTP (port 21)' },
]
const STARTTLS_PORTS: Record<string, string> = { '': '443', smtp: '587', imap: '143', pop3: '110', ftp: '21' }
const TLS_VERSIONS = ['1.0', '1.1', '1.2', '1.3']
const SSH_METHODS = [
  { id: 'password', label: 'Password' },
  { id: 'keyboard', label: 'Keyboard-interactive' },
  { id: 'both', label: 'Both (a refusal counts as two failed logins)' },
]

/** The port each encryption mode usually uses, shown as the placeholder of the port field. */
const PORTS: Record<string, Record<string, string>> = {
  imap: { implicit: '993', starttls: '143' },
  pop3: { implicit: '995', starttls: '110', none: '110' },
  smtp: { implicit: '465', starttls: '587', none: '25' },
  ftp: { implicit: '990', starttls: '21', none: '21' },
}

/** What the step after the sign-in is, per kind. */
const AFTER_LOGIN: Record<string, { label: string; on: string }> = {
  imap: { label: 'Open INBOX after the sign-in', on: 'On: also measure opening INBOX' },
  jmap: { label: 'Open INBOX after the sign-in', on: 'On: also measure opening INBOX' },
  pop3: { label: 'Read the mailbox size after the sign-in', on: 'On: also measure the answer to STAT' },
  ftp: { label: 'Ask for the folder after the sign-in', on: 'On: also measure the answer to PWD' },
}

/** The global setting a field follows when it stays empty. */
function followed(kind: string, key: string, depth = ''): string {
  switch (key) {
    case 'count': return depth === 'reject' ? 'probe.login.reject_count' : `probe.${kind}.count`
    case 'packetSize': return 'probe.icmp.packet_size'
    case 'ipVersion': return `probe.${kind}.ip_version`
    case 'sourceAddress': return `probe.${kind}.source_address`
    case 'okStatus': return 'probe.http.ok_status'
    case 'followRedirects': return 'probe.http.follow_redirects'
    case 'verifyCertificate': return `probe.${kind}.verify_certificate`
    case 'lookup': return `probe.${kind}.lookup`
    case 'tls': return `probe.${kind}.tls`
    case 'auth': return kind === 'ssh' || kind === 'sftp' ? `probe.${kind}.auth` : ''
    case 'minVersion': return 'probe.tls.min_version'
    case 'rejectWith': return 'probe.login.reject_with'
    case 'invalidUsername': return 'probe.login.invalid_username'
    case 'port': return LOGIN_KINDS.has(kind) || kind === 'tls' ? `probe.${kind}.port` : ''
    case 'path': return kind === 'jmap' ? 'probe.jmap.path' : ''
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
    const source = followed(kind, key, f.depth)
    if (!source) return null
    const v = global(source)
    return <span class="text-xs font-normal text-muted-foreground">{v === '' ? t('empty: let the system choose') : t('empty: {value}{unit}', { value: v, unit })}</span>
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
        throw new Error(t('Tick at least one place, or the check measures nothing.'))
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

  const shown = visibleFields(kind, f, global('probe.login.reject_with'))
  const has = (key: string) => shown.includes(key)
  const text = (key: string, label: string, props: Record<string, unknown> = {}) => has(key) && (
    <label class="grid content-start gap-1.5 text-sm font-medium">{label}
      <input class={inputClass} type="text" value={f[key] ?? ''} spellcheck={false} onInput={input(key)} {...props} />
      {hint(key)}
    </label>
  )
  const number = (key: string, label: string, props: Record<string, unknown> = {}) => has(key) && (
    <label class="grid content-start gap-1.5 text-sm font-medium">{label}
      <input class={inputClass} type="number" inputMode="numeric" value={f[key] ?? ''} onInput={input(key)} {...props} />
      {hint(key)}
    </label>
  )
  const choice = (key: string, label: string, options: Array<{ id: string; label: string }>) => has(key) && (
    <label class="grid content-start gap-1.5 text-sm font-medium">{label}
      <select class={inputClass} value={f[key] ?? ''} onChange={input(key)}>
        {options.map((o) => <option key={o.id} value={o.id}>{o.label}</option>)}
      </select>
      {hint(key)}
    </label>
  )
  const secret = (key: string, label: string, note: string) => has(key) && (
    <label class="grid content-start gap-1.5 text-sm font-medium">{label}
      <input class={inputClass} type="password" autocomplete="new-password" value={f[key] ?? ''} spellcheck={false} onInput={input(key)} />
      <span class="text-xs font-normal text-muted-foreground">{note}</span>
    </label>
  )
  const area = (key: string, label: string, rows: number, note: string) => has(key) && (
    <label class="grid gap-1.5 text-sm font-medium">{label}
      <textarea class={cn(inputClass, 'h-auto py-2 font-mono text-xs')} rows={rows} value={f[key] ?? ''} spellcheck={false} onInput={input(key)} />
      <span class="text-xs font-normal text-muted-foreground">{note}</span>
    </label>
  )
  const login = LOGIN_KINDS.has(kind)
  const depth = f.depth ?? ''
  const countLabel = login
    ? (depth === 'reject' ? t('Wrong sign-ins per round') : depth === 'ready' ? t('Connections per round') : t('Sign-ins per round'))
    : ({ icmp: t('Pings per round'), tcp: t('Connections per round'), http: t('Requests per round'), dns: t('Queries per round'), tls: t('Handshakes per round'), socket: t('Exchanges per round') }[kind] ?? t('Attempts per round'))
  const tlsOptions = TLS_CHOICES[kind] ?? []
  const tlsMode = f.tls || global(`probe.${kind}.tls`)
  const portHint = kind === 'http' ? (f.scheme === 'http' ? '80' : '443') : kind === 'tls' ? (STARTTLS_PORTS[f.starttls ?? ''] ?? '443') : (PORTS[kind]?.[tlsMode] ?? (kind === 'jmap' ? '443' : '22'))
  const rejectMin = Number(global('probe.login.reject_min_interval_seconds')) || 0
  const plain = (list: string[]) => list.map((x) => ({ id: x, label: x }))

  const title = check ? t('Edit {label}', { label: check.label || labelOf(check) }) : source ? t('Copy of {label}', { label: source.label }) : t('Add check')
  return (
    <Dialog wide title={title} description={t('Leave a field empty to follow the global setting named under it. Changes apply from the next round.')} onClose={onClose}>
    <form class="space-y-5" aria-label={t('Check settings')} onSubmit={save} noValidate>
      {!check && !source && (
        <div class="flex flex-wrap items-center gap-2">
          <span class="text-xs text-muted-foreground">{t('Start from')}</span>
          {CHECK_PRESETS.map((p) => <Button size="sm" key={p.id} onClick={() => preset(p.id)}>{t(p.label)}</Button>)}
        </div>
      )}
      <div class="grid gap-4 sm:grid-cols-2">
        {source && (
          <div class="grid content-start gap-1.5 text-sm font-medium">
            <label for="check-host">{t('Host')}</label>
            <select class={inputClass} id="check-host" value={hostId} onChange={(e) => { setHostId(Number((e.currentTarget as HTMLSelectElement).value)); setResult(null) }}>
              {hosts.map((h) => <option key={h.id} value={h.id}>{pathOf(app.targets, h.id)}</option>)}
            </select>
          </div>
        )}
        <div class="grid content-start gap-1.5 text-sm font-medium">
          <label for="check-kind">{t('Kind')}</label>
          <select class={inputClass} id="check-kind" value={kind} disabled={!!check || !!source} onChange={(e) => changeKind((e.currentTarget as HTMLSelectElement).value)}>
            {CHECK_KINDS.map((k) => <option key={k.id} value={k.id}>{t(k.label)}</option>)}
          </select>
        </div>
        <label class="grid content-start gap-1.5 text-sm font-medium">{t('Step in seconds')}
          <input class={inputClass} type="number" inputMode="numeric" value={step} min={5} onInput={(e) => { setStep((e.currentTarget as HTMLInputElement).value); setResult(null) }} />
          <span class="text-xs font-normal text-muted-foreground">{t('empty: {value}{unit}', { value: global('check.step_seconds'), unit: ' s' })}</span>
        </label>
        {choice('scheme', t('Scheme'), plain(SCHEMES))}
        {has('depth') && (
          <div class="sm:col-span-2">
            <label class="grid content-start gap-1.5 text-sm font-medium">{t('How far the check goes')}
              <select class={inputClass} value={depth} onChange={input('depth')}>
                {DEPTHS.map((d) => <option key={d.id} value={d.id}>{t(d.label)}</option>)}
              </select>
            </label>
            <p class="mt-1.5 text-xs text-muted-foreground">{t(DEPTHS.find((d) => d.id === depth)?.help ?? '')}</p>
          </div>
        )}
        {choice('tls', t('Encryption'), [{ id: '', label: t('Follow the setting') }, ...tlsOptions.map((o) => ({ id: o.id, label: t(o.label) }))])}
        {kind === 'jmap'
          ? choice('auth', t('Sign-in method'), [{ id: 'basic', label: t('User name and password') }, { id: 'bearer', label: t('Token (Bearer)') }])
          : choice('auth', t('Sign-in method'), [{ id: '', label: t('Follow the setting') }, ...SSH_METHODS.map((o) => ({ id: o.id, label: t(o.label) }))])}
        {choice('protocol', t('Protocol'), [{ id: 'tcp', label: 'TCP' }, { id: 'udp', label: 'UDP' }])}
        {choice('starttls', t('Start TLS'), STARTTLS_CHOICES.map((o) => ({ id: o.id, label: t(o.label) })))}
        {choice('minVersion', t('Oldest TLS version'), [{ id: '', label: t('Follow the setting') }, ...TLS_VERSIONS.map((v) => ({ id: v, label: 'TLS ' + v }))])}
        {text('alpn', t('Protocols offered (ALPN)'), { placeholder: 'h2, http/1.1' })}
        {text('hostKey', t('Fingerprint of the host key'), { placeholder: 'SHA256:…' })}
        {number('port', t('Port'), { min: 1, max: 65535, placeholder: portHint })}
        {text('path', t('Path'), { placeholder: kind === 'jmap' ? '/.well-known/jmap' : '/' })}
        {choice('rejectWith', t('Wrong credentials'), [{ id: '', label: t('Follow the setting') }, { id: 'unknown_user', label: t('A user that does not exist') }, { id: 'wrong_password', label: t('The user of this check, with a wrong password') }])}
        {text('invalidUsername', t('Name of the unknown user'), { placeholder: 'smokeping-ng-probe' })}
        {text('username', t('User name'), { autocomplete: 'username', placeholder: 'probe@example.org' })}
        {secret('password', kind === 'jmap' && f.auth === 'bearer' ? t('Password or token') : t('Password'), t('A saved password is shown as •••••• and stays as it is until you type a new one.'))}
        {choice('openMailbox', AFTER_LOGIN[kind]?.label ?? t('After the sign-in'), [{ id: '', label: t('Off: measure the sign-in only') }, { id: 'on', label: t(AFTER_LOGIN[kind]?.on ?? 'On: also measure the next step') }])}
        {choice('method', t('Method'), plain(METHODS))}
        {text('name', t('Name'), { placeholder: onHost.address })}
        {choice('type', t('Record type'), plain(DNS_TYPES))}
        {text('server', t('Server'), { placeholder: '192.0.2.53' })}
        {text('expect', kind === 'socket' ? t('Expected in the answer') : t('Expected value'), { placeholder: kind === 'socket' ? '+PONG' : '192.0.2.10' })}
        {text('serverName', t('Server name'), { placeholder: 'www.example.org' })}
        {text('okStatus', t('Accepted statuses'), { placeholder: '200-399, 401' })}
        {text('expectText', t('Expected text'))}
        {number('followRedirects', t('Redirects to follow'), { min: 0, max: 20 })}
        {choice('verifyCertificate', t('Certificate check'), [{ id: '', label: t('Follow the setting') }, { id: 'on', label: t('On') }, { id: 'off', label: t('Off') }])}
        {choice('lookup', t('Name lookup in the time'), [{ id: '', label: t('Follow the setting') }, { id: 'include', label: t('Counts in the time') }, { id: 'exclude', label: t('Left out of the time') }])}
        {number('count', countLabel, { min: 1, max: login ? (depth === 'reject' ? 5 : 10) : kind === 'tls' || kind === 'socket' ? 20 : 100 })}
        {number('packetSize', t('Packet size in bytes'), { min: 16, max: 1400 })}
        {choice('ipVersion', t('IP version'), VERSIONS.map((v) => ({ id: v.id, label: t(v.label) })))}
        {text('sourceAddress', t('Source address'), { placeholder: '192.0.2.10' })}
      </div>
      {picking && (
        <PlacePicker
          value={selection}
          onChange={setSelection}
          paths={choices.paths}
          groups={choices.groups}
          followLabel={onFolder ? t('Use the places of the folder') : t('Use the places of the host')}
          inherited={selectionFrom(app.targets, onHost.id)}
        />
      )}
      {area('headers', t('Headers'), 3, t('One header per line, written Name: value. A saved value is shown as •••••• and stays as it is until you type a new one.'))}
      {area('body', t('Body'), 4, t('Sent with the request. Use it with the method POST.'))}
      {area('send', t('Text to send'), 3, t('Sent after the connection. Write \\r, \\n, \\t, \\\\ and \\xNN for special characters, for example PING\\r\\n. A UDP check needs it; a TCP check without it waits for the greeting of the server.'))}
      {depth === 'reject' && has('rejectWith') && (
        <p class="rounded-lg border border-warn/25 bg-warn-soft px-3 py-2 text-[13px] text-warn" role="note">
          {t('Every round is a failed sign-in in the log of the server, and a server or a tool such as fail2ban may block this machine after a few. The step of this check must be at least {seconds} seconds.', { seconds: rejectMin })}{' '}
          {(f.rejectWith || global('probe.login.reject_with')) === 'wrong_password' ? t('With the user of this check, the server may also lock that account.') : ''}
        </p>
      )}
      {login && f.tls === 'none' && depth === '' && <p class="text-xs text-bad" role="alert">{t('A password is never sent without encryption. Choose TLS from the start or STARTTLS, or set the depth to ready.')}</p>}
      {onFolder && <p class="text-xs text-muted-foreground">{t('Test it on a host of the folder.')}</p>}
      {result && <p class={cn('rounded-lg border px-3 py-2 text-[13px]', result.rtts.length ? 'border-ok/25 bg-ok-soft text-ok' : 'border-bad/25 bg-bad-soft text-bad')} role="status">{resultText(result, fmtMs)}</p>}
      {result?.stages && Object.keys(result.stages).length > 0 && <StageBar stages={result.stages} kind={kind} label={t('Time per stage of the test')} />}
      <Alert error={error} />
      <div class="sticky -bottom-4 -mx-5 flex flex-wrap items-center gap-2 border-t bg-card px-5 py-3">
        {check && kind === 'icmp' && <Button size="sm" variant="ghost" disabled={busy} onClick={() => void clear()}>{t('Follow the global settings')}</Button>}
        <div class="ml-auto flex flex-wrap gap-2">
          <Button disabled={busy} onClick={onClose}>{t('Cancel')}</Button>
          {!onFolder && <Button disabled={busy} onClick={test}>{t('Test now')}</Button>}
          <Button type="submit" variant="default" disabled={busy}>{t('Save check')}</Button>
        </div>
      </div>
    </form>
    </Dialog>
  )
}
