import { useCallback, useEffect, useState } from 'preact/hooks'
import { api, type Channel, type TestResult } from '../api'
import { CHANNEL_EXAMPLES } from '../defaults'
import { t, tn } from '../i18n'
import { Alert } from './Alert'
import { Icon } from './Icon'
import { Button, cn } from '../ui/Button'
import { Empty, Switch } from '../ui/Controls'
import { Dialog } from '../ui/Dialog'
import { confirmAction, inputClass } from '../ui/Feedback'
import { Menu } from '../ui/Menu'
import { SectionTitle } from '../ui/Page'

interface Draft {
  id?: number
  name: string
  url: string
  sendEnded: boolean
}

const when = (iso: string) => new Date(iso).toLocaleString()

function Status({ c }: { c: Channel }) {
  if (c.lastOk === null || !c.lastAt) return <span class="text-muted-foreground">{t('Not used yet')}</span>
  if (c.lastOk) return <span class="text-ok">{t('Delivered {time}', { time: when(c.lastAt) })}</span>
  return <span class="text-bad">{t('Failed {time}: {reason}', { time: when(c.lastAt), reason: c.lastError })}</span>
}

function TestNote({ r }: { r: TestResult }) {
  return <div role="status" class={cn('mt-1 text-xs', r.ok ? 'text-ok' : 'text-bad')}>{r.message} {r.hint}</div>
}

function ChannelForm({ draft, onCancel, onSaved }: { draft: Draft; onCancel: () => void; onSaved: () => void }) {
  const [d, setD] = useState(draft)
  const [error, setError] = useState<unknown>(null)
  const [result, setResult] = useState<TestResult | null>(null)
  const [busy, setBusy] = useState(false)
  const editing = d.id !== undefined
  const set = (patch: Partial<Draft>) => { setD((cur) => ({ ...cur, ...patch })); setResult(null) }

  const submit = async (e: Event) => {
    e.preventDefault()
    setBusy(true)
    setError(null)
    try {
      const body = { name: d.name.trim(), sendEnded: d.sendEnded, ...(d.url.trim() ? { url: d.url.trim() } : {}) }
      if (editing) await api.patchChannel(d.id as number, body)
      else await api.createChannel(body)
      onSaved()
    } catch (err) {
      setError(err)
    } finally {
      setBusy(false)
    }
  }
  const test = async () => {
    setBusy(true)
    setError(null)
    setResult(null)
    try {
      setResult(await api.testChannel({ ...(editing ? { id: d.id } : {}), ...(d.url.trim() ? { url: d.url.trim() } : {}) }))
    } catch (err) {
      setError(err)
    } finally {
      setBusy(false)
    }
  }

  const title = editing ? t('Edit channel') : t('Add channel')
  return (
    <Dialog wide title={title} onClose={onCancel}>
      <form class="space-y-5" onSubmit={submit} aria-label={title} noValidate>
        <div class="grid gap-1.5 text-sm font-medium">
          <label for="channel-name">{t('Name (optional)')}</label>
          <input id="channel-name" class={inputClass} type="text" value={d.name} onInput={(e) => set({ name: e.currentTarget.value })} />
        </div>
        <div class="grid gap-1.5 text-sm font-medium">
          <label for="channel-url">{t('Address of the service')}</label>
          <input id="channel-url" class={cn(inputClass, 'font-mono text-xs')} type="text" autocomplete="off" spellcheck={false} value={d.url} onInput={(e) => set({ url: e.currentTarget.value })}
            placeholder={editing ? t('Leave empty to keep the saved address') : 'ntfy://ntfy.sh/MY-TOPIC'} aria-describedby="channel-url-note" />
          <span id="channel-url-note" class="text-xs font-normal text-muted-foreground">{t('The address contains tokens and passwords. It is stored encrypted and never shown again.')}</span>
        </div>
        <details class="group rounded-lg border">
          <summary class="flex cursor-pointer list-none items-center gap-2 px-3 py-2 text-sm font-medium"><Icon name="right" class="size-3.5 transition-transform group-open:rotate-90" />{t('Examples')}</summary>
          <div class="space-y-2 border-t p-3">
            <ul class="space-y-1">
              {CHANNEL_EXAMPLES.map((x) => (
                <li key={x.id} class="flex items-center gap-2 text-[13px]">
                  <span class="w-24 shrink-0 font-medium">{x.label}</span>
                  <button type="button" class="min-w-0 truncate rounded px-1.5 py-0.5 text-left font-mono text-xs hover:bg-hover" onClick={() => set({ url: x.url })}><code>{x.url}</code></button>
                </li>
              ))}
            </ul>
            <p class="text-xs text-muted-foreground">{t('Many more services are supported. Their address formats are listed in the documentation of Shoutrrr.')}</p>
          </div>
        </details>
        <label class="flex items-center gap-2.5 text-sm"><input type="checkbox" class="size-4 accent-[var(--brand)]" checked={d.sendEnded} onChange={(e) => set({ sendEnded: e.currentTarget.checked })} /> {t('Also send a message when an alarm ends')}</label>
        <Alert error={error} />
        {result && (
          <div class={cn('rounded-lg border px-3 py-2 text-[13px]', result.ok ? 'border-ok/25 bg-ok-soft' : 'border-bad/25 bg-bad-soft text-bad')} role={result.ok ? 'status' : 'alert'}>
            <strong class="font-medium">{result.message}</strong>{result.hint && <span> {result.hint}</span>}
          </div>
        )}
        <div class="sticky -bottom-4 -mx-5 flex flex-wrap justify-end gap-2 border-t bg-card px-5 py-3">
          <Button onClick={onCancel}>{t('Cancel')}</Button>
          <Button onClick={() => void test()} disabled={busy || (!editing && !d.url.trim())}>{t('Send test message')}</Button>
          <Button type="submit" variant="default" disabled={busy}>{t('Save channel')}</Button>
        </div>
      </form>
    </Dialog>
  )
}

/** The channels that carry alarms to people, with a test message for each. */
export function Channels() {
  const [channels, setChannels] = useState<Channel[]>([])
  const [form, setForm] = useState<Draft | null>(null)
  const [error, setError] = useState<unknown>(null)
  const [loaded, setLoaded] = useState(false)
  const [tests, setTests] = useState<Record<number, TestResult>>({})

  const load = useCallback(async () => {
    try {
      setChannels((await api.channels()).channels)
      setError(null)
    } catch (e) {
      setError(e)
    } finally {
      setLoaded(true)
    }
  }, [])
  useEffect(() => { void load() }, [load])

  const run = async (fn: () => Promise<unknown>) => {
    try { await fn(); setError(null); void load() } catch (e) { setError(e) }
  }
  const test = async (c: Channel) => {
    try {
      const r = await api.testChannel({ id: c.id })
      setTests((cur) => ({ ...cur, [c.id]: r }))
      void load()
    } catch (e) {
      setError(e)
    }
  }

  const remove = async (c: Channel) => {
    const ok = await confirmAction({ title: t('Delete the channel "{name}"?', { name: c.name }), body: t('Alarms no longer reach this service. This cannot be undone.'), action: t('Delete channel'), danger: true })
    if (ok) void run(() => api.deleteChannel(c.id))
  }
  const th = 'px-4 py-2 text-left font-medium'
  return (
    <section aria-labelledby="notify-title">
      <SectionTitle id="notify-title" actions={<Button size="sm" onClick={() => setForm({ name: '', url: '', sendEnded: true })}><Icon name="plus" />{t('Add channel')}</Button>}>{t('Notifications')}</SectionTitle>
      <p class="mb-3 text-muted-foreground">{t('Every alarm that starts or ends goes to each channel that is turned on, for example as a message to your phone or as an email.')}</p>
      <Alert error={error} />
      {loaded && channels.length === 0 && (
        <Empty title={t('No channel yet')} body={t('Alarms show up in this interface only. Add a channel to get them as a message.')} />
      )}
      {channels.length > 0 && (
        <div class="relative overflow-x-auto rounded-xl border bg-card shadow-xs">
          <table class="w-full text-[13px]">
            <thead class="bg-muted/60 text-xs text-muted-foreground">
              <tr><th class="w-14 px-4 py-2 text-left font-medium">{t('On')}</th><th class={th}>{t('Channel')}</th><th class="w-28"><span class="sr-only">{t('Actions')}</span></th></tr>
            </thead>
            <tbody>
              {channels.map((c) => (
                <tr key={c.id} class={cn('border-t align-top', !c.enabled && 'text-muted-foreground')}>
                  <td class="px-4 py-3"><Switch hideLabel label={t('Active: {name}', { name: c.name })} checked={c.enabled} onChange={() => run(() => api.patchChannel(c.id, { enabled: !c.enabled }))} /></td>
                  <td class="px-4 py-3">
                    <p class="flex flex-wrap items-center gap-x-2">
                      <span class="font-medium text-foreground">{c.name}</span>{!c.enabled && <span>({t('off')})</span>}
                      <code class="rounded bg-muted px-1.5 py-0.5 font-mono text-xs">{c.scheme}</code>
                    </p>
                    <p class="mt-1 text-xs"><Status c={c} /></p>
                    {(c.waiting ?? 0) > 0 && (
                      <p class="mt-1 flex items-center gap-1.5 text-xs text-warn" role="status">
                        <Icon name="clock" class="size-3.5 shrink-0" />
                        {tn(c.waiting ?? 0, '{n} message waits and is tried again.', '{n} messages wait and are tried again.', { n: c.waiting ?? 0 })}
                      </p>
                    )}
                    {tests[c.id] && <TestNote r={tests[c.id] as TestResult} />}
                  </td>
                  <td class="px-3 py-2">
                    <div class="flex justify-end gap-1">
                      <Button size="sm" onClick={() => setForm({ id: c.id, name: c.name, url: '', sendEnded: c.sendEnded })}>{t('Edit')}</Button>
                      <Menu label={t('More actions for {name}', { name: c.name })} items={[
                        { label: t('Send test message'), onSelect: () => void test(c) },
                        { label: t('Delete'), danger: true, onSelect: () => void remove(c) },
                      ]} />
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {form && <ChannelForm draft={form} onCancel={() => setForm(null)} onSaved={() => { setForm(null); void load() }} />}
    </section>
  )
}
