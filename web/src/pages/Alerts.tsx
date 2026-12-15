import { useCallback, useEffect, useState } from 'preact/hooks'
import { api, type ActiveAlert, type AlertEvent, type AlertRule, type AlertRuleDefaults } from '../api'
import { Alert } from '../components/Alert'
import { Channels } from '../components/Channels'
import { ALERTS_REFRESH_SECONDS, ALERT_PRESETS } from '../defaults'
import { t } from '../i18n'
import { linkClick } from '../router'
import { pathOf, useApp } from '../state'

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
]

/** The sentence that closes the description of a rule; the server writes the same words into the saved rule. */
export function scopeSentence(kind: string): string {
  switch (kind) {
    case 'icmp': return t('It looks at ping checks only.')
    case 'tcp': return t('It looks at TCP checks only.')
    case 'http': return t('It looks at HTTP checks only.')
    case 'dns': return t('It looks at DNS checks only.')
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
  return (
    <form class="rule-form" onSubmit={submit} aria-label={d.id ? t('Edit rule') : t('Add rule')}>
      <h2>{d.id ? t('Edit rule') : t('Add rule')}</h2>
      {!d.id && (
        <div class="presets" role="group" aria-label={t('Starting points')}>
          {ALERT_PRESETS.map((p) => (
            <button type="button" key={p.id} onClick={() => set({ metric: p.metric, raiseAbove: String(p.raiseAbove), clearBelow: String(p.clearBelow) })}>{t(p.label)}</button>
          ))}
        </div>
      )}
      <label for="rule-name">{t('Name (optional)')}</label>
      <input id="rule-name" type="text" value={d.name} onInput={(e) => set({ name: e.currentTarget.value })} />
      <label for="rule-target">{t('Applies to')}</label>
      <select id="rule-target" value={d.targetId} onChange={(e) => set({ targetId: Number(e.currentTarget.value) })}>
        <option value={0}>{t('Every host')}</option>
        {targets.map((x) => <option key={x.id} value={x.id}>{x.label}</option>)}
      </select>
      <label for="rule-kind">{t('Kind of check')}</label>
      <select id="rule-kind" value={d.checkKind} onChange={(e) => set({ checkKind: e.currentTarget.value })}>
        {KINDS.map((k) => <option key={k.id} value={k.id}>{t(k.label)}</option>)}
      </select>
      <label for="rule-metric">{t('Measured value')}</label>
      <select id="rule-metric" value={d.metric} onChange={(e) => set({ metric: e.currentTarget.value as Draft['metric'] })}>
        <option value="loss">{t('Packet loss in percent')}</option>
        <option value="median">{t('Median round trip time in milliseconds')}</option>
      </select>
      <div class="rule-grid">
        <div><label for="rule-raise">{t('Starts when above')}</label><input id="rule-raise" type="text" inputMode="decimal" value={d.raiseAbove} onInput={(e) => set({ raiseAbove: e.currentTarget.value })} /></div>
        <div><label for="rule-raise-rounds">{t('Rounds in a row to start')}</label><input id="rule-raise-rounds" type="text" inputMode="numeric" value={d.raiseRounds} onInput={(e) => set({ raiseRounds: e.currentTarget.value })} /></div>
        <div><label for="rule-clear">{t('Ends when at or below')}</label><input id="rule-clear" type="text" inputMode="decimal" value={d.clearBelow} onInput={(e) => set({ clearBelow: e.currentTarget.value })} /></div>
        <div><label for="rule-clear-rounds">{t('Rounds in a row to end')}</label><input id="rule-clear-rounds" type="text" inputMode="numeric" value={d.clearRounds} onInput={(e) => set({ clearRounds: e.currentTarget.value })} /></div>
      </div>
      <p class="muted small">{t('A round without any answer counts as above the limit for the median and never as below it. The most rounds in a row are {max}.', { max: defaults.maxRounds })}</p>
      {preview && <p class="rule-preview" aria-live="polite">{preview}</p>}
      <Alert error={error} />
      <div class="dialog-actions">
        <button type="button" onClick={onCancel}>{t('Cancel')}</button>
        <button type="submit" class="primary" disabled={busy}>{t('Save rule')}</button>
      </div>
    </form>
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

  return (
    <section class="page">
      <header class="page-head">
        <div>
          <h1>{t('Alarms')}</h1>
          <p class="muted">{t('A rule starts an alarm when a value stays beyond its limit for several rounds in a row, and ends it when the value stays back inside a second limit. The two limits keep an alarm from flickering.')}</p>
        </div>
      </header>
      <Alert error={error} />

      <h2>{t('Active now')}</h2>
      {loaded && active.length === 0 && <p class="muted">{t('No alarm is active.')}</p>}
      {active.length > 0 && (
        <ul class="alarm-list">
          {active.map((a) => (
            <li key={`${a.ruleId}-${a.checkId}`} class="alarm">
              <a href={`/targets/${a.targetId}`} onClick={linkClick}><strong>{a.targetName}</strong></a>
              <span class="muted small"> {a.ruleName} · {t('since {time}', { time: when(a.since) })}</span>
              <div>{a.message}</div>
            </li>
          ))}
        </ul>
      )}

      <h2>{t('Rules')}</h2>
      {loaded && rules.length === 0 && !form && (
        <div class="empty">
          <h3>{t('No rules yet')}</h3>
          <p>{t('Without a rule nothing raises an alarm. Add one, for example for hosts that stop answering.')}</p>
        </div>
      )}
      {rules.length > 0 && (
        <table class="data rules">
          <thead><tr><th>{t('Name')}</th><th>{t('Applies to')}</th><th>{t('Rule')}</th><th><span class="sr-only">{t('Actions')}</span></th></tr></thead>
          <tbody>
            {rules.map((r) => (
              <tr key={r.id} class={r.enabled ? '' : 'off'}>
                <td>{r.name}{!r.enabled && <span class="muted small"> ({t('off')})</span>}</td>
                <td>{scope(r)}<span class="muted small"> · {t(KINDS.find((k) => k.id === (r.checkKind ?? ''))?.label ?? r.checkKind)}</span></td>
                <td class="sentence">{r.sentence}</td>
                <td class="row-actions">
                  <button type="button" onClick={() => setForm(edit(r))}>{t('Edit')}</button>
                  <button type="button" onClick={() => run(() => api.patchAlertRule(r.id, { enabled: !r.enabled }))}>{r.enabled ? t('Turn off') : t('Turn on')}</button>
                  <button type="button" class="danger" onClick={() => { if (confirm(t('Delete the rule "{name}"? Its alarms end.', { name: r.name }))) void run(() => api.deleteAlertRule(r.id)) }}>{t('Delete')}</button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {form ? (
        <RuleForm draft={form} defaults={defaults} onCancel={() => setForm(null)} onSaved={saved} />
      ) : (
        <p><button type="button" class="primary" onClick={() => setForm(blank())}>{t('Add rule')}</button></p>
      )}

      <Channels />

      <h2>{t('History')}</h2>
      {loaded && events.length === 0 && <p class="muted">{t('Nothing has happened yet.')}</p>}
      {events.length > 0 && (
        <div class="table-scroll">
          <table class="data history">
            <thead><tr><th>{t('Time')}</th><th>{t('Event')}</th><th>{t('Endpoint')}</th><th>{t('Message')}</th></tr></thead>
            <tbody>
              {events.map((e) => (
                <tr key={e.id}>
                  <td>{when(e.at)}</td>
                  <td><span class={`badge ${e.kind === 'raised' ? 'badge-bad' : 'badge-ok'}`}>{e.kind === 'raised' ? t('Started') : t('Ended')}</span></td>
                  <td>{e.targetName}</td>
                  <td class="sentence">
                    {e.message}
                    {e.traceId > 0 && <> <a class="small" href={`/targets/${e.targetId}?trace=${e.traceId}`} onClick={linkClick}>{t('Show path')}</a></>}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  )
}
