import { useEffect, useState } from 'preact/hooks'
import { api, type Path, type PathGroup, type PathSelection, type Target } from '../api'
import { t } from '../i18n'
import { selectionFrom } from '../selection'
import { useApp } from '../state'
import { Button, cn } from '../ui/Button'
import { Alert } from './Alert'
import { PlacePicker } from './PlacePicker'

/** The paths every check of a host, or of every host in a folder, measures over unless the check chooses its own. */
export function TargetPlaces({ target, empty = null, framed = false }: { target: Target; /** Shown while there is no second path to choose. */ empty?: preact.ComponentChildren; /** Draws its own card, for a page where it stands alone. */ framed?: boolean }) {
  const app = useApp()
  const [choices, setChoices] = useState<{ paths: Path[]; groups: PathGroup[] }>({ paths: [], groups: [] })
  const [value, setValue] = useState<PathSelection | null>(target.selection ?? null)
  const [error, setError] = useState<unknown>(null)
  const [saved, setSaved] = useState(false)
  const [busy, setBusy] = useState(false)
  const [loaded, setLoaded] = useState(false)
  useEffect(() => { api.paths().then(setChoices).catch(() => undefined).finally(() => setLoaded(true)) }, [])
  useEffect(() => { setValue(target.selection ?? null) }, [target.id, target.selection])
  if (choices.paths.length < 2 && choices.groups.length === 0) return loaded ? <>{empty}</> : null

  const save = async () => {
    setError(null)
    setSaved(false)
    if (value && value.paths.length === 0 && value.groups.length === 0) {
      setError(t('Tick at least one place, or the checks here measure nothing.'))
      return
    }
    setBusy(true)
    try {
      await api.patchTarget(target.id, { selection: value })
      await app.reload()
      setSaved(true)
    } catch (e) { setError(e) } finally { setBusy(false) }
  }
  return (
    <section class={cn('max-w-3xl space-y-4', framed ? 'rounded-xl border bg-card p-5' : 'mt-6 border-t pt-5')}>
      <PlacePicker
        value={value}
        onChange={(next) => { setValue(next); setSaved(false) }}
        paths={choices.paths}
        groups={choices.groups}
        legend={target.kind === 'folder' ? t('Where the hosts in this folder are measured from') : t('Where this host is measured from')}
        followLabel={target.parentId ? t('Use the places of the folder above') : t('Use the Server only')}
        inherited={selectionFrom(app.targets, target.parentId)}
      />
      <div class="flex flex-wrap items-center gap-3">
        <Button variant="default" disabled={busy} onClick={() => void save()}>{t('Save places')}</Button>
        {saved && <span class="text-xs text-ok" role="status">{t('Saved. Checks with their own places keep them.')}</span>}
      </div>
      <Alert error={error} />
    </section>
  )
}
