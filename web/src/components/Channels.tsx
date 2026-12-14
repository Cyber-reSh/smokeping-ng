import { useCallback, useEffect, useState } from 'preact/hooks'
import { api, type Channel, type TestResult } from '../api'
import { CHANNEL_EXAMPLES } from '../defaults'
import { t } from '../i18n'
import { Alert } from './Alert'

interface Draft {
  id?: number
  name: string
  url: string
  sendEnded: boolean
}

const when = (iso: string) => new Date(iso).toLocaleString()

function Status({ c }: { c: Channel }) {
  if (c.lastOk === null || !c.lastAt) return <span class="muted">{t('Not used yet')}</span>
  if (c.lastOk) return <span>{t('Delivered {time}', { time: when(c.lastAt) })}</span>
  return <span class="bad-text">{t('Failed {time}: {reason}', { time: when(c.lastAt), reason: c.lastError })}</span>
}

function TestNote({ r }: { r: TestResult }) {
  return <div role="status" class={r.ok ? '' : 'bad-text'}>{r.message} {r.hint}</div>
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

  return (
    <form class="rule-form" onSubmit={submit} aria-label={editing ? t('Edit channel') : t('Add channel')}>
      <h2>{editing ? t('Edit channel') : t('Add channel')}</h2>
      <label for="channel-name">{t('Name (optional)')}</label>
      <input id="channel-name" type="text" value={d.name} onInput={(e) => set({ name: e.currentTarget.value })} />
      <label for="channel-url">{t('Address of the service')}</label>
      <input id="channel-url" type="text" autocomplete="off" spellcheck={false} value={d.url} onInput={(e) => set({ url: e.currentTarget.value })}
        placeholder={editing ? t('Leave empty to keep the saved address') : 'ntfy://ntfy.sh/MY-TOPIC'} />
      <p class="muted small">{t('The address contains tokens and passwords. It is stored encrypted and never shown again.')}</p>
      <details>
        <summary>{t('Examples')}</summary>
        <ul class="examples">
          {CHANNEL_EXAMPLES.map((x) => (
            <li key={x.id}><strong>{x.label}</strong> <button type="button" class="link" onClick={() => set({ url: x.url })}><code>{x.url}</code></button></li>
          ))}
        </ul>
        <p class="muted small">{t('Many more services are supported. Their address formats are listed in the documentation of Shoutrrr.')}</p>
      </details>
      <label class="check"><input type="checkbox" checked={d.sendEnded} onChange={(e) => set({ sendEnded: e.currentTarget.checked })} /> {t('Also send a message when an alarm ends')}</label>
      <Alert error={error} />
      {result && (
        <div class={`alert ${result.ok ? 'alert-info' : 'alert-error'}`} role={result.ok ? 'status' : 'alert'}>
          <strong>{result.message}</strong>{result.hint && <span> {result.hint}</span>}
        </div>
      )}
      <div class="dialog-actions">
        <button type="button" onClick={onCancel}>{t('Cancel')}</button>
        <button type="button" onClick={test} disabled={busy || (!editing && !d.url.trim())}>{t('Send test message')}</button>
        <button type="submit" class="primary" disabled={busy}>{t('Save channel')}</button>
      </div>
    </form>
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

  return (
    <section aria-labelledby="notify-title">
      <h2 id="notify-title">{t('Notifications')}</h2>
      <p class="muted">{t('Every alarm that starts or ends goes to each channel that is turned on, for example as a message to your phone or as an email.')}</p>
      <Alert error={error} />
      {loaded && channels.length === 0 && !form && (
        <div class="empty">
          <h3>{t('No channel yet')}</h3>
          <p>{t('Alarms show up in this interface only. Add a channel to get them as a message.')}</p>
        </div>
      )}
      {channels.length > 0 && (
        <table class="data rules">
          <thead><tr><th>{t('Name')}</th><th>{t('Service')}</th><th>{t('Last message')}</th><th><span class="sr-only">{t('Actions')}</span></th></tr></thead>
          <tbody>
            {channels.map((c) => (
              <tr key={c.id} class={c.enabled ? '' : 'off'}>
                <td>{c.name}{!c.enabled && <span class="muted small"> ({t('off')})</span>}</td>
                <td>{c.scheme}</td>
                <td class="sentence">
                  <Status c={c} />
                  {tests[c.id] && <TestNote r={tests[c.id] as TestResult} />}
                </td>
                <td class="row-actions">
                  <button type="button" onClick={() => test(c)}>{t('Send test message')}</button>
                  <button type="button" onClick={() => setForm({ id: c.id, name: c.name, url: '', sendEnded: c.sendEnded })}>{t('Edit')}</button>
                  <button type="button" onClick={() => run(() => api.patchChannel(c.id, { enabled: !c.enabled }))}>{c.enabled ? t('Turn off') : t('Turn on')}</button>
                  <button type="button" class="danger" onClick={() => { if (confirm(t('Delete the channel "{name}"?', { name: c.name }))) void run(() => api.deleteChannel(c.id)) }}>{t('Delete')}</button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {form ? (
        <ChannelForm draft={form} onCancel={() => setForm(null)} onSaved={() => { setForm(null); void load() }} />
      ) : (
        <p><button type="button" class="primary" onClick={() => setForm({ name: '', url: '', sendEnded: true })}>{t('Add channel')}</button></p>
      )}
    </section>
  )
}
