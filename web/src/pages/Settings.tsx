import { useEffect, useState } from 'preact/hooks'
import { api, type SettingItem } from '../api'
import { Alert } from '../components/Alert'
import { t, tn } from '../i18n'

/** Titles of the groups. A key belongs to the longest prefix listed here; others group by their first part. */
const GROUP_TITLES: Record<string, string> = {
  server: 'Web server',
  data: 'Storage',
  check: 'Measuring',
  health: 'Measuring health',
  status: 'State of endpoints',
  'probe.icmp': 'Ping',
  'probe.tcp': 'TCP port checks',
  'probe.http': 'Website checks',
  'probe.dns': 'DNS checks',
  store: 'Writing measurements',
  alerts: 'Alarms',
  agent: 'Agents',
  paths: 'Paths',
  trace: 'Path traces',
  notify: 'Notifications',
  security: 'Security',
  detect: 'Adding endpoints',
  retention: 'Keeping measurements',
  target: 'Allowed targets',
  import: 'Import',
  auth: 'Sign-in',
  graph: 'Graphs',
  api: 'API',
  session: 'Sessions',
  ui: 'Interface',
}

/** Word endings of keys that only name the unit, which the field shows anyway. */
const UNIT_ENDINGS = ['seconds', 'ms', 'kb', 'mb', 'hours', 'days', 'minutes', 'percent']

/** Words that keep their capitals in a readable name. */
const ACRONYMS = new Set(['ip', 'icmp', 'tcp', 'udp', 'http', 'https', 'dns', 'tls', 'ttl', 'mtu', 'api', 'url', 'mcp', 'ui', 'id'])

export function groupOf(key: string): string {
  const parts = key.split('.')
  for (let n = parts.length - 1; n > 0; n--) {
    const prefix = parts.slice(0, n).join('.')
    if (GROUP_TITLES[prefix]) return prefix
  }
  return parts[0] ?? ''
}

/** A readable name from the key: "probe.icmp.packet_interval_ms" becomes "Packet interval". */
export function labelOf(key: string): string {
  const group = groupOf(key)
  const rest = key.slice(group.length + 1) || key
  const words = rest.replace(/\./g, '_').split('_').filter(Boolean)
  while (words.length > 1 && UNIT_ENDINGS.includes(words[words.length - 1]!)) words.pop()
  const text = words.map((w) => (ACRONYMS.has(w) ? w.toUpperCase() : w)).join(' ')
  return text.charAt(0).toUpperCase() + text.slice(1)
}

function boundsOf(item: SettingItem): string {
  if (item.min !== undefined || item.max !== undefined) return t('Allowed: {min} to {max}', { min: item.min ?? '…', max: item.max ?? '…' }) + (item.unit ? ` ${item.unit}` : '')
  return item.unit ? t('Unit: {unit}', { unit: item.unit }) : ''
}

interface RowProps {
  item: SettingItem
  value: string
  error: unknown
  busy: boolean
  onInput: (value: string) => void
  onReset: () => void
}

function Row({ item, value, error, busy, onInput, onReset }: RowProps) {
  const id = `s-${item.key}`
  const changed = value !== item.value
  return (
    <div class={`setting${changed ? ' changed' : ''}`}>
      <div class="setting-name">
        <label for={id}>{labelOf(item.key)}</label>
        <code class="muted small">{item.key}</code>
        {item.saved && <span class="tag">{t('Changed from the default')}</span>}
        {changed && <span class="tag tag-warn">{t('Not saved yet')}</span>}
      </div>
      <p id={`${id}-help`} class="muted small">{item.help} {boundsOf(item)}</p>
      <div class="setting-input">
        {item.options ? (
          <select id={id} aria-describedby={`${id}-help`} value={value} onChange={(e) => onInput(e.currentTarget.value)}>{item.options.map((o) => <option key={o}>{o}</option>)}</select>
        ) : item.type === 'list' ? (
          <textarea id={id} aria-describedby={`${id}-help`} rows={2} value={value} onInput={(e) => onInput(e.currentTarget.value)} />
        ) : (
          <input id={id} aria-describedby={`${id}-help`} type="text" inputMode={item.type === 'number' ? 'numeric' : undefined} value={value} onInput={(e) => onInput(e.currentTarget.value)} />
        )}
        <button type="button" disabled={busy || !item.saved} onClick={onReset} title={t('Back to the default: {value}', { value: item.default || t('(empty)') })}>{t('Reset')}</button>
      </div>
      <Alert error={error} />
    </div>
  )
}

export function Settings() {
  const [items, setItems] = useState<SettingItem[]>([])
  const [problems, setProblems] = useState<string[]>([])
  const [error, setError] = useState<unknown>(null)
  const [draft, setDraft] = useState<Record<string, string>>({})
  const [errors, setErrors] = useState<Record<string, unknown>>({})
  const [busy, setBusy] = useState(false)
  const [query, setQuery] = useState('')
  const [onlyChanged, setOnlyChanged] = useState(false)
  const [note, setNote] = useState('')
  useEffect(() => {
    api.settings().then((r) => { setItems(r.settings); setProblems(r.problems ?? []) }).catch(setError)
  }, [])

  const update = (n: SettingItem) => setItems((all) => all.map((x) => (x.key === n.key ? n : x)))
  const valueOf = (i: SettingItem) => draft[i.key] ?? i.value
  const dirty = items.filter((i) => draft[i.key] !== undefined && draft[i.key] !== i.value)

  const saveAll = async () => {
    setBusy(true)
    setNote('')
    const failed: Record<string, unknown> = {}
    const left: Record<string, string> = {}
    let saved = 0
    for (const i of dirty) {
      try {
        update(await api.putSetting(i.key, draft[i.key]!))
        saved++
      } catch (e) {
        failed[i.key] = e
        left[i.key] = draft[i.key]!
      }
    }
    setErrors(failed)
    setDraft(left)
    setBusy(false)
    const failedCount = Object.keys(failed).length
    setNote(failedCount ? t('{saved} saved, {failed} not saved. The fields with a message say why.', { saved, failed: failedCount }) : tn(saved, '{saved} setting saved.', '{saved} settings saved.', { saved }))
  }
  const reset = async (i: SettingItem) => {
    setBusy(true)
    try {
      update(await api.resetSetting(i.key))
      setDraft(({ [i.key]: _, ...rest }) => rest)
      setErrors(({ [i.key]: _, ...rest }) => rest)
    } catch (e) {
      setErrors((all) => ({ ...all, [i.key]: e }))
    } finally {
      setBusy(false)
    }
  }

  const q = query.trim().toLowerCase()
  const visible = items.filter((i) => (!onlyChanged || i.saved || draft[i.key] !== undefined)
    && (!q || i.key.toLowerCase().includes(q) || labelOf(i.key).toLowerCase().includes(q) || i.help.toLowerCase().includes(q)))
  const groups = new Map<string, SettingItem[]>()
  for (const i of visible) groups.set(groupOf(i.key), [...(groups.get(groupOf(i.key)) ?? []), i])
  const titleOf = (g: string) => t(GROUP_TITLES[g] ?? g)
  const row = (i: SettingItem) => (
    <Row key={i.key} item={i} value={valueOf(i)} error={errors[i.key]} busy={busy}
      onInput={(v) => setDraft((d) => ({ ...d, [i.key]: v }))} onReset={() => void reset(i)} />
  )

  return (
    <section class="page page-wide settings-page">
      <header class="page-head">
        <div>
          <h1>{t('Settings')}</h1>
          <p class="muted">{t('Most changes apply right away. Settings read at start take effect after the server restarts. Values from the environment or a file can be overridden here; Reset returns to the default.')}</p>
        </div>
      </header>
      <Alert error={error} />
      {problems.map((p) => <Alert key={p} error={p} kind="warning" />)}
      <div class="settings-filter" role="search">
        <label class="inline grow">{t('Find a setting')}<input type="search" value={query} onInput={(e) => setQuery(e.currentTarget.value)} placeholder={t('for example timeout or loss')} /></label>
        <label class="inline"><input type="checkbox" checked={onlyChanged} onChange={(e) => setOnlyChanged(e.currentTarget.checked)} /> {t('Only changed settings')}</label>
      </div>
      <div class="settings-layout">
        <nav class="settings-index" aria-label={t('Groups of settings')}>
          <ul>{[...groups.keys()].map((g) => <li key={g}><a href={`#group-${g}`}>{titleOf(g)}</a></li>)}</ul>
        </nav>
        <div>
          {items.length > 0 && groups.size === 0 && <p class="muted">{t('No setting matches. Change the search or show all settings.')}</p>}
          {[...groups].map(([group, list]) => {
            const live = list.filter((i) => !i.restart)
            const atStart = list.filter((i) => i.restart)
            return (
              <fieldset key={group} id={`group-${group}`} class="group">
                <legend>{titleOf(group)}</legend>
                {live.map(row)}
                {atStart.length > 0 && (
                  <details class="restart-settings" open={Boolean(q) || atStart.some((i) => draft[i.key] !== undefined || errors[i.key])}>
                    <summary>{t('Read at start: {count}', { count: atStart.length })}</summary>
                    {atStart.map(row)}
                  </details>
                )}
              </fieldset>
            )
          })}
        </div>
      </div>
      {(dirty.length > 0 || note) && (
        <div class="save-bar" role="region" aria-label={t('Unsaved changes')}>
          <span role="status">{dirty.length > 0 ? tn(dirty.length, '{count} unsaved change', '{count} unsaved changes', { count: dirty.length }) : note}</span>
          {dirty.length > 0 && (
            <>
              <button type="button" onClick={() => { setDraft({}); setErrors({}); setNote('') }} disabled={busy}>{t('Discard')}</button>
              <button type="button" class="primary" onClick={() => void saveAll()} disabled={busy}>{busy ? t('Saving…') : t('Save changes')}</button>
            </>
          )}
        </div>
      )}
    </section>
  )
}
