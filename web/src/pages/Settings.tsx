import { useCallback, useEffect, useState } from 'preact/hooks'
import { api, type SettingItem } from '../api'
import { Alert } from '../components/Alert'
import { t, tn } from '../i18n'
import { Icon } from '../components/Icon'
import { Button, cn } from '../ui/Button'
import { Badge, Count, Skeleton, Switch } from '../ui/Controls'
import { confirmAction, inputClass, toast } from '../ui/Feedback'
import { useLeaveGuard } from '../router'
import { useApp } from '../state'
import { Page, PageHeader } from '../ui/Page'

/** Titles of the groups. A key belongs to the longest prefix listed here; others group by their first part. */
const GROUP_TITLES: Record<string, string> = {
  server: 'Web server',
  data: 'Storage',
  backup: 'Copies of the database',
  check: 'Measuring',
  health: 'Measuring health',
  status: 'State of endpoints',
  'probe.icmp': 'Ping',
  'probe.tcp': 'TCP port checks',
  'probe.http': 'Website checks',
  'probe.dns': 'DNS checks',
  'probe.imap': 'IMAP sign-in checks',
  'probe.jmap': 'JMAP sign-in checks',
  'probe.pop3': 'POP3 sign-in checks',
  'probe.smtp': 'SMTP sign-in checks',
  'probe.ftp': 'FTP sign-in checks',
  'probe.ssh': 'SSH sign-in checks',
  'probe.sftp': 'SFTP sign-in checks',
  'probe.redis': 'Redis sign-in checks',
  'probe.postgres': 'PostgreSQL sign-in checks',
  'probe.mysql': 'MySQL sign-in checks',
  'probe.ldap': 'LDAP sign-in checks',
  'probe.ntp': 'NTP checks',
  'probe.tls': 'TLS checks',
  'probe.socket': 'Socket checks',
  'probe.login': 'Wrong sign-ins',
  'probe.mail': 'Mail sign-in checks',
  store: 'Writing measurements',
  trash: 'Trash',
  alerts: 'Alarms',
  satellite: 'Satellites',
  uplink: 'Uplinks',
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
const ACRONYMS = new Set(['ip', 'icmp', 'tcp', 'udp', 'http', 'https', 'dns', 'tls', 'ttl', 'mtu', 'api', 'url', 'mcp', 'ui', 'id', 'imap', 'jmap', 'pop3', 'smtp', 'ftp', 'ssh', 'sftp', 'redis', 'ldap', 'ntp', 'mysql', 'tls', 'alpn', 'ehlo', 'totp'])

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

/** Options that mean on and off, shown as a switch. */
const TOGGLES: Array<[string, string]> = [['on', 'off'], ['true', 'false'], ['yes', 'no']]
const toggleOf = (options?: string[]) => TOGGLES.find(([on, off]) => options?.length === 2 && options.includes(on) && options.includes(off))

function Row({ item, value, error, busy, onInput, onReset }: RowProps) {
  const id = `s-${item.key}`
  const changed = value !== item.value
  const toggle = toggleOf(item.options)
  const described = `${id}-help`
  return (
    <div class={cn('grid gap-3 px-5 py-4 md:grid-cols-[minmax(0,1fr)_minmax(14rem,20rem)] md:gap-6', changed && 'bg-warn-soft/60')}>
      <div class="min-w-0 space-y-1">
        <div class="flex flex-wrap items-center gap-2">
          <label for={id} class="font-medium">{labelOf(item.key)}</label>
          {item.saved && <Badge tone="neutral">{t('Changed from the default')}</Badge>}
          {changed && <Badge tone="warn">{t('Not saved yet')}</Badge>}
        </div>
        <p id={described} class="text-xs text-muted-foreground">{item.help} {boundsOf(item)}</p>
        {item.fixed && <p class="text-xs text-muted-foreground">{t('Set this in the configuration file or with an environment variable, then restart the server.')}</p>}
        <code class="block font-mono text-[11px] text-muted-foreground/80">{item.key}</code>
      </div>
      <div class="flex items-start gap-1.5">
        <div class="min-w-0 flex-1">
          {toggle ? (
            <span class="inline-flex h-9 items-center">
              <Switch id={id} hideLabel label={labelOf(item.key)} checked={value === toggle[0]} onChange={(on) => onInput(on ? toggle[0] : toggle[1])} />
            </span>
          ) : item.options ? (
            <select id={id} class={inputClass} aria-describedby={described} value={value} onChange={(e) => onInput(e.currentTarget.value)}>{item.options.map((o) => <option key={o}>{o}</option>)}</select>
          ) : item.type === 'list' ? (
            <textarea id={id} class={cn(inputClass, 'h-auto py-2 font-mono text-xs')} aria-describedby={described} rows={2} value={value} onInput={(e) => onInput(e.currentTarget.value)} />
          ) : (
            <div class="relative">
              <input id={id} class={cn(inputClass, item.type === 'number' && 'num', item.unit && 'pr-12')} aria-describedby={described} type="text" inputMode={item.type === 'number' ? 'numeric' : undefined} value={value} readOnly={item.fixed} onInput={(e) => onInput(e.currentTarget.value)} />
              {item.unit && <span class="pointer-events-none absolute inset-y-0 right-3 grid place-items-center text-xs text-muted-foreground">{item.unit}</span>}
            </div>
          )}
        </div>
        <Button size="sm" variant="ghost" class={cn('mt-0.5 shrink-0', !item.saved && 'invisible')} disabled={busy || !item.saved} onClick={onReset}
          title={t('Back to the default: {value}', { value: item.default || t('(empty)') })}>{t('Reset')}</Button>
      </div>
      {item.warning && <div class="md:col-span-2"><Alert error={item.warning} kind="warning" /></div>}
      {error != null && <div class="md:col-span-2"><Alert error={error} /></div>}
    </div>
  )
}

export function Settings() {
  const app = useApp()
  const [items, setItems] = useState<SettingItem[]>([])
  const [problems, setProblems] = useState<string[]>([])
  const [error, setError] = useState<unknown>(null)
  const [draft, setDraft] = useState<Record<string, string>>({})
  const [errors, setErrors] = useState<Record<string, unknown>>({})
  const [busy, setBusy] = useState(false)
  const [query, setQuery] = useState('')
  const [onlyChanged, setOnlyChanged] = useState(false)
  const [loading, setLoading] = useState(true)
  const load = useCallback(() => {
    setLoading(true)
    setError(null)
    api.settings().then((r) => { setItems(r.settings); setProblems(r.problems ?? []) }).catch(setError).finally(() => setLoading(false))
  }, [])
  useEffect(load, [load])

  const update = (n: SettingItem) => setItems((all) => all.map((x) => (x.key === n.key ? n : x)))
  const valueOf = (i: SettingItem) => draft[i.key] ?? i.value
  const dirty = items.filter((i) => draft[i.key] !== undefined && draft[i.key] !== i.value)
  useLeaveGuard(dirty.length > 0, () => confirmAction({
    title: t('Leave the settings without saving?'),
    body: tn(dirty.length, '{count} change is not saved yet. It is lost when you leave the page.', '{count} changes are not saved yet. They are lost when you leave the page.', { count: dirty.length }),
    action: t('Leave without saving'),
  }))
  const jumpTo = (group: string) => document.getElementById(`group-${group}`)?.scrollIntoView({ block: 'start' })

  const saveAll = async () => {
    setBusy(true)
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
    if (saved) void app.reloadSettings()
    const failedCount = Object.keys(failed).length
    if (failedCount) toast(t('{saved} saved, {failed} not saved. The fields with a message say why.', { saved, failed: failedCount }), { kind: 'error' })
    else toast(tn(saved, '{saved} setting saved.', '{saved} settings saved.', { saved }), { kind: 'ok' })
  }
  const reset = async (i: SettingItem) => {
    setBusy(true)
    try {
      update(await api.resetSetting(i.key))
      void app.reloadSettings()
      setDraft(({ [i.key]: _, ...rest }) => rest)
      setErrors(({ [i.key]: _, ...rest }) => rest)
      toast(t('{name} is back at its default.', { name: labelOf(i.key) }), { kind: 'ok' })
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
  const pending = (list: SettingItem[]) => list.filter((i) => draft[i.key] !== undefined && draft[i.key] !== i.value).length

  return (
    <Page>
      <PageHeader title={t('Settings')}
        description={t('Most changes apply right away. Settings read at start take effect after the server restarts. Values from the environment or a file can be overridden here; Reset returns to the default.')} />
      <div class="space-y-4">
        <Alert error={error} />
        {error != null && items.length === 0 && !loading && <Button onClick={load}>{t('Try again')}</Button>}
        {problems.map((p) => <Alert key={p} error={p} kind="warning" />)}
      </div>
      {loading && items.length === 0 && (
        <div class="space-y-4" role="status" aria-busy="true">
          <span class="sr-only">{t('Loading the settings…')}</span>
          {[0, 1, 2].map((n) => <Skeleton key={n} class="h-40 rounded-xl" />)}
        </div>
      )}
      {items.length > 0 && groups.size > 1 && (
        <div class="sticky top-14 z-10 -mx-4 mb-4 border-b bg-background/95 px-4 py-2 backdrop-blur short:top-0 sm:-mx-6 sm:px-6 lg:hidden">
          <select class={inputClass} aria-label={t('Go to a group of settings')} value="" onChange={(e) => { jumpTo(e.currentTarget.value); e.currentTarget.value = '' }}>
            <option value="">{t('Go to a group of settings…')}</option>
            {[...groups].map(([g, list]) => <option key={g} value={g}>{titleOf(g)} ({list.length})</option>)}
          </select>
        </div>
      )}
      <div class={cn('grid items-start gap-6 lg:grid-cols-[13rem_minmax(0,1fr)]', items.length === 0 && 'hidden')}>
        <nav class="hidden lg:sticky lg:top-4 lg:block" aria-label={t('Groups of settings')}>
          <ul class="space-y-0.5">
            {[...groups].map(([g, list]) => (
              <li key={g}>
                <a class="flex items-center gap-2 rounded-md px-2.5 py-1.5 text-[13px] text-muted-foreground hover:bg-hover hover:text-foreground" href={`#group-${g}`}>
                  <span class="min-w-0 flex-1 truncate">{titleOf(g)}</span>
                  {pending(list) > 0 && <span class="size-1.5 rounded-full bg-warn" aria-label={t('Not saved yet')} />}
                  <Count n={list.length} />
                </a>
              </li>
            ))}
          </ul>
        </nav>
        <div class="min-w-0 space-y-6 pb-24">
          <div class="flex flex-wrap items-center gap-3" role="search">
            <div class="relative min-w-64 flex-1">
              <Icon name="search" class="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" />
              <input type="search" class={cn(inputClass, 'pl-9')} aria-label={t('Find a setting')} value={query} onInput={(e) => setQuery(e.currentTarget.value)} placeholder={t('for example timeout or loss')} />
            </div>
            <Switch label={t('Only changed settings')} checked={onlyChanged} onChange={setOnlyChanged} />
          </div>
          {items.length > 0 && groups.size === 0 && <p class="text-muted-foreground">{t('No setting matches. Change the search or show all settings.')}</p>}
          {[...groups].map(([group, list]) => {
            const live = list.filter((i) => !i.restart)
            const atStart = list.filter((i) => i.restart)
            return (
              <section key={group} id={`group-${group}`} class="scroll-mt-32 overflow-hidden lg:scroll-mt-4 rounded-xl border bg-card shadow-xs" aria-labelledby={`group-${group}-title`}>
                <h2 id={`group-${group}-title`} class="border-b bg-muted/40 px-5 py-3 text-sm font-semibold">{titleOf(group)}</h2>
                <div class="divide-y">{live.map(row)}</div>
                {atStart.length > 0 && (
                  <details class="group border-t" open={Boolean(q) || atStart.some((i) => draft[i.key] !== undefined || errors[i.key])}>
                    <summary class="flex cursor-pointer list-none items-center gap-2 px-5 py-3 text-[13px] font-medium text-muted-foreground hover:text-foreground">
                      <Icon name="right" class="size-3.5 transition-transform group-open:rotate-90" />{t('Read at start: {count}', { count: atStart.length })}
                    </summary>
                    <div class="divide-y border-t">{atStart.map(row)}</div>
                  </details>
                )}
              </section>
            )
          })}
        </div>
      </div>
      {dirty.length > 0 && (
        <div class="fixed inset-x-0 bottom-4 z-30 flex justify-center px-4" role="region" aria-label={t('Unsaved changes')}>
          <div class="flex items-center gap-3 rounded-xl border bg-popover py-2 pl-4 pr-2 shadow-lg">
            <span class="size-2 rounded-full bg-warn" aria-hidden="true" />
            <span role="status" class="text-[13px] font-medium">{tn(dirty.length, '{count} unsaved change', '{count} unsaved changes', { count: dirty.length })}</span>
            <Button size="sm" variant="ghost" onClick={() => { setDraft({}); setErrors({}) }} disabled={busy}>{t('Discard')}</Button>
            <Button size="sm" variant="default" onClick={() => void saveAll()} disabled={busy}>{busy ? t('Saving…') : t('Save changes')}</Button>
          </div>
        </div>
      )}
    </Page>
  )
}
