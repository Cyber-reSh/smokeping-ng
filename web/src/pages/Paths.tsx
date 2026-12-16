import { useCallback, useEffect, useState } from 'preact/hooks'
import { api, type CheckTestResult, type Path, type PathGroup } from '../api'
import { Alert } from '../components/Alert'
import { resultText } from '../checks'
import { fmtMs } from '../graph/legend'
import { t } from '../i18n'
import { useApp } from '../state'

/** The text of a test round from a source address. */
function testText(source: string, r: CheckTestResult & { address: string }): string {
  return t('From {source} to {address}: {result}', { source: source || t('the server'), address: r.address, result: resultText(r, fmtMs) })
}

/** The form that adds a path: a name and the source address of its uplink, with a test round before saving. */
function AddPath({ onAdded }: { onAdded: () => Promise<void> }) {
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
      await api.createPath({ name: name.trim(), sourceAddress: source.trim() })
      setName('')
      setSource('')
      setResult(null)
      await onAdded()
    })
  }
  const test = () => run(async () => { setResult(await api.testPath({ sourceAddress: source.trim() })) })
  return (
    <form class="path-form" aria-label={t('Add path')} onSubmit={save} noValidate>
      <h2>{t('Add path')}</h2>
      <p class="muted small">{t('A path with a source address sends its packets from that address of this machine, so over the uplink that owns it. The operating system must route that address over the uplink; docs/paths.md shows how.')}</p>
      <div class="check-grid">
        <label>{t('Name')}<input type="text" value={name} placeholder={t('Uplink B')} onInput={(e) => setName(e.currentTarget.value)} /></label>
        <div class="field">
          <label for="path-source">{t('Source address')}</label>
          <input id="path-source" type="text" value={source} spellcheck={false} placeholder="192.0.2.10" aria-describedby="path-source-hint" onInput={(e) => { setSource(e.currentTarget.value); setResult(null) }} />
          <span id="path-source-hint" class="muted small">{t('empty: let the system choose')}</span>
        </div>
      </div>
      <div class="actions">
        <button type="submit" class="primary" disabled={busy}>{t('Add path')}</button>
        <button type="button" disabled={busy} onClick={test}>{t('Test path')}</button>
      </div>
      {result && <p class={`test-result ${result.rtts.length ? 'ok' : 'bad'}`} role="status">{testText(source.trim(), result)}</p>}
      <Alert error={error} />
    </form>
  )
}

/** One path: its name and source address, with editing and deleting. The path Server cannot be deleted. */
function PathRow({ path, onChanged }: { path: Path; onChanged: () => Promise<void> }) {
  const [editing, setEditing] = useState(false)
  const [name, setName] = useState(path.name)
  const [source, setSource] = useState(path.sourceAddress)
  const [error, setError] = useState<unknown>(null)
  const act = async (work: () => Promise<unknown>) => {
    setError(null)
    try { await work(); await onChanged() } catch (e) { setError(e) }
  }
  const save = (e: Event) => {
    e.preventDefault()
    void act(async () => { await api.patchPath(path.id, { name: name.trim(), sourceAddress: source.trim() }); setEditing(false) })
  }
  const remove = () => {
    const question = path.usage > 0
      ? t('Delete the path "{name}"? It measures {count} checks; their measurements over this path are deleted too. This cannot be undone.', { name: path.name, count: path.usage })
      : t('Delete the path "{name}"?', { name: path.name })
    if (!confirm(question)) return
    void act(() => api.deletePath(path.id, path.usage > 0))
  }
  return (
    <li class="path-row" aria-label={path.name}>
      {editing ? (
        <form class="path-edit" aria-label={t('Edit {name}', { name: path.name })} onSubmit={save} noValidate>
          <label>{t('Name')}<input type="text" value={name} onInput={(e) => setName(e.currentTarget.value)} /></label>
          {path.kind === 'server' && <label>{t('Source address')}<input type="text" value={source} spellcheck={false} placeholder="192.0.2.10" onInput={(e) => setSource(e.currentTarget.value)} /></label>}
          <div class="actions">
            <button type="submit" class="primary">{t('Save')}</button>
            <button type="button" onClick={() => { setEditing(false); setName(path.name); setSource(path.sourceAddress) }}>{t('Cancel')}</button>
          </div>
        </form>
      ) : (
        <>
          <div>
            <strong>{path.name}</strong>
            <p class="muted small">
              {path.kind === 'agent' ? t('Measured by an agent') : path.sourceAddress ? t('From {address}', { address: path.sourceAddress }) : t('From the own address of the server')}
              {' · '}{t('{count} checks', { count: path.usage })}
            </p>
          </div>
          <div class="actions">
            <button type="button" onClick={() => setEditing(true)}>{t('Edit')}</button>
            {path.id !== 1 && <button type="button" class="danger" onClick={remove}>{t('Delete')}</button>}
          </div>
        </>
      )}
      <Alert error={error} />
    </li>
  )
}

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
  const remove = () => {
    if (!confirm(t('Delete the group "{name}"? Checks that chose it keep their single paths.', { name: group.name }))) return
    void act(() => api.deletePathGroup(group.id))
  }
  return (
    <fieldset class="path-group" aria-label={group.name}>
      <legend>{group.name}</legend>
      <ul class="tick-list">
        {paths.map((p) => (
          <li key={p.id}><label><input type="checkbox" checked={group.members.includes(p.id)} onChange={() => toggle(p.id)} />{p.name}</label></li>
        ))}
      </ul>
      <div class="actions"><button type="button" class="danger" onClick={remove}>{t('Delete group')}</button></div>
      <Alert error={error} />
    </fieldset>
  )
}

function AddGroup({ paths, onAdded }: { paths: Path[]; onAdded: () => Promise<void> }) {
  const [name, setName] = useState('')
  const [members, setMembers] = useState<number[]>([])
  const [error, setError] = useState<unknown>(null)
  const save = async (e: Event) => {
    e.preventDefault()
    setError(null)
    try {
      await api.createPathGroup({ name: name.trim(), members })
      setName('')
      setMembers([])
      await onAdded()
    } catch (err) { setError(err) }
  }
  return (
    <form class="path-form" aria-label={t('Add group')} onSubmit={save} noValidate>
      <label>{t('Group name')}<input type="text" value={name} placeholder={t('Uplinks')} onInput={(e) => setName(e.currentTarget.value)} /></label>
      <ul class="tick-list">
        {paths.map((p) => (
          <li key={p.id}><label><input type="checkbox" checked={members.includes(p.id)} onChange={() => setMembers(members.includes(p.id) ? members.filter((x) => x !== p.id) : [...members, p.id])} />{p.name}</label></li>
        ))}
      </ul>
      <div class="actions"><button type="submit">{t('Add group')}</button></div>
      <Alert error={error} />
    </form>
  )
}

/** The paths page: every way the checks can measure, and the groups that bundle them. */
export function Paths() {
  const app = useApp()
  const [paths, setPaths] = useState<Path[]>([])
  const [groups, setGroups] = useState<PathGroup[]>([])
  const [error, setError] = useState<unknown>(null)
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
    <section class="page">
      <header class="page-head">
        <div>
          <h1>{t('Paths')}</h1>
          <p class="muted">{t('A check can measure its host over several paths at once: from the server, over another uplink of the server, or later from an agent at another place. Each path gets its own line in the graph and its own alarms.')}</p>
        </div>
      </header>
      <Alert error={error} />
      <ul class="path-list">
        {paths.map((p) => <PathRow key={`${p.id}-${p.name}-${p.sourceAddress}-${p.usage}`} path={p} onChanged={changed} />)}
      </ul>
      <AddPath onAdded={changed} />
      <h2>{t('Path groups')}</h2>
      <p class="muted">{t('A check that chooses a group measures over every path in it, also over paths added to the group later.')}</p>
      {groups.length === 0 && <p class="muted">{t('No group yet.')}</p>}
      {groups.map((g) => <GroupRow key={g.id} group={g} paths={paths} onChanged={changed} />)}
      <AddGroup paths={paths} onAdded={changed} />
    </section>
  )
}
