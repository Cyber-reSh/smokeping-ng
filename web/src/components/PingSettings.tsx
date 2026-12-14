import { useEffect, useRef, useState } from 'preact/hooks'
import { api, type Check, type CheckSettings, type SettingItem } from '../api'
import { t } from '../i18n'
import { useApp } from '../state'
import { Alert } from './Alert'

const VERSIONS: Array<{ id: string; label: string }> = [
  { id: '', label: 'Follow the setting' },
  { id: 'auto', label: 'Automatic' },
  { id: '4', label: 'IPv4 only' },
  { id: '6', label: 'IPv6 only' },
]

/** The value a global setting currently has, for the hints under the fields. */
function current(items: SettingItem[], key: string): string {
  return items.find((i) => i.key === key)?.value ?? ''
}

/** Own ping settings of one check: how many pings, how big, which IP version, from which address. */
export function PingSettings({ check }: { check: Check }) {
  const app = useApp()
  const own = check.settings ?? {}
  const [count, setCount] = useState(own.count ? String(own.count) : '')
  const [size, setSize] = useState(own.packetSize ? String(own.packetSize) : '')
  const [version, setVersion] = useState<string>(own.ipVersion ?? '')
  const [source, setSource] = useState(own.sourceAddress ?? '')
  const [step, setStep] = useState(check.stepSeconds ? String(check.stepSeconds) : '')
  const [globals, setGlobals] = useState<SettingItem[]>([])
  const [error, setError] = useState<unknown>(null)
  const [saved, setSaved] = useState(false)
  const [busy, setBusy] = useState(false)

  // When the check changes (another host, or the saved values came back from the server) the fields show
  // what the check has of its own. Typing alone does not change the check, so input is never overwritten.
  const key = `${check.id}|${check.stepSeconds}|${JSON.stringify(own)}`
  const shown = useRef(key)
  useEffect(() => {
    if (shown.current === key) return
    shown.current = key
    setCount(own.count ? String(own.count) : '')
    setSize(own.packetSize ? String(own.packetSize) : '')
    setVersion(own.ipVersion ?? '')
    setSource(own.sourceAddress ?? '')
    setStep(check.stepSeconds ? String(check.stepSeconds) : '')
  }, [key])
  useEffect(() => {
    api.settings().then((r) => setGlobals(r.settings)).catch(() => setGlobals([]))
  }, [])

  const hint = (key: string, unit = '') => {
    const v = current(globals, key)
    return v === '' ? t('empty: let the system choose') : t('empty: {value}{unit}', { value: v, unit })
  }

  const save = async (e: Event) => {
    e.preventDefault()
    setBusy(true)
    setSaved(false)
    setError(null)
    const settings: CheckSettings = {}
    if (count.trim()) settings.count = Number(count)
    if (size.trim()) settings.packetSize = Number(size)
    if (version) settings.ipVersion = version as CheckSettings['ipVersion']
    if (source.trim()) settings.sourceAddress = source.trim()
    if ((count.trim() && !Number.isFinite(Number(count))) || (size.trim() && !Number.isFinite(Number(size))) || (step.trim() && !Number.isFinite(Number(step)))) {
      setError(t('Counts, sizes and steps are whole numbers. Enter digits only, or leave the field empty to follow the setting.'))
      setBusy(false)
      return
    }
    try {
      await api.patchCheck(check.id, { stepSeconds: step.trim() ? Number(step) : 0, settings })
      await app.reload()
      setSaved(true)
    } catch (err) {
      setError(err)
    } finally {
      setBusy(false)
    }
  }

  const clear = async () => {
    setBusy(true)
    setSaved(false)
    setError(null)
    try {
      await api.patchCheck(check.id, { stepSeconds: 0, settings: {} })
      await app.reload()
      setSaved(true)
    } catch (err) {
      setError(err)
    } finally {
      setBusy(false)
    }
  }

  const customized = check.stepSeconds > 0 || Object.keys(own).length > 0
  const edited = () => setSaved(false)
  return (
    <details class="ping-settings" open={customized || undefined}>
      <summary>{t('Ping settings')}{customized ? ` · ${t('customized')}` : ''}</summary>
      <form onSubmit={save} noValidate>
        <p class="muted small">{t('Leave a field empty to follow the global setting named under it. Changes apply from the next round.')}</p>
        <div class="ping-grid">
          <label>{t('Step in seconds')}
            <input type="number" inputMode="numeric" value={step} min={5} onInput={(e) => { setStep((e.currentTarget as HTMLInputElement).value); edited() }} />
            <span class="muted small">{hint('check.step_seconds', ' s')}</span>
          </label>
          <label>{t('Pings per round')}
            <input type="number" inputMode="numeric" value={count} min={3} max={100} onInput={(e) => { setCount((e.currentTarget as HTMLInputElement).value); edited() }} />
            <span class="muted small">{hint('probe.icmp.count')}</span>
          </label>
          <label>{t('Packet size in bytes')}
            <input type="number" inputMode="numeric" value={size} min={16} max={1400} onInput={(e) => { setSize((e.currentTarget as HTMLInputElement).value); edited() }} />
            <span class="muted small">{hint('probe.icmp.packet_size')}</span>
          </label>
          <label>{t('IP version')}
            <select value={version} onChange={(e) => { setVersion((e.currentTarget as HTMLSelectElement).value); edited() }}>
              {VERSIONS.map((v) => <option key={v.id} value={v.id}>{t(v.label)}</option>)}
            </select>
            <span class="muted small">{hint('probe.icmp.ip_version')}</span>
          </label>
          <label>{t('Source address')}
            <input type="text" value={source} spellcheck={false} placeholder="192.0.2.10" onInput={(e) => { setSource((e.currentTarget as HTMLInputElement).value); edited() }} />
            <span class="muted small">{hint('probe.icmp.source_address')}</span>
          </label>
        </div>
        <div class="actions">
          <button type="submit" class="primary" disabled={busy}>{t('Save ping settings')}</button>
          <button type="button" disabled={busy || !customized} onClick={clear}>{t('Follow the global settings')}</button>
        </div>
        {saved && <p class="muted" role="status">{t('Saved. The next round measures with these settings.')}</p>}
        <Alert error={error} />
      </form>
    </details>
  )
}
