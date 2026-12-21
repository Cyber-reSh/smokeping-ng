import { useCallback, useEffect, useState } from 'preact/hooks'
import { api, type CheckTestResult, type IssuedToken, type Path, type PathGroup } from '../api'
import { SatelliteCard } from '../components/SatelliteCard'
import { SatelliteExplainer } from '../components/SatelliteExplainer'
import { Alert } from '../components/Alert'
import { resultText } from '../checks'
import { SATELLITE_WAIT_REFRESH_SECONDS, DOCS_URL, SATELLITES_REFRESH_SECONDS } from '../defaults'
import { fmtMs } from '../graph/legend'
import { t } from '../i18n'
import { useApp } from '../state'
import { Icon } from '../components/Icon'
import { Button, cn } from '../ui/Button'
import { Empty, Skeleton } from '../ui/Controls'
import { Dialog } from '../ui/Dialog'
import { confirmAction, Field, inputClass, toast } from '../ui/Feedback'
import { Menu } from '../ui/Menu'
import { Page, PageHeader, SectionTitle } from '../ui/Page'

/** The text of a test round from a source address. */
function testText(source: string, r: CheckTestResult & { address: string }): string {
  return t('From {source} to {address}: {result}', { source: source || t('the server'), address: r.address, result: resultText(r, fmtMs) })
}

/** The dialog that adds an agent; its setup continues on the card of the agent. */
function AddSatellite({ onClose, onAdded, onIssued }: { onClose: () => void; onAdded: () => Promise<void>; onIssued: (issued: IssuedToken) => void }) {
  const [name, setName] = useState('')
  const [error, setError] = useState<unknown>(null)
  const [busy, setBusy] = useState(false)
  const save = async (e: Event) => {
    e.preventDefault()
    setBusy(true)
    setError(null)
    try {
      const made = await api.createPath({ name: name.trim(), kind: 'agent' })
      if (made.token && made.setup) onIssued({ path: made.path, token: made.token, setup: made.setup })
      await onAdded()
      onClose()
    } catch (err) { setError(err) } finally { setBusy(false) }
  }
  return (
    <Dialog title={t('Add satellite')} description={t('Give the measuring point a name, for example the place it stands at. The next step shows how to install it there.')} onClose={onClose}>
      <form class="space-y-4" aria-label={t('Add satellite')} onSubmit={save} noValidate>
        <Field label={t('Name')}><input class={inputClass} type="text" value={name} placeholder={t('Office')} onInput={(e) => setName(e.currentTarget.value)} autofocus /></Field>
        <Alert error={error} />
        <div class="flex justify-end gap-2"><Button onClick={onClose}>{t('Cancel')}</Button><Button type="submit" variant="default" disabled={busy}>{t('Add satellite')}</Button></div>
      </form>
    </Dialog>
  )
}

/** The dialog that adds an uplink of the server: a path with its own source address. */
function AddUplink({ onClose, onAdded }: { onClose: () => void; onAdded: () => Promise<void> }) {
  const [name, setName] = useState('')
  const [source, setSource] = useState('')
  const [result, setResult] = useState<(CheckTestResult & { address: string }) | null>(null)
  const [error, setError] = useState<unknown>(null)
  const [busy, setBusy] = useState(false)
  const run = async (work: () => Promise<void>) => {
    setBusy(true)
    setError(null)
    try { await work() } catch (e) { setError(e) } finally { setBusy(false) }
  }
  const save = (e: Event) => {
    e.preventDefault()
    void run(async () => {
      const made = await api.createPath({ name: name.trim(), sourceAddress: source.trim() })
      await onAdded()
      onClose()
      toast(t('The uplink {name} is added. Choose it on a check or a folder to measure from it.', { name: made.path.name }), { kind: 'ok' })
    })
  }
  const test = () => run(async () => { setResult(await api.testPath({ sourceAddress: source.trim() })) })
  return (
    <Dialog wide title={t('Add uplink')} onClose={onClose}>
      <form class="space-y-5" aria-label={t('Add uplink')} onSubmit={save} noValidate>
        <p class="text-[13px] text-muted-foreground">{t('For a server with more than one internet connection. The uplink sends its packets from the source address you enter. The operating system must route that address over the uplink.')}</p>
        <Field label={t('Name')}><input class={inputClass} type="text" value={name} placeholder={t('Uplink B')} onInput={(e) => setName(e.currentTarget.value)} /></Field>
        <div class="grid gap-1.5 text-sm font-medium">
          <label for="path-source">{t('Source address')}</label>
          <input id="path-source" class={inputClass} type="text" value={source} spellcheck={false} placeholder="192.0.2.10" aria-describedby="path-source-hint" onInput={(e) => { setSource(e.currentTarget.value); setResult(null) }} />
          <span id="path-source-hint" class="text-xs font-normal text-muted-foreground">{t('empty: let the system choose')} · <a class="underline" href={`${DOCS_URL}places.md#adding-an-uplink`} target="_blank" rel="noopener">{t('The guide to uplinks shows how.')}</a></span>
        </div>
        {result && <p class={cn('rounded-lg border px-3 py-2 text-[13px]', result.rtts.length ? 'border-ok/25 bg-ok-soft text-ok' : 'border-bad/25 bg-bad-soft text-bad')} role="status">{testText(source.trim(), result)}</p>}
        <Alert error={error} />
        <div class="sticky -bottom-4 -mx-5 flex flex-wrap justify-end gap-2 border-t bg-card px-5 py-3">
          <Button onClick={onClose}>{t('Cancel')}</Button>
          <Button disabled={busy} onClick={() => void test()}>{t('Test uplink')}</Button>
          <Button type="submit" variant="default" disabled={busy}>{t('Add uplink')}</Button>
        </div>
      </form>
    </Dialog>
  )
}

/** The dialog that renames a path or changes its source address. */
function EditPath({ path, onClose, onChanged }: { path: Path; onClose: () => void; onChanged: () => Promise<void> }) {
  const [name, setName] = useState(path.name)
  const [source, setSource] = useState(path.sourceAddress)
  const [error, setError] = useState<unknown>(null)
  const save = async () => {
    setError(null)
    try {
      await api.patchPath(path.id, { name: name.trim(), sourceAddress: source.trim() })
      await onChanged()
      onClose()
    } catch (e) { setError(e) }
  }
  return (
    <Dialog title={t('Edit {name}', { name: path.name })} onClose={onClose} onSubmit={() => void save()}
      footer={<><Button onClick={onClose}>{t('Cancel')}</Button><Button type="submit" variant="default">{t('Save')}</Button></>}>
      <div class="space-y-4">
        <Field label={t('Name')}><input class={inputClass} type="text" value={name} onInput={(e) => setName(e.currentTarget.value)} autofocus /></Field>
        {path.kind === 'server' && <Field label={t('Source address')}><input class={inputClass} type="text" value={source} spellcheck={false} placeholder="192.0.2.10" onInput={(e) => setSource(e.currentTarget.value)} /></Field>}
        <Alert error={error} />
      </div>
    </Dialog>
  )
}

/** Asks before a path goes, with its measurements. */
async function confirmPathDelete(path: Path): Promise<boolean> {
  return confirmAction({
    title: t('Delete "{name}"?', { name: path.name }),
    body: path.usage > 0
      ? t('It measures {count} checks; their measurements from here are deleted too. This cannot be undone.', { count: path.usage })
      : t('No check measures over it. This cannot be undone.'),
    action: t('Delete'),
    danger: true,
    typeToConfirm: path.usage > 0 ? path.name : undefined,
  })
}

/** One path of the server: its name and source address, with editing and deleting. The path Server cannot be
 * deleted. */
function PathRow({ path, onEdit, onDelete }: { path: Path; onEdit: () => void; onDelete: () => void }) {
  return (
    <li class="flex flex-wrap items-start gap-x-4 gap-y-3 px-4 py-3.5 sm:flex-nowrap" aria-label={path.name}>
      <span class="grid size-9 shrink-0 place-items-center rounded-lg border bg-muted text-muted-foreground"><Icon name="paths" /></span>
      <div class="min-w-0 flex-1 space-y-1">
        <p class="font-medium">{path.name}</p>
        <p class="text-xs text-muted-foreground">
          {path.sourceAddress ? t('From {address}', { address: path.sourceAddress }) : t('From the own address of the server')}
          {' · '}{t('{count} checks', { count: path.usage })}
        </p>
        <Alert error={path.warning} kind="warning" />
      </div>
      <div class="ml-auto flex shrink-0 items-center gap-2">
        <Button size="sm" onClick={onEdit}>{t('Edit')}</Button>
        {path.id !== 1 && <Menu label={t('More actions for {name}', { name: path.name })} items={[{ label: t('Delete'), onSelect: onDelete, danger: true }]} />}
      </div>
    </li>
  )
}

const chip = 'inline-flex cursor-pointer items-center gap-2 rounded-full border px-3 py-1 text-[13px] hover:bg-hover has-[:checked]:border-brand/50 has-[:checked]:bg-brand/10'

/** One group with its members as ticks; a tick changes the group at once and every check that chose it. */
function GroupRow({ group, paths, onChanged }: { group: PathGroup; paths: Path[]; onChanged: () => Promise<void> }) {
  const [error, setError] = useState<unknown>(null)
  const act = async (work: () => Promise<unknown>) => {
    setError(null)
    try { await work(); await onChanged() } catch (e) { setError(e) }
  }
  const toggle = (id: number) => {
    const members = group.members.includes(id) ? group.members.filter((x) => x !== id) : [...group.members, id].sort((a, b) => a - b)
    void act(() => api.patchPathGroup(group.id, { members }))
  }
  const remove = async () => {
    const ok = await confirmAction({
      title: t('Delete the group "{name}"?', { name: group.name }),
      body: t('Checks that chose it keep their single places.'),
      action: t('Delete group'),
      danger: true,
    })
    if (ok) void act(() => api.deletePathGroup(group.id))
  }
  return (
    <fieldset class="space-y-3 rounded-xl border bg-card p-4" aria-label={group.name}>
      <div class="flex items-center gap-2">
        <legend class="float-left font-medium">{group.name}</legend>
        <span class="text-xs text-muted-foreground">{t('{count} places', { count: group.members.length })}</span>
        <Button size="icon-sm" variant="ghost" class="ml-auto" aria-label={t('Delete group')} title={t('Delete group')} onClick={() => void remove()}><Icon name="trash" /></Button>
      </div>
      <ul class="flex flex-wrap gap-2">
        {paths.map((p) => (
          <li key={p.id}><label class={chip}><input type="checkbox" class="size-3.5 accent-[var(--brand)]" checked={group.members.includes(p.id)} onChange={() => toggle(p.id)} />{p.name}</label></li>
        ))}
      </ul>
      <Alert error={error} />
    </fieldset>
  )
}

function AddGroup({ paths, onClose, onAdded }: { paths: Path[]; onClose: () => void; onAdded: () => Promise<void> }) {
  const [name, setName] = useState('')
  const [members, setMembers] = useState<number[]>([])
  const [error, setError] = useState<unknown>(null)
  const save = async (e: Event) => {
    e.preventDefault()
    setError(null)
    try {
      await api.createPathGroup({ name: name.trim(), members })
      await onAdded()
      onClose()
    } catch (err) { setError(err) }
  }
  return (
    <Dialog title={t('Add group')} description={t('A check that chooses a group measures from every place in it, also from places added to the group later.')} onClose={onClose}>
      <form class="space-y-4" aria-label={t('Add group')} onSubmit={save} noValidate>
        <Field label={t('Group name')}><input class={inputClass} type="text" value={name} placeholder={t('Uplinks')} onInput={(e) => setName(e.currentTarget.value)} autofocus /></Field>
        <fieldset>
          <legend class="mb-2 text-sm font-medium">{t('Places in the group')}</legend>
          <ul class="flex flex-wrap gap-2">
            {paths.map((p) => (
              <li key={p.id}><label class={chip}><input type="checkbox" class="size-3.5 accent-[var(--brand)]" checked={members.includes(p.id)} onChange={() => setMembers(members.includes(p.id) ? members.filter((x) => x !== p.id) : [...members, p.id])} />{p.name}</label></li>
            ))}
          </ul>
        </fieldset>
        <Alert error={error} />
        <div class="flex justify-end gap-2"><Button onClick={onClose}>{t('Cancel')}</Button><Button type="submit" variant="default">{t('Add group')}</Button></div>
      </form>
    </Dialog>
  )
}

/** The page Satellites: the places that measure besides the server, its uplinks, and the groups of both. */
export function Satellites() {
  const app = useApp()
  const [paths, setPaths] = useState<Path[] | null>(null)
  const [groups, setGroups] = useState<PathGroup[]>([])
  const [error, setError] = useState<unknown>(null)
  const [actionError, setActionError] = useState<unknown>(null)
  const [issued, setIssued] = useState<IssuedToken | null>(null)
  const [adding, setAdding] = useState<'satellite' | 'uplink' | 'group' | null>(null)
  const [editing, setEditing] = useState<Path | null>(null)
  const load = useCallback(async () => {
    try {
      const r = await api.paths()
      setPaths(r.paths)
      setGroups(r.groups)
      setError(null)
    } catch (e) { setError(e) }
  }, [])
  const satellites = paths?.filter((p) => p.kind === 'agent') ?? []
  const uplinks = paths?.filter((p) => p.kind === 'server') ?? []
  const waiting = satellites.some((p) => p.hasToken && !p.lastSeen)
  useEffect(() => { void load() }, [load])
  useEffect(() => {
    const timer = setInterval(() => void load(), (waiting ? SATELLITE_WAIT_REFRESH_SECONDS : SATELLITES_REFRESH_SECONDS) * 1000)
    return () => clearInterval(timer)
  }, [load, waiting])
  const changed = async () => { await load(); await app.reload() }
  const remove = async (path: Path) => {
    if (!(await confirmPathDelete(path))) return
    setActionError(null)
    try {
      await api.deletePath(path.id, path.usage > 0)
      await changed()
    } catch (e) { setActionError(e) }
  }
  return (
    <Page>
      <PageHeader title={t('Satellites')}
        description={t('Measure your hosts from more places than this server. Each place gets its own line in the graph and its own alarms.')}
        actions={<Button variant="default" onClick={() => setAdding('satellite')}><Icon name="plus" />{t('Add satellite')}</Button>} />
      <div class="max-w-4xl space-y-8">
        <Alert error={error} />
        <Alert error={actionError} />
        {paths && <SatelliteExplainer open={satellites.length === 0} />}
        <section aria-labelledby="satellites">
          <SectionTitle id="satellites">{t('Satellites')}</SectionTitle>
          {!paths && !error && <Skeleton class="h-24" />}
          {paths && satellites.length === 0
            ? <Empty title={t('No satellite yet.')} body={t('Add one to measure your hosts from a second place, for example your office.')}
                action={<Button onClick={() => setAdding('satellite')}><Icon name="plus" />{t('Add satellite')}</Button>} />
            : (
              <ul class="space-y-3" aria-label={t('Satellites')}>
                {satellites.map((p) => (
                  <SatelliteCard key={p.id} path={p} groups={groups} issued={issued?.path.id === p.id ? issued : null} onIssued={setIssued}
                    onChanged={changed} onEdit={() => setEditing(p)} onDelete={() => void remove(p)} />
                ))}
              </ul>
            )}
        </section>
        <section aria-labelledby="path-uplinks">
          <SectionTitle id="path-uplinks" actions={<Button size="sm" onClick={() => setAdding('uplink')}><Icon name="plus" />{t('Add uplink')}</Button>}>{t('This server and its uplinks')}</SectionTitle>
          <ul class="divide-y rounded-xl border bg-card shadow-xs" aria-label={t('Uplinks')}>
            {uplinks.map((p) => <PathRow key={p.id} path={p} onEdit={() => setEditing(p)} onDelete={() => void remove(p)} />)}
          </ul>
        </section>
        <section aria-labelledby="path-groups">
          <SectionTitle id="path-groups" actions={<Button size="sm" onClick={() => setAdding('group')}><Icon name="plus" />{t('Add group')}</Button>}>{t('Groups')}</SectionTitle>
          <p class="mb-3 text-muted-foreground">{t('A check that chooses a group measures from every place in it, also from places added to the group later.')}</p>
          {groups.length === 0
            ? <Empty title={t('No group yet.')} body={t('A group bundles places, for example two satellites, so a check can choose them in one tick.')} />
            : <div class="grid gap-3 md:grid-cols-2">{groups.map((g) => <GroupRow key={g.id} group={g} paths={paths ?? []} onChanged={changed} />)}</div>}
        </section>
      </div>
      {adding === 'satellite' && <AddSatellite onClose={() => setAdding(null)} onAdded={changed} onIssued={setIssued} />}
      {adding === 'uplink' && <AddUplink onClose={() => setAdding(null)} onAdded={changed} />}
      {adding === 'group' && <AddGroup paths={paths ?? []} onClose={() => setAdding(null)} onAdded={changed} />}
      {editing && <EditPath path={editing} onClose={() => setEditing(null)} onChanged={changed} />}
    </Page>
  )
}
