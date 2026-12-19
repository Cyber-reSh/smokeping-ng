import { useState } from 'preact/hooks'
import { api } from '../api'
import { t } from '../i18n'
import { navigate } from '../router'
import { pathOf, targetPath, useApp } from '../state'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { Field, inputClass } from '../ui/Feedback'
import { Alert } from './Alert'

/** The dialog for a new folder: its name and the folder it goes into, the top level or any folder. */
export function NewFolder({ parentId, onClose }: { parentId: number; onClose: () => void }) {
  const app = useApp()
  const [name, setName] = useState('')
  const [parent, setParent] = useState(parentId)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<unknown>(null)
  const folders = app.targets.filter((x) => x.kind === 'folder')
  const save = async () => {
    const clean = name.trim()
    if (!clean) return setError(t('Enter a name for the folder.'))
    setBusy(true)
    setError(null)
    try {
      const r = await api.createTarget({ kind: 'folder', name: clean, parentId: parent })
      await app.reload()
      onClose()
      navigate(targetPath(r.target))
    } catch (err) {
      setError(err)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Dialog title={t('New folder')} onClose={onClose} onSubmit={() => void save()}
      footer={<>
        <Button onClick={onClose}>{t('Cancel')}</Button>
        <Button type="submit" variant="default" disabled={busy}>{busy ? t('Saving…') : t('Create folder')}</Button>
      </>}>
      <div class="space-y-4">
        <Field label={t('Name')}><input class={inputClass} value={name} onInput={(e) => setName(e.currentTarget.value)} placeholder={t('for example Customers')} autofocus /></Field>
        <Field label={t('Inside')} help={t('Drag items in the list on the left to change their order or put them into a folder.')}>
          <select class={inputClass} value={parent} onChange={(e) => setParent(Number(e.currentTarget.value))}>
            <option value={0}>{t('Top level')}</option>
            {folders.map((f) => <option key={f.id} value={f.id}>{pathOf(app.targets, f.id)}</option>)}
          </select>
        </Field>
        <Alert error={error} />
      </div>
    </Dialog>
  )
}
