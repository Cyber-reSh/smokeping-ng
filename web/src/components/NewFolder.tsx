import { useEffect, useRef, useState } from 'preact/hooks'
import { api } from '../api'
import { t } from '../i18n'
import { navigate } from '../router'
import { pathOf, useApp } from '../state'
import { Alert } from './Alert'

/** The dialog for a new folder: its name and the folder it goes into, the top level or any folder. */
export function NewFolder({ parentId, onClose }: { parentId: number; onClose: () => void }) {
  const app = useApp()
  const dialog = useRef<HTMLDialogElement>(null)
  const [name, setName] = useState('')
  const [parent, setParent] = useState(parentId)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<unknown>(null)
  useEffect(() => {
    const d = dialog.current
    if (d && !d.open) d.showModal()
  }, [])
  const folders = app.targets.filter((x) => x.kind === 'folder')
  const save = async (e: Event) => {
    e.preventDefault()
    const clean = name.trim()
    if (!clean) return setError(t('Enter a name for the folder.'))
    setBusy(true)
    setError(null)
    try {
      const r = await api.createTarget({ kind: 'folder', name: clean, parentId: parent })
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
    <dialog ref={dialog} class="dialog" onClose={onClose} aria-labelledby="new-folder-title">
      <form onSubmit={save} class="stack" noValidate>
        <h2 id="new-folder-title">{t('New folder')}</h2>
        <label>{t('Name')}<input value={name} onInput={(e) => setName(e.currentTarget.value)} placeholder={t('for example Customers')} autofocus /></label>
        <label>
          {t('Inside')}
          <select value={parent} onChange={(e) => setParent(Number(e.currentTarget.value))}>
            <option value={0}>{t('Top level')}</option>
            {folders.map((f) => <option key={f.id} value={f.id}>{pathOf(app.targets, f.id)}</option>)}
          </select>
        </label>
        <p class="muted small">{t('Drag items in the list on the left to change their order or put them into a folder.')}</p>
        <Alert error={error} />
        <div class="dialog-actions">
          <button type="button" onClick={onClose}>{t('Cancel')}</button>
          <button type="submit" class="primary" disabled={busy}>{busy ? t('Saving…') : t('Create folder')}</button>
        </div>
      </form>
    </dialog>
  )
}
