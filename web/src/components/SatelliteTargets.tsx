import { useState } from 'preact/hooks'
import { api, type Path, type PathGroup, type PathSelection, type Target } from '../api'
import { t } from '../i18n'
import { SERVER_ONLY, selectionFrom } from '../selection'
import { useApp } from '../state'
import { Button, cn } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { Alert } from './Alert'
import { Icon } from './Icon'

/** The choice to store on an item so that the path is in it or not; null follows what holds above. */
export function withPath(effective: PathSelection, above: PathSelection, path: number, wanted: boolean): PathSelection | null {
  const paths = effective.paths.filter((p) => p !== path)
  if (wanted) paths.push(path)
  paths.sort((a, b) => a - b)
  const same = (x: number[], y: number[]) => x.length === y.length && x.every((v) => y.includes(v))
  if (same(paths, above.paths) && same(effective.groups, above.groups)) return null
  // Without any path the checks would measure nothing; the server itself then stays.
  if (paths.length === 0 && effective.groups.length === 0) return { ...SERVER_ONLY }
  return { paths, groups: effective.groups }
}

/** The tree of folders and hosts with a tick on everything the agent measures. A tick is saved at once. */
export function SatelliteTargets({ path, groups, onClose, onChanged }: { path: Path; groups: PathGroup[]; onClose: () => void; onChanged: () => Promise<void> }) {
  const app = useApp()
  const [error, setError] = useState<unknown>(null)
  const [busy, setBusy] = useState(false)

  const toggle = async (target: Target, effective: PathSelection, wanted: boolean) => {
    setBusy(true)
    setError(null)
    try {
      await api.patchTarget(target.id, { selection: withPath(effective, selectionFrom(app.targets, target.parentId), path.id, wanted) })
      await app.reload()
      await onChanged()
    } catch (e) { setError(e) } finally { setBusy(false) }
  }

  const level = (parent: number, depth: number): preact.ComponentChildren => app.targets
    .filter((x) => x.parentId === parent)
    .map((x) => {
      const effective = x.selection ?? selectionFrom(app.targets, x.parentId)
      const group = groups.find((g) => effective.groups.includes(g.id) && g.members.includes(path.id))
      const checked = effective.paths.includes(path.id) || Boolean(group)
      return (
        <li key={x.id}>
          <label class={cn('flex min-h-9 items-center gap-2.5 rounded-md px-2 text-sm hover:bg-hover', group && 'opacity-60')} style={{ paddingLeft: `${0.5 + depth * 1.25}rem` }}>
            <input type="checkbox" class="size-4 shrink-0 accent-[var(--brand)]" checked={checked} disabled={busy || Boolean(group)} onChange={() => void toggle(x, effective, !checked)} />
            {x.kind === 'folder' && <Icon name="folder-fill" class="shrink-0 text-muted-foreground" />}
            <span class={cn('min-w-0 truncate', x.kind === 'folder' && 'font-medium')}>{x.name}</span>
            {group && <span class="shrink-0 text-xs text-muted-foreground">{t('through group {name}', { name: group.name })}</span>}
          </label>
          {x.kind === 'folder' && <ul>{level(x.id, depth + 1)}</ul>}
        </li>
      )
    })

  return (
    <Dialog wide title={t('What {name} measures', { name: path.name })} onClose={onClose}>
      <div class="space-y-4">
        <p class="text-[13px] text-muted-foreground">{t('Tick a folder to measure everything in it, also hosts added later. The server keeps measuring as before. A check with its own choice of places keeps it.')}</p>
        {app.targets.length === 0
          ? <p class="text-muted-foreground">{t('There are no hosts yet. Add a host first, then choose it here.')}</p>
          : <ul aria-label={t('Hosts and folders')}>{level(0, 0)}</ul>}
        <Alert error={error} />
        <div class="sticky -bottom-4 -mx-5 flex flex-wrap justify-end gap-2 border-t bg-card px-5 py-3"><Button variant="default" onClick={onClose}>{t('Done')}</Button></div>
      </div>
    </Dialog>
  )
}
