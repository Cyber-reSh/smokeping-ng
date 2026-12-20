import { useCallback, useEffect, useState } from 'preact/hooks'
import { api, type CheckTestResult, type IssuedToken, type Path, type PathGroup } from '../api'
import { Alert } from '../components/Alert'
import { resultText } from '../checks'
import { DOCS_URL } from '../defaults'
import { fmtMs } from '../graph/legend'
import { t } from '../i18n'
import { useApp } from '../state'
import { Icon } from '../components/Icon'
import { Button, cn } from '../ui/Button'
import { Badge, Dot, Empty, Switch } from '../ui/Controls'
import { Dialog, Sheet } from '../ui/Dialog'
import { confirmAction, Field, inputClass, toast } from '../ui/Feedback'
import { Menu } from '../ui/Menu'
import { Page, PageHeader, SectionTitle } from '../ui/Page'

/** The text of a test round from a source address. */
function testText(source: string, r: CheckTestResult & { address: string }): string {
  return t('From {source} to {address}: {result}', { source: source || t('the server'), address: r.address, result: resultText(r, fmtMs) })
}

/** A text to copy with its button; without a clipboard the text is selected for Ctrl C. */
function CopyBlock({ text, label }: { text: string; label: string }) {
  const [note, setNote] = useState('')
  const copy = async (e: Event) => {
    try {
      await navigator.clipboard.writeText(text)
      setNote(t('Copied.'))
    } catch {
      const code = (e.currentTarget as HTMLElement).parentElement?.querySelector('code')
      if (code) window.getSelection()?.selectAllChildren(code)
      toast(t('The browser did not allow copying.'), { detail: t('The text is selected: press Ctrl C to copy it.') })
    }
  }
  return (
    <div class="space-y-1.5">
      <div class="flex items-start gap-2">
        <pre class="min-w-0 flex-1 overflow-x-auto rounded-md border bg-muted px-3 py-2 font-mono text-xs leading-relaxed"><code>{text}</code></pre>
        <Button onClick={copy}><Icon name="copy" />{label}</Button>
      </div>
      {note && <p class="text-xs text-ok" role="status">{note}</p>}
    </div>
  )
}

/** Shows the token of an agent once, with the commands that set the agent up. */
function AgentSetupPanel({ issued, onDone }: { issued: IssuedToken; onDone: () => void }) {
  const name = issued.path.name
  return (
    <section class="space-y-4 rounded-xl border border-brand/40 bg-card p-5 shadow-sm ring-4 ring-brand/10" aria-label={t('Set up the agent {name}', { name })}>
      <div class="flex items-start gap-3">
        <Icon name="info" class="mt-0.5 size-5 shrink-0 text-brand" />
        <div>
          <h2 class="text-base font-semibold">{t('Set up the agent {name}', { name })}</h2>
          <p class="mt-1 text-muted-foreground">{t('The token is shown only now. Copy it or one of the commands; the server keeps only a fingerprint of it.')}</p>
        </div>
      </div>
      <CopyBlock text={issued.token} label={t('Copy the token')} />
      <div class="space-y-1.5">
        <h3 class="text-sm font-medium">{t('As a service of a Linux, macOS or Windows machine')}</h3>
        <p class="text-xs text-muted-foreground">{t('Copy the program file spng to the machine, then run:')}</p>
        <CopyBlock text={issued.setup.install} label={t('Copy the install command')} />
      </div>
      <div class="space-y-1.5">
        <h3 class="text-sm font-medium">{t('As a container')}</h3>
        <CopyBlock text={issued.setup.docker} label={t('Copy the container command')} />
      </div>
      <div class="flex justify-end"><Button variant="default" onClick={onDone}>{t('Done')}</Button></div>
    </section>
  )
}

const radioCard = 'flex cursor-pointer items-start gap-3 rounded-lg border p-3 hover:bg-hover has-[:checked]:border-brand has-[:checked]:ring-2 has-[:checked]:ring-brand/20'

/** The panel that adds a path: an uplink of the server with its source address, or an agent at another place. */
function AddPath({ onClose, onAdded, onIssued }: { onClose: () => void; onAdded: () => Promise<void>; onIssued: (issued: IssuedToken) => void }) {
  const [name, setName] = useState('')
  const [kind, setKind] = useState<'server' | 'agent'>('server')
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
      const made = await api.createPath(kind === 'agent' ? { name: name.trim(), kind } : { name: name.trim(), sourceAddress: source.trim() })
      await onAdded()
      onClose()
      if (made.token && made.setup) onIssued({ path: made.path, token: made.token, setup: made.setup })
      else toast(t('The path {name} is added. Choose it on a check or a folder to measure over it.', { name: made.path.name }), { kind: 'ok' })
    })
  }
  const test = () => run(async () => { setResult(await api.testPath({ sourceAddress: source.trim() })) })
  return (
    <Sheet title={t('Add path')} onClose={onClose}>
      <form class="space-y-5" aria-label={t('Add path')} onSubmit={save} noValidate>
        <fieldset class="grid gap-2">
          <legend class="mb-2 text-sm font-medium">{t('Kind')}</legend>
          <label class={radioCard}>
            <input type="radio" class="mt-0.5 size-4 accent-[var(--brand)]" name="path-kind" aria-labelledby="path-kind-server" aria-describedby="path-kind-server-note" checked={kind === 'server'} onChange={() => setKind('server')} />
            <span><span id="path-kind-server" class="block font-medium">{t('Uplink of this server')}</span>
              <span id="path-kind-server-note" class="block text-xs text-muted-foreground">{t('A path with a source address sends its packets from that address of this machine, so over the uplink that owns it. The operating system must route that address over the uplink.')}</span></span>
          </label>
          <label class={radioCard}>
            <input type="radio" class="mt-0.5 size-4 accent-[var(--brand)]" name="path-kind" aria-labelledby="path-kind-agent" aria-describedby="path-kind-agent-note" checked={kind === 'agent'} onChange={() => { setKind('agent'); setResult(null) }} />
            <span><span id="path-kind-agent" class="block font-medium">{t('Agent at another place')}</span>
              <span id="path-kind-agent-note" class="block text-xs text-muted-foreground">{t('An agent is the same program spng on another machine. It asks this server for its checks over HTTPS, measures them from where it stands and delivers the rounds. After adding, the token and the commands that set the agent up are shown once.')}</span></span>
          </label>
        </fieldset>
        <Field label={t('Name')}><input class={inputClass} type="text" value={name} placeholder={kind === 'agent' ? t('Office') : t('Uplink B')} onInput={(e) => setName(e.currentTarget.value)} /></Field>
        {kind === 'server' && (
          <div class="grid gap-1.5 text-sm font-medium">
            <label for="path-source">{t('Source address')}</label>
            <input id="path-source" class={inputClass} type="text" value={source} spellcheck={false} placeholder="192.0.2.10" aria-describedby="path-source-hint" onInput={(e) => { setSource(e.currentTarget.value); setResult(null) }} />
            <span id="path-source-hint" class="text-xs font-normal text-muted-foreground">{t('empty: let the system choose')} · <a class="underline" href={`${DOCS_URL}paths.md`} target="_blank" rel="noopener">{t('The guide to paths shows how.')}</a></span>
          </div>
        )}
        {result && <p class={cn('rounded-lg border px-3 py-2 text-[13px]', result.rtts.length ? 'border-ok/25 bg-ok-soft text-ok' : 'border-bad/25 bg-bad-soft text-bad')} role="status">{testText(source.trim(), result)}</p>}
        <Alert error={error} />
        <div class="flex flex-wrap justify-end gap-2 border-t pt-4">
          <Button onClick={onClose}>{t('Cancel')}</Button>
          {kind === 'server' && <Button disabled={busy} onClick={() => void test()}>{t('Test path')}</Button>}
          <Button type="submit" variant="default" disabled={busy}>{t('Add path')}</Button>
        </div>
      </form>
    </Sheet>
  )
}

/** What an agent last told the server: contact, version and its latest problem. */
function AgentState({ path }: { path: Path }) {
  if (!path.hasToken) return <p class="flex items-center gap-2 text-xs text-warn"><Dot tone="warn" />{t('No token: no agent can measure this path.')}</p>
  if (!path.lastSeen) return <p class="flex items-center gap-2 text-xs text-muted-foreground"><Dot tone="none" />{t('Has not called in yet.')}</p>
  const tone = path.offline ? 'bad' : path.agentProblem ? 'warn' : 'ok'
  return (
    <div class="space-y-0.5 text-xs">
      <p class="flex flex-wrap items-center gap-x-2 text-muted-foreground">
        <Dot tone={tone} />
        {path.offline && <strong class="font-medium text-bad">{t('Offline')}</strong>}
        <span>{t('Last contact {date}', { date: new Date(path.lastSeen).toLocaleString() })}</span>
        {path.agentVersion && <span>· {t('Version {version}', { version: path.agentVersion })}</span>}
      </p>
      {path.agentProblem && <p class="pl-4 text-warn">{path.agentProblem}</p>}
    </div>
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

/** One path: its name and source address, with editing and deleting. The path Server cannot be deleted. An agent
 * also shows its state, the switch for checks with credentials and its token. */
function PathRow({ path, onChanged, onIssued }: { path: Path; onChanged: () => Promise<void>; onIssued: (issued: IssuedToken) => void }) {
  const [editing, setEditing] = useState(false)
  const [error, setError] = useState<unknown>(null)
  const act = async (work: () => Promise<unknown>) => {
    setError(null)
    try { await work(); await onChanged() } catch (e) { setError(e) }
  }
  const remove = async () => {
    const ok = await confirmAction({
      title: t('Delete the path "{name}"?', { name: path.name }),
      body: path.usage > 0
        ? t('It measures {count} checks; their measurements over this path are deleted too. This cannot be undone.', { count: path.usage })
        : t('No check measures over it. This cannot be undone.'),
      action: t('Delete path'),
      danger: true,
      typeToConfirm: path.usage > 0 ? path.name : undefined,
    })
    if (ok) void act(() => api.deletePath(path.id, path.usage > 0))
  }
  const issue = async () => {
    if (path.hasToken && !(await confirmAction({
      title: t('Issue a new token for "{name}"?', { name: path.name }),
      body: t('The current token stops working, and the agent needs the new one.'),
      action: t('Issue a new token'),
    }))) return
    void act(async () => onIssued(await api.issueToken(path.id)))
  }
  const revoke = async () => {
    const ok = await confirmAction({
      title: t('Revoke the token of "{name}"?', { name: path.name }),
      body: t('Its agent stops measuring until it gets a new token.'),
      action: t('Revoke token'),
      danger: true,
    })
    if (ok) void act(() => api.revokeToken(path.id))
  }
  const agent = path.kind === 'agent'
  const items = [
    ...(agent ? [{ label: t('Issue a new token'), onSelect: () => void issue() }] : []),
    ...(agent && path.hasToken ? [{ label: t('Revoke token'), onSelect: () => void revoke() }] : []),
    ...(path.id !== 1 ? [{ label: t('Delete'), onSelect: () => void remove(), danger: true }] : []),
  ]
  return (
    <li class="flex flex-wrap items-start gap-x-4 gap-y-3 px-4 py-3.5 sm:flex-nowrap" aria-label={path.name}>
      <span class="grid size-9 shrink-0 place-items-center rounded-lg border bg-muted text-muted-foreground"><Icon name={agent ? 'monitor' : 'paths'} /></span>
      <div class="min-w-0 flex-1 space-y-1">
        <p class="flex flex-wrap items-center gap-2">
          <strong class="font-medium">{path.name}</strong>
          <Badge tone="neutral">{agent ? t('Agent') : t('Server')}</Badge>
        </p>
        <p class="text-xs text-muted-foreground">
          {agent ? t('Measured by an agent') : path.sourceAddress ? t('From {address}', { address: path.sourceAddress }) : t('From the own address of the server')}
          {' · '}{t('{count} checks', { count: path.usage })}
        </p>
        {agent && <AgentState path={path} />}
        <Alert error={path.warning} kind="warning" />
        <Alert error={error} />
      </div>
      <div class="ml-auto flex shrink-0 items-center gap-2">
        {agent && <Switch label={t('May run checks with credentials')} checked={Boolean(path.allowCredentials)} onChange={() => void act(() => api.patchPath(path.id, { allowCredentials: !path.allowCredentials }))} />}
        <Button size="sm" onClick={() => setEditing(true)}>{t('Edit')}</Button>
        {items.length > 0 && <Menu label={t('More actions for {name}', { name: path.name })} items={items} />}
      </div>
      {editing && <EditPath path={path} onClose={() => setEditing(false)} onChanged={onChanged} />}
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
      body: t('Checks that chose it keep their single paths.'),
      action: t('Delete group'),
      danger: true,
    })
    if (ok) void act(() => api.deletePathGroup(group.id))
  }
  return (
    <fieldset class="space-y-3 rounded-xl border bg-card p-4" aria-label={group.name}>
      <div class="flex items-center gap-2">
        <legend class="float-left font-medium">{group.name}</legend>
        <span class="text-xs text-muted-foreground">{t('{count} paths', { count: group.members.length })}</span>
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
    <Dialog title={t('Add group')} description={t('A check that chooses a group measures over every path in it, also over paths added to the group later.')} onClose={onClose}>
      <form class="space-y-4" aria-label={t('Add group')} onSubmit={save} noValidate>
        <Field label={t('Group name')}><input class={inputClass} type="text" value={name} placeholder={t('Uplinks')} onInput={(e) => setName(e.currentTarget.value)} autofocus /></Field>
        <fieldset>
          <legend class="mb-2 text-sm font-medium">{t('Paths in the group')}</legend>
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

/** The paths page: every way the checks can measure, and the groups that bundle them. */
export function Paths() {
  const app = useApp()
  const [paths, setPaths] = useState<Path[]>([])
  const [groups, setGroups] = useState<PathGroup[]>([])
  const [error, setError] = useState<unknown>(null)
  const [issued, setIssued] = useState<IssuedToken | null>(null)
  const [adding, setAdding] = useState<'path' | 'group' | null>(null)
  const load = useCallback(async () => {
    try {
      const r = await api.paths()
      setPaths(r.paths)
      setGroups(r.groups)
      setError(null)
    } catch (e) { setError(e) }
  }, [])
  useEffect(() => { void load() }, [load])
  const changed = async () => { await load(); await app.reload() }
  return (
    <Page>
      <PageHeader title={t('Paths')}
        description={t('A check can measure its host over several paths at once: from the server, over another uplink of the server, or from an agent at another place. Each path gets its own line in the graph and its own alarms.')}
        actions={<Button variant="default" onClick={() => setAdding('path')}><Icon name="plus" />{t('Add path')}</Button>} />
      <div class="space-y-8">
        <Alert error={error} />
        {issued && <AgentSetupPanel issued={issued} onDone={() => setIssued(null)} />}
        <ul class="divide-y rounded-xl border bg-card shadow-xs" aria-label={t('Paths')}>
          {paths.map((p) => <PathRow key={`${p.id}-${p.name}-${p.sourceAddress}-${p.usage}`} path={p} onChanged={changed} onIssued={setIssued} />)}
        </ul>
        <section aria-labelledby="path-groups">
          <SectionTitle id="path-groups" actions={<Button size="sm" onClick={() => setAdding('group')}><Icon name="plus" />{t('Add group')}</Button>}>{t('Path groups')}</SectionTitle>
          <p class="mb-3 text-muted-foreground">{t('A check that chooses a group measures over every path in it, also over paths added to the group later.')}</p>
          {groups.length === 0
            ? <Empty title={t('No group yet.')} body={t('A group bundles paths, for example both uplinks of the server, so a check can choose them in one tick.')} />
            : <div class="grid gap-3 md:grid-cols-2">{groups.map((g) => <GroupRow key={g.id} group={g} paths={paths} onChanged={changed} />)}</div>}
        </section>
      </div>
      {adding === 'path' && <AddPath onClose={() => setAdding(null)} onAdded={changed} onIssued={setIssued} />}
      {adding === 'group' && <AddGroup paths={paths} onClose={() => setAdding(null)} onAdded={changed} />}
    </Page>
  )
}
