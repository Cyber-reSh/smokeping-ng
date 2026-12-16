import { useEffect, useRef, useState } from 'preact/hooks'
import { api, type Target } from '../api'
import { t } from '../i18n'
import { navigate } from '../router'
import { pathOf, useApp } from '../state'
import { Alert } from './Alert'

/** Dialog for a new host made from an existing one: address, name and folder; checks and alert rules come along. */
export function CloneHost({ source, onClose }: { source: Target; onClose: () => void }) {
  const app = useApp()
  const dialog = useRef<HTMLDialogElement>(null)
  const [address, setAddress] = useState('')
  const [name, setName] = useState('')
  const [parent, setParent] = useState(source.parentId)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<unknown>(null)

  useEffect(() => {
    const d = dialog.current
    if (d && !d.open) d.showModal()
  }, [])

  const folders = app.targets.filter((x) => x.kind === 'folder')
  const clone = async (e: Event) => {
    e.preventDefault()
    if (!address.trim()) return
    setBusy(true)
    setError(null)
    try {
      const r = await api.cloneTarget(source.id, { address: address.trim(), parentId: parent, ...(name.trim() ? { name: name.trim() } : {}) })
      await app.reload()
      onClose()
      navigate(`/targets/${r.target.id}`)
    } catch (err) {
      setError(err)
    } finally {
      setBusy(false)
    }
  }

  return (
    <dialog ref={dialog} class="dialog" onClose={onClose} aria-labelledby="clone-title">
      <form onSubmit={clone} class="stack">
        <h2 id="clone-title">{t('Clone host')}</h2>
        <p class="muted small">{t('Checks and alert rules of {name} are copied. Measurements stay with {name}.', { name: source.name })}</p>
        <label>
          {t('Address, host name or URL')}
          <input value={address} onInput={(e) => setAddress(e.currentTarget.value)} placeholder="api.example.com" autofocus required spellcheck={false} />
        </label>
        <label>{t('Name')}<input value={name} onInput={(e) => setName(e.currentTarget.value)} placeholder={address.trim() || source.address} /></label>
        <label>
          {t('Folder')}
          <select value={parent} onChange={(e) => setParent(Number(e.currentTarget.value))}>
            <option value={0}>{t('Top level')}</option>
            {folders.map((f) => <option key={f.id} value={f.id}>{pathOf(app.targets, f.id)}</option>)}
          </select>
        </label>
        <Alert error={error} />
        <div class="dialog-actions">
          <button type="button" onClick={() => dialog.current?.close()}>{t('Cancel')}</button>
          <button type="submit" class="primary" disabled={busy || !address.trim()}>{busy ? t('Cloning…') : t('Clone host')}</button>
        </div>
      </form>
    </dialog>
  )
}
