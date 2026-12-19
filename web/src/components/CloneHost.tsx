import { useState } from 'preact/hooks'
import { api, type Target } from '../api'
import { t } from '../i18n'
import { navigate } from '../router'
import { pathOf, targetPath, useApp } from '../state'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { Field, inputClass } from '../ui/Feedback'
import { Alert } from './Alert'

/** Dialog for a new host made from an existing one: address, name and folder; checks and alert rules come along. */
export function CloneHost({ source, onClose }: { source: Target; onClose: () => void }) {
  const app = useApp()
  const [address, setAddress] = useState('')
  const [name, setName] = useState('')
  const [parent, setParent] = useState(source.parentId)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<unknown>(null)

  const folders = app.targets.filter((x) => x.kind === 'folder')
  const clone = async () => {
    if (!address.trim()) return
    setBusy(true)
    setError(null)
    try {
      const r = await api.cloneTarget(source.id, { address: address.trim(), parentId: parent, ...(name.trim() ? { name: name.trim() } : {}) })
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
    <Dialog title={t('Clone host')} description={t('Checks and alert rules of {name} are copied. Measurements stay with {name}.', { name: source.name })}
      onClose={onClose} onSubmit={() => void clone()}
      footer={<>
        <Button onClick={onClose}>{t('Cancel')}</Button>
        <Button type="submit" variant="default" disabled={busy || !address.trim()}>{busy ? t('Cloning…') : t('Clone host')}</Button>
      </>}>
      <div class="space-y-4">
        <Field label={t('Address, host name or URL')}>
          <input class={inputClass} value={address} onInput={(e) => setAddress(e.currentTarget.value)} placeholder="api.example.com" autofocus required spellcheck={false} />
        </Field>
        <Field label={t('Name')}><input class={inputClass} value={name} onInput={(e) => setName(e.currentTarget.value)} placeholder={address.trim() || source.address} /></Field>
        <Field label={t('Folder')}>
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
