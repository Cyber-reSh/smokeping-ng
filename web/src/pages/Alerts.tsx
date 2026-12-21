import { useCallback, useEffect, useState } from 'preact/hooks'
import { api, type ActiveAlert, type AlertEvent, type AlertRule, type AlertRuleDefaults } from '../api'
import { Alert } from '../components/Alert'
import { Channels } from '../components/Channels'
import { ALERTS_REFRESH_SECONDS, ALERT_PRESETS } from '../defaults'
import { t } from '../i18n'
import { linkClick } from '../router'
import { pathOf, targetPathOf, useApp } from '../state'
import { Icon } from '../components/Icon'
import { Button, cn } from '../ui/Button'
import { Badge, Empty, Switch } from '../ui/Controls'
import { Dialog } from '../ui/Dialog'
import { confirmAction, inputClass } from '../ui/Feedback'
import { Menu } from '../ui/Menu'
import { Page, PageHeader, SectionTitle } from '../ui/Page'

/** The values of the rule form, as the person typed them. */
interface Draft {
  id?: number
  name: string
  targetId: number
  /** The kind of check the rule looks at; empty for every kind. */
  checkKind: string
  metric: 'loss' | 'median'
  raiseAbove: string
  raiseRounds: string
  clearBelow: string
  clearRounds: string
}

const unit = (metric: string) => (metric === 'loss' ? '%' : 'ms')

/** The rule in plain words, as far as the form is filled in. */
export function describe(d: Draft): string {
  const raise = Number(d.raiseAbove), clear = Number(d.clearBelow)
  if (d.raiseAbove.trim() === '' || d.clearBelow.trim() === '' || Number.isNaN(raise) || Number.isNaN(clear)) return ''
  const what = d.metric === 'loss' ? t('Loss') : t('Median')
  return t('{what} above {raise} {unit} for {raiseRounds} in a row starts an alarm; it ends when the value stays at or below {clear} {unit} for {clearRounds} in a row.', {
    what, raise, clear, unit: unit(d.metric), raiseRounds: roundsText(d.raiseRounds), clearRounds: roundsText(d.clearRounds),
  })
}

/** The kinds a rule can look at, as the form offers them. */
const KINDS: Array<{ id: string; label: string }> = [
  { id: '', label: 'Every kind of check' },
  { id: 'icmp', label: 'Ping' },
  { id: 'tcp', label: 'TCP' },
  { id: 'http', label: 'HTTP' },
  { id: 'dns', label: 'DNS' },
  { id: 'imap', label: 'IMAP sign-in' },
  { id: 'jmap', label: 'JMAP sign-in' },
  { id: 'pop3', label: 'POP3 sign-in' },
  { id: 'smtp', label: 'SMTP sign-in' },
  { id: 'ftp', label: 'FTP sign-in' },
  { id: 'ssh', label: 'SSH sign-in' },
  { id: 'sftp', label: 'SFTP sign-in' },
  { id: 'redis', label: 'Redis sign-in' },
  { id: 'postgres', label: 'PostgreSQL sign-in' },
  { id: 'mysql', label: 'MySQL sign-in' },
  { id: 'ldap', label: 'LDAP sign-in' },
  { id: 'ntp', label: 'NTP' },
  { id: 'tls', label: 'TLS' },
  { id: 'socket', label: 'Socket' },
]

/** The sentence that closes the description of a rule; the server writes the same words into the saved rule. */
export function scopeSentence(kind: string): string {
  switch (kind) {
    case 'icmp': return t('It looks at ping checks only.')
    case 'tcp': return t('It looks at TCP checks only.')
    case 'http': return t('It looks at HTTP checks only.')
    case 'dns': return t('It looks at DNS checks only.')
    case 'imap': return t('It looks at IMAP sign-in checks only.')
    case 'jmap': return t('It looks at JMAP sign-in checks only.')
    case 'pop3': return t('It looks at POP3 sign-in checks only.')
    case 'smtp': return t('It looks at SMTP sign-in checks only.')
    case 'ftp': return t('It looks at FTP sign-in checks only.')
    case 'ssh': return t('It looks at SSH sign-in checks only.')
    case 'sftp': return t('It looks at SFTP sign-in checks only.')
    case 'redis': return t('It looks at Redis sign-in checks only.')
    case 'postgres': return t('It looks at PostgreSQL sign-in checks only.')
    case 'mysql': return t('It looks at MySQL sign-in checks only.')
    case 'ldap': return t('It looks at LDAP sign-in checks only.')
    case 'ntp': return t('It looks at NTP checks only.')
    case 'tls': return t('It looks at TLS checks only.')
    case 'socket': return t('It looks at socket checks only.')
    default: return t('It looks at every kind of check.')
  }
}

function roundsText(n: string): string {
  return n.trim() === '1' ? t('1 round') : t('{count} rounds', { count: n.trim() || '…' })
}

function RuleForm({ draft, defaults, onCancel, onSaved }: { draft: Draft; defaults: AlertRuleDefaults; onCancel: () => void; onSaved: () => void }) {
  const app = useApp()
  const [d, setD] = useState(draft)
  const [error, setError] = useState<unknown>(null)
  const [busy, setBusy] = useState(false)
  const set = (patch: Partial<Draft>) => setD((cur) => ({ ...cur, ...patch }))
  const targets = app.targets.map((x) => ({ id: x.id, label: pathOf(app.targets, x.id) + (x.kind === 'folder' ? ' ' + t('(folder)') : '') })).sort((a, b) => a.label.localeCompare(b.label))

  const submit = async (e: Event) => {
    e.preventDefault()
    const num = (text: string, label: string): number | null => {
      const v = text.trim() === '' ? NaN : Number(text)
      if (Number.isNaN(v)) { setError(t('Enter a number for "{label}".', { label })); return null }
      return v
    }
    const raiseAbove = num(d.raiseAbove, t('Starts when above')), raiseRounds = num(d.raiseRounds, t('Rounds in a row to start'))
    const clearBelow = num(d.clearBelow, t('Ends when at or below')), clearRounds = num(d.clearRounds, t('Rounds in a row to end'))
    if (raiseAbove === null || raiseRounds === null || clearBelow === null || clearRounds === null) return
    const body = { name: d.name.trim() || undefined, targetId: d.targetId, checkKind: d.checkKind, metric: d.metric, raiseAbove, raiseRounds, clearBelow, clearRounds }
    setBusy(true)
    setError(null)
    try {
      if (d.id) await api.patchAlertRule(d.id, { ...body, name: d.name.trim() })
      else await api.createAlertRule(body)
      onSaved()
    } catch (err) {
      setError(err)
    } finally {
      setBusy(false)
    }
  }

  const described = describe(d)
  const preview = described && `${described} ${scopeSentence(d.checkKind)}`
  const field = 'grid content-start gap-1.5 text-sm font-medium'
  const limit = (id: string, label: string, value: string, key: keyof Draft, suffix: string, mode: 'decimal' | 'numeric') => (
    <div class={field}>
      <label for={id}>{label}</label>
      <div class="relative">
        <input id={id} class={cn(inputClass, 'pr-14 num')} type="text" inputMode={mode} value={value} onInput={(e) => set({ [key]: e.currentTarget.value } as Partial<Draft>)} />
        <span class="pointer-events-none absolute inset-y-0 right-3 grid place-items-center text-xs font-normal text-muted-foreground">{suffix}</span>
      </div>
    </div>
  )
  return (
    <Dialog wide title={d.id ? t('Edit rule') : t('Add rule')} onClose={onCancel}>
      <form class="space-y-5" onSubmit={submit} aria-label={d.id ? t('Edit rule') : t('Add rule')} noValidate>
        {!d.id && (
          <div class="flex flex-wrap items-center gap-2" role="group" aria-label={t('Starting points')}>
            <span class="text-xs text-muted-foreground">{t('Start from')}</span>
            {ALERT_PRESETS.map((p) => (
              <Button size="sm" key={p.id} onClick={() => set({ metric: p.metric, raiseAbove: String(p.raiseAbove), clearBelow: String(p.clearBelow) })}>{t(p.label)}</Button>
            ))}
          </div>
        )}
        <div class={field}>
          <label for="rule-name">{t('Name (optional)')}</label>
          <input id="rule-name" class={inputClass} type="text" value={d.name} onInput={(e) => set({ name: e.currentTarget.value })} />
        </div>
        <div class="grid gap-4 sm:grid-cols-2">
          <div class={field}>
            <label for="rule-target">{t('Applies to')}</label>
            <select id="rule-target" class={inputClass} value={d.targetId} onChange={(e) => set({ targetId: Number(e.currentTarget.value) })}>
              <option value={0}>{t('Every host')}</option>
              {targets.map((x) => <option key={x.id} value={x.id}>{x.label}</option>)}
            </select>
          </div>
          <div class={field}>
            <label for="rule-kind">{t('Kind of check')}</label>
            <select id="rule-kind" class={inputClass} value={d.checkKind} onChange={(e) => set({ checkKind: e.currentTarget.value })}>
              {KINDS.map((k) => <option key={k.id} value={k.id}>{t(k.label)}</option>)}
            </select>
          </div>
        </div>
        <div class={field}>
          <label for="rule-metric">{t('Measured value')}</label>
          <select id="rule-metric" class={inputClass} value={d.metric} onChange={(e) => set({ metric: e.currentTarget.value as Draft['metric'] })}>
            <option value="loss">{t('Packet loss in percent')}</option>
            <option value="median">{t('Median round trip time in milliseconds')}</option>
          </select>
        </div>
        <fieldset class="grid gap-4 rounded-lg border p-4 sm:grid-cols-2">
          <legend class="px-1 text-sm font-medium">{t('Limits')}</legend>
          {limit('rule-raise', t('Starts when above'), d.raiseAbove, 'raiseAbove', unit(d.metric), 'decimal')}
          {limit('rule-raise-rounds', t('Rounds in a row to start'), d.raiseRounds, 'raiseRounds', t('rounds'), 'numeric')}
          {limit('rule-clear', t('Ends when at or below'), d.clearBelow, 'clearBelow', unit(d.metric), 'decimal')}
          {limit('rule-clear-rounds', t('Rounds in a row to end'), d.clearRounds, 'clearRounds', t('rounds'), 'numeric')}
          <p class="text-xs text-muted-foreground sm:col-span-2">{t('A round without any answer counts as above the limit for the median and never as below it. The most rounds in a row are {max}.', { max: defaults.maxRounds })}</p>
        </fieldset>
        {preview && <p class="rounded-lg border border-brand/30 bg-brand-soft px-3 py-2 text-[13px]" aria-live="polite">{preview}</p>}
        <Alert error={error} />
        <div class="sticky -bottom-4 -mx-5 flex flex-wrap justify-end gap-2 border-t bg-card px-5 py-3">
          <Button onClick={onCancel}>{t('Cancel')}</Button>
          <Button type="submit" variant="default" disabled={busy}>{t('Save rule')}</Button>
        </div>
      </form>
    </Dialog>
  )
}

const when = (iso: string) => new Date(iso).toLocaleString()

export function Alerts() {
  const app = useApp()
  const [active, setActive] = useState<ActiveAlert[]>([])
  const [events, setEvents] = useState<AlertEvent[]>([])
  const [rules, setRules] = useState<AlertRule[]>([])
  const [defaults, setDefaults] = useState<AlertRuleDefaults>({ raiseRounds: 3, clearRounds: 3, maxRounds: 100 })
  const [form, setForm] = useState<Draft | null>(null)
  const [error, setError] = useState<unknown>(null)
  const [loaded, setLoaded] = useState(false)

  const load = useCallback(async () => {
    try {
      const [a, r] = await Promise.all([api.alerts(), api.alertRules()])
      setActive(a.active)
      setEvents(a.events)
      setRules(r.rules)
      setDefaults(r.defaults)
      setError(null)
    } catch (e) {
      setError(e)
    } finally {
      setLoaded(true)
    }
  }, [])
  useEffect(() => {
    void load()
    if (ALERTS_REFRESH_SECONDS <= 0) return
    const timer = setInterval(load, ALERTS_REFRESH_SECONDS * 1000)
    return () => clearInterval(timer)
  }, [load])

  const blank = (): Draft => ({ name: '', targetId: 0, checkKind: defaults.checkKind ?? '', metric: 'loss', raiseAbove: '20', raiseRounds: String(defaults.raiseRounds), clearBelow: '5', clearRounds: String(defaults.clearRounds) })
  const edit = (r: AlertRule): Draft => ({ id: r.id, name: r.name, targetId: r.targetId, checkKind: r.checkKind ?? '', metric: r.metric, raiseAbove: String(r.raiseAbove), raiseRounds: String(r.raiseRounds), clearBelow: String(r.clearBelow), clearRounds: String(r.clearRounds) })
  const saved = () => { setForm(null); void load(); void app.reload() }
  const run = async (fn: () => Promise<unknown>) => {
    try { await fn(); setError(null); void load(); void app.reload() } catch (e) { setError(e) }
  }
  const scope = (r: AlertRule) => (r.targetId === 0 ? t('Every host') : pathOf(app.targets, r.targetId) || t('(removed)'))

  const remove = async (r: AlertRule) => {
    const ok = await confirmAction({ title: t('Delete the rule "{name}"?', { name: r.name }), body: t('Its alarms end, and it raises no new ones. This cannot be undone.'), action: t('Delete rule'), danger: true })
    if (ok) void run(() => api.deleteAlertRule(r.id))
  }
  const th = 'px-4 py-2 text-left font-medium'
  return (
    <Page>
      <PageHeader title={t('Alarms')}
        description={t('A rule starts an alarm when a value stays beyond its limit for several rounds in a row, and ends it when the value stays back inside a second limit. The two limits keep an alarm from flickering.')}
        actions={<Button variant="default" onClick={() => setForm(blank())}><Icon name="plus" />{t('Add rule')}</Button>} />
      <div class="space-y-8">
        <Alert error={error} />

        <section aria-labelledby="alarms-active">
          <SectionTitle id="alarms-active">{t('Active now')}{active.length > 0 && <Badge tone="bad" class="ml-2">{active.length}</Badge>}</SectionTitle>
          {loaded && active.length === 0 && (
            <p class="flex items-center gap-2 rounded-xl border bg-card px-4 py-3 text-muted-foreground"><Icon name="check" class="text-ok" />{t('No alarm is active.')}</p>
          )}
          {active.length > 0 && (
            <ul class="grid gap-3 md:grid-cols-2">
              {active.map((a) => (
                <li key={`${a.ruleId}-${a.checkId}`} class="rounded-xl border border-bad/30 bg-bad-soft p-4">
                  <p class="flex flex-wrap items-baseline gap-x-2">
                    <a class="font-semibold hover:underline" href={targetPathOf(app.targets, a.targetId)} onClick={linkClick}>{a.targetName}</a>
                    <span class="text-xs text-muted-foreground">{a.ruleName} · {t('since {time}', { time: when(a.since) })}</span>
                  </p>
                  <p class="mt-1 text-[13px]">{a.message}</p>
                </li>
              ))}
            </ul>
          )}
        </section>

        <section aria-labelledby="alarm-rules">
          <SectionTitle id="alarm-rules">{t('Rules')}</SectionTitle>
          {loaded && rules.length === 0 && (
            <Empty title={t('No rules yet')} body={t('Without a rule nothing raises an alarm. Add one, for example for hosts that stop answering.')} />
          )}
          {rules.length > 0 && (
            <div class="relative overflow-x-auto rounded-xl border bg-card shadow-xs">
              <table class="w-full text-[13px]">
                <thead class="bg-muted/60 text-xs text-muted-foreground">
                  <tr><th class="w-14 px-4 py-2 text-left font-medium">{t('On')}</th><th class={th}>{t('Rule')}</th><th class="w-28"><span class="sr-only">{t('Actions')}</span></th></tr>
                </thead>
                <tbody>
                  {rules.map((r) => (
                    <tr key={r.id} class={cn('border-t align-top', !r.enabled && 'text-muted-foreground')}>
                      <td class="px-4 py-3"><Switch hideLabel label={t('Active: {name}', { name: r.name })} checked={r.enabled} onChange={() => run(() => api.patchAlertRule(r.id, { enabled: !r.enabled }))} /></td>
                      <td class="px-4 py-3">
                        <p class="flex flex-wrap items-baseline gap-x-2">
                          <span class="font-medium text-foreground">{r.name}</span>{!r.enabled && <span>({t('off')})</span>}
                          <span class="text-xs text-muted-foreground">{scope(r)} · {t(KINDS.find((k) => k.id === (r.checkKind ?? ''))?.label ?? r.checkKind)}</span>
                        </p>
                        <p class="mt-1 max-w-prose">{r.sentence}</p>
                      </td>
                      <td class="px-3 py-2">
                        <div class="flex justify-end gap-1">
                          <Button size="sm" onClick={() => setForm(edit(r))}>{t('Edit')}</Button>
                          <Menu label={t('More actions for {name}', { name: r.name })} items={[{ label: t('Delete'), danger: true, onSelect: () => void remove(r) }]} />
                        </div>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </section>

        <Channels />

        <section aria-labelledby="alarm-history">
          <SectionTitle id="alarm-history">{t('History')}</SectionTitle>
          {loaded && events.length === 0 && <p class="text-muted-foreground">{t('Nothing has happened yet.')}</p>}
          {events.length > 0 && (
            <div class="relative overflow-x-auto rounded-xl border bg-card shadow-xs">
              <table class="w-full text-[13px]">
                <thead class="bg-muted/60 text-xs text-muted-foreground">
                  <tr><th class={th}>{t('Time')}</th><th class={th}>{t('Event')}</th><th class={cn(th, 'hidden md:table-cell')}>{t('Endpoint')}</th><th class={th}>{t('Message')}</th></tr>
                </thead>
                <tbody>
                  {events.map((e) => (
                    <tr key={e.id} class="border-t align-top">
                      <td class="whitespace-nowrap px-4 py-2.5 text-muted-foreground num">{when(e.at)}</td>
                      <td class="px-4 py-2.5"><Badge tone={e.kind === 'raised' ? 'bad' : 'ok'}>{e.kind === 'raised' ? t('Started') : t('Ended')}</Badge></td>
                      <td class="hidden px-4 py-2.5 font-medium md:table-cell">{e.targetName}</td>
                      <td class="max-w-prose px-4 py-2.5">
                        {e.message}
                        {e.traceId > 0 && <> <a class="whitespace-nowrap text-xs font-medium text-brand hover:underline" href={`${targetPathOf(app.targets, e.targetId)}?trace=${e.traceId}`} onClick={linkClick}>{t('Show path')}</a></>}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </section>
      </div>
      {form && <RuleForm draft={form} defaults={defaults} onCancel={() => setForm(null)} onSaved={saved} />}
    </Page>
  )
}
