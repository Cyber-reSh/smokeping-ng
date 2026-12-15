import { useEffect, useRef, useState } from 'preact/hooks'
import { api, type CheckProposal, type Suggestion } from '../api'
import { Alert } from './Alert'
import { navigate } from '../router'
import { pathOf, useApp } from '../state'
import { t } from '../i18n'

/** Dialog for adding an endpoint: paste an address, see what the server finds, confirm. */
export function AddEndpoint({ parentId, onClose }: { parentId: number; onClose: () => void }) {
  const app = useApp()
  const dialog = useRef<HTMLDialogElement>(null)
  const [input, setInput] = useState('')
  const [found, setFound] = useState<Suggestion | null>(null)
  const [detectError, setDetectError] = useState<unknown>(null)
  const [name, setName] = useState('')
  const [parent, setParent] = useState(parentId)
  const [step, setStep] = useState('')
  // the proposals the person has switched off, by position in the list of the server
  const [off, setOff] = useState<Set<number>>(new Set())
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<unknown>(null)

  useEffect(() => {
    const d = dialog.current
    if (d && !d.open) d.showModal()
  }, [])

  const check = async (e?: Event) => {
    e?.preventDefault()
    if (!input.trim()) return
    setBusy(true)
    setFound(null)
    setDetectError(null)
    try {
      const s = await api.detect(input)
      setFound(s)
      setOff(new Set())
      setName((n) => n || s.name)
    } catch (err) {
      setDetectError(err)
    } finally {
      setBusy(false)
    }
  }

  const add = async () => {
    setBusy(true)
    setError(null)
    try {
      const stepSeconds = step.trim() ? Number(step) : undefined
      const r = await api.createTarget({
        parentId: parent, kind: 'host', name: name.trim() || undefined, address: input,
        checks: chosen.map((c) => ({ kind: c.kind, stepSeconds: stepSeconds ?? c.stepSeconds, ...(c.settings ? { settings: c.settings } : {}) })),
      })
      await app.reload()
      onClose()
      navigate(`/targets/${r.target.id}`)
    } catch (err) {
      setError(err)
    } finally {
      setBusy(false)
    }
  }

  const proposals: CheckProposal[] = found?.checks.length ? found.checks : [{ kind: 'icmp', label: t('Ping') }]
  const chosen = proposals.filter((_, i) => !off.has(i))
  const tick = (i: number) => setOff((cur) => { const next = new Set(cur); if (next.has(i)) next.delete(i); else next.add(i); return next })
  const folders = app.targets.filter((x) => x.kind === 'folder')
  return (
    <dialog ref={dialog} class="dialog" onClose={onClose} aria-labelledby="add-title">
      <form method="dialog" onSubmit={check}>
        <h2 id="add-title">{t('Add endpoint')}</h2>
        <label>
          {t('Address, host name or URL')}
          <input value={input} onInput={(e) => { setInput(e.currentTarget.value); setFound(null); setDetectError(null) }} placeholder="api.example.com" autofocus required spellcheck={false} />
        </label>
        <p class="muted small">{t('Paste a host name, an IP address or a full URL. Smokeping-ng extracts the host and tests it.')}</p>
        {!found && <button class="primary" disabled={busy || !input.trim()}>{busy ? t('Checking…') : t('Check address')}</button>}
      </form>

      {detectError != null && (
        <div class="stack">
          <Alert error={detectError} />
          <p class="muted small">{t('You can add the endpoint anyway. It is measured as soon as the name resolves, and the graph shows the gap until then.')}</p>
        </div>
      )}

      {found && (
        <div class="stack">
          <div class={`found ${found.reachable ? 'found-ok' : 'found-warn'}`}>
            <strong>{found.reachable ? t('Reachable') : t('Resolved, but does not answer pings')}</strong>
            <span>{found.host} → {found.addresses.join(', ')}</span>
            {found.notes.map((n) => <span key={n} class="muted small">{n}</span>)}
          </div>
          <fieldset class="proposals">
            <legend>{t('Checks to measure')}</legend>
            {proposals.map((c, i) => (
              <label key={`${c.kind}-${c.label ?? i}`} class="tick">
                <input type="checkbox" checked={!off.has(i)} onChange={() => tick(i)} /> {c.label || c.kind}
              </label>
            ))}
            {chosen.length === 0 && <span class="muted small">{t('Tick at least one check to measure.')}</span>}
          </fieldset>
        </div>
      )}

      {(found || detectError != null) && (
        <div class="stack">
          <label>{t('Name')}<input value={name} onInput={(e) => setName(e.currentTarget.value)} placeholder={found?.name ?? input} /></label>
          <label>
            {t('Folder')}
            <select value={parent} onChange={(e) => setParent(Number(e.currentTarget.value))}>
              <option value={0}>{t('Top level')}</option>
              {folders.map((f) => <option key={f.id} value={f.id}>{pathOf(app.targets, f.id)}</option>)}
            </select>
          </label>
          <details>
            <summary>{t('Advanced')}</summary>
            <label>{t('Measuring interval in seconds (empty uses the server setting)')}<input type="number" min={5} value={step} onInput={(e) => setStep(e.currentTarget.value)} /></label>
          </details>
          <Alert error={error} />
        </div>
      )}

      <div class="dialog-actions">
        <button type="button" onClick={() => dialog.current?.close()}>{t('Cancel')}</button>
        {(found || detectError != null) && <button type="button" class="primary" disabled={busy || chosen.length === 0} onClick={add}>{busy ? t('Adding…') : t('Add endpoint')}</button>}
      </div>
    </dialog>
  )
}
