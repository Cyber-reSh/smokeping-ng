import { useEffect, useState } from 'preact/hooks'
import { api, type SettingItem } from '../api'
import { Alert } from '../components/Alert'
import { t } from '../i18n'

function Row({ item, onChanged }: { item: SettingItem; onChanged: (i: SettingItem) => void }) {
  const [value, setValue] = useState(item.value)
  const [error, setError] = useState<unknown>(null)
  const [busy, setBusy] = useState(false)
  useEffect(() => setValue(item.value), [item.value])
  const run = async (fn: () => Promise<SettingItem>) => {
    setBusy(true)
    setError(null)
    try { onChanged(await fn()) } catch (e) { setError(e) } finally { setBusy(false) }
  }
  const bounds = item.min !== undefined || item.max !== undefined
    ? t('Allowed: {min} to {max}', { min: item.min ?? '…', max: item.max ?? '…' }) + (item.unit ? ` ${item.unit}` : '')
    : item.unit ? t('Unit: {unit}', { unit: item.unit }) : ''
  const id = `s-${item.key}`
  return (
    <div class="setting">
      <label for={id}><code>{item.key}</code></label>
      <p class="muted small">{item.help} {bounds}{item.restart ? ' ' + t('A change takes effect after the server restarts.') : ''}</p>
      <div class="setting-input">
        {item.options ? (
          <select id={id} value={value} onChange={(e) => setValue(e.currentTarget.value)}>{item.options.map((o) => <option key={o}>{o}</option>)}</select>
        ) : item.type === 'list' ? (
          <textarea id={id} rows={2} value={value} onInput={(e) => setValue(e.currentTarget.value)} />
        ) : (
          <input id={id} type="text" inputMode={item.type === 'number' ? 'numeric' : undefined} value={value} onInput={(e) => setValue(e.currentTarget.value)} />
        )}
        <button type="button" class="primary" disabled={busy || value === item.value} onClick={() => run(() => api.putSetting(item.key, value))}>{t('Save')}</button>
        <button type="button" disabled={busy || !item.saved} onClick={() => run(() => api.resetSetting(item.key))} title={t('Back to the default: {value}', { value: item.default || t('(empty)') })}>{t('Reset')}</button>
      </div>
      <Alert error={error} />
    </div>
  )
}

export function Settings() {
  const [items, setItems] = useState<SettingItem[]>([])
  const [problems, setProblems] = useState<string[]>([])
  const [error, setError] = useState<unknown>(null)
  useEffect(() => {
    api.settings().then((r) => { setItems(r.settings); setProblems(r.problems ?? []) }).catch(setError)
  }, [])
  const groups = new Map<string, SettingItem[]>()
  for (const i of items) groups.set(i.key.split('.')[0] ?? '', [...(groups.get(i.key.split('.')[0] ?? '') ?? []), i])
  return (
    <section class="page">
      <header class="page-head"><div><h1>{t('Settings')}</h1><p class="muted">{t('Most changes apply right away; settings marked with a restart note are read when the server starts. Values set through the environment or a file can be overridden here; Reset returns to the default.')}</p></div></header>
      <Alert error={error} />
      {problems.map((p) => <Alert key={p} error={p} kind="warning" />)}
      {[...groups].map(([group, list]) => (
        <fieldset key={group} class="group">
          <legend>{group}</legend>
          {list.map((i) => <Row key={i.key} item={i} onChanged={(n) => setItems((all) => all.map((x) => (x.key === n.key ? n : x)))} />)}
        </fieldset>
      ))}
    </section>
  )
}
