import { useCallback, useEffect, useState } from 'preact/hooks'
import { api, type TrashEntry } from '../api'
import { Alert } from '../components/Alert'
import { Icon, type IconName } from '../components/Icon'
import { t, tn } from '../i18n'
import { useApp } from '../state'
import { Button } from '../ui/Button'
import { Empty, Skeleton } from '../ui/Controls'
import { confirmAction, toast } from '../ui/Feedback'
import { Page, PageHeader } from '../ui/Page'

const ICONS: Record<TrashEntry['kind'], IconName> = { folder: 'folder-fill', host: 'monitor', check: 'compare' }

/** What the entry is and what comes back with it. */
function contents(e: TrashEntry): string {
  if (e.kind === 'check') return t('Check')
  const parts = [e.kind === 'folder' ? t('Folder') : t('Host')]
  if (e.address) parts.push(e.address)
  if (e.folders) parts.push(tn(e.folders, '{n} folder inside', '{n} folders inside', { n: e.folders }))
  if (e.hosts) parts.push(tn(e.hosts, '{n} host', '{n} hosts', { n: e.hosts }))
  if (e.checks) parts.push(tn(e.checks, '{n} check', '{n} checks', { n: e.checks }))
  return parts.join(' · ')
}

/** One deleted item with the two things to do with it. */
function Row({ entry, onRestore, onPurge, busy }: { entry: TrashEntry; onRestore: () => void; onPurge: () => void; busy: boolean }) {
  const where = entry.location.length ? entry.location.join(' / ') : t('Top level')
  return (
    <li class="flex flex-wrap items-start gap-x-4 gap-y-2 px-4 py-3.5 sm:flex-nowrap" aria-label={entry.name}>
      <span class="grid size-9 shrink-0 place-items-center rounded-lg border bg-muted text-muted-foreground"><Icon name={ICONS[entry.kind]} /></span>
      <div class="min-w-0 flex-1 basis-3/4 space-y-0.5 sm:basis-0">
        <p class="truncate font-medium" title={entry.name}>{entry.name}</p>
        <p class="text-xs text-muted-foreground">{contents(entry)}</p>
        <p class="text-xs text-muted-foreground">{t('Was in: {place}', { place: where })} · {t('Deleted {date}', { date: new Date(entry.deletedAt).toLocaleString() })}</p>
        {entry.blockedBy && <p class="text-xs text-warn">{t('"{name}" is in the trash too. Restore it first.', { name: entry.blockedBy })}</p>}
      </div>
      <div class="flex basis-full items-center justify-end gap-2 sm:ml-auto sm:shrink-0 sm:basis-auto">
        <Button size="sm" disabled={busy || Boolean(entry.blockedBy)} onClick={onRestore}>{t('Restore')}</Button>
        <Button size="sm" variant="ghost" class="text-bad" disabled={busy} onClick={onPurge}>{t('Delete for good')}</Button>
      </div>
    </li>
  )
}

/** The trash: everything that was deleted, to restore it or to delete it for good. */
export function Trash() {
  const app = useApp()
  const [data, setData] = useState<{ entries: TrashEntry[]; keepDays: number } | null>(null)
  const [error, setError] = useState<unknown>(null)
  const [busy, setBusy] = useState(false)
  const load = useCallback(async () => {
    try {
      setData(await api.trash())
    } catch (e) { setError(e) }
  }, [])
  useEffect(() => { void load() }, [load])

  const act = async (work: () => Promise<string>) => {
    setBusy(true)
    setError(null)
    try {
      const done = await work()
      await load()
      await app.reload()
      toast(done, { kind: 'ok' })
    } catch (e) { setError(e) } finally { setBusy(false) }
  }
  const restore = (e: TrashEntry) => act(async () => {
    if (e.kind === 'check') {
      await api.restoreCheck(e.id)
      return t('"{name}" is restored.', { name: e.name })
    }
    const { target } = await api.restoreTarget(e.id)
    if (target.name !== e.name) return t('"{name}" is restored as "{new}", because the name is taken.', { name: e.name, new: target.name })
    return t('"{name}" is restored.', { name: e.name })
  })
  const purge = async (e: TrashEntry) => {
    const ok = await confirmAction({
      title: t('Delete "{name}" for good?', { name: e.name }),
      body: e.kind === 'check'
        ? t('Its measurements are deleted with it. This cannot be undone.')
        : t('Everything inside it and all measurements are deleted. This cannot be undone.'),
      action: t('Delete for good'),
      danger: true,
    })
    if (ok) void act(async () => { await api.purge(e.kind, e.id); return t('"{name}" is deleted for good.', { name: e.name }) })
  }
  const empty = async () => {
    const ok = await confirmAction({
      title: t('Empty the trash?'),
      body: tn(data?.entries.length ?? 0, '{n} entry and its measurements are deleted. This cannot be undone.', '{n} entries and their measurements are deleted. This cannot be undone.', { n: data?.entries.length ?? 0 }),
      action: t('Empty trash'),
      danger: true,
    })
    if (ok) void act(async () => { await api.emptyTrash(); return t('The trash is empty.') })
  }

  const keep = data?.keepDays
    ? tn(data.keepDays, 'After {n} day an entry is deleted for good (setting trash.keep_days).', 'After {n} days an entry is deleted for good (setting trash.keep_days).', { n: data.keepDays })
    : t('Entries stay until you delete them.')
  return (
    <Page>
      <PageHeader title={t('Trash')}
        description={data ? <>{t('Nothing here is measured. The measurements are kept.')} {keep}</> : undefined}
        actions={data && data.entries.length > 0 ? <Button disabled={busy} onClick={() => void empty()}><Icon name="trash" />{t('Empty trash')}</Button> : undefined} />
      <div class="max-w-4xl space-y-4">
        <Alert error={error} />
        {!data && !error && <Skeleton class="h-24" />}
        {data && data.entries.length === 0 && <Empty title={t('The trash is empty.')} body={t('A folder, host or check you delete lands here, with its measurements, and can be restored.')} />}
        {data && data.entries.length > 0 && (
          <ul class="divide-y rounded-xl border bg-card shadow-xs" aria-label={t('Deleted items')}>
            {data.entries.map((e) => <Row key={`${e.kind}-${e.id}`} entry={e} busy={busy} onRestore={() => void restore(e)} onPurge={() => void purge(e)} />)}
          </ul>
        )}
      </div>
    </Page>
  )
}
