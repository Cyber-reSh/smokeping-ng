import { useCallback, useEffect, useState } from 'preact/hooks'
import { api, type CheckTestResult, type IssuedToken, type Path, type PathGroup } from '../api'
import { Alert } from '../components/Alert'
import { resultText } from '../checks'
import { DOCS_URL } from '../defaults'
import { fmtMs } from '../graph/legend'
import { t } from '../i18n'
import { useApp } from '../state'

/** The text of a test round from a source address. */
function testText(source: string, r: CheckTestResult & { address: string }): string {
  return t('From {source} to {address}: {result}', { source: source || t('the server'), address: r.address, result: resultText(r, fmtMs) })
}

/** A text to copy with its button; without a clipboard the browser shows the text to copy by hand. */
function CopyBlock({ text, label }: { text: string; label: string }) {
  const [note, setNote] = useState('')
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(text)
      setNote(t('Copied.'))
    } catch {
      prompt(label, text)
    }
  }
  return (
    <div class="copy-block">
      <pre><code>{text}</code></pre>
      <button type="button" onClick={() => void copy()}>{label}</button>
      {note && <span class="muted small" role="status">{note}</span>}
    </div>
  )
}

/** Shows the token of an agent once, with the commands that set the agent up. */
function AgentSetupPanel({ issued, onDone }: { issued: IssuedToken; onDone: () => void }) {
  const name = issued.path.name
  return (
    <section class="agent-setup" aria-label={t('Set up the agent {name}', { name })}>
      <h2>{t('Set up the agent {name}', { name })}</h2>
      <p>{t('The token is shown only now. Copy it or one of the commands; the server keeps only a fingerprint of it.')}</p>
      <CopyBlock text={issued.token} label={t('Copy the token')} />
      <h3>{t('As a service of a Linux, macOS or Windows machine')}</h3>
      <p class="muted small">{t('Copy the program file spng to the machine, then run:')}</p>
      <CopyBlock text={issued.setup.install} label={t('Copy the install command')} />
      <h3>{t('As a container')}</h3>
      <CopyBlock text={issued.setup.docker} label={t('Copy the container command')} />
      <div class="actions"><button type="button" class="primary" onClick={onDone}>{t('Done')}</button></div>
    </section>
  )
}

/** The form that adds a path: an uplink of the server with its source address, or an agent at another place. */
function AddPath({ onAdded, onIssued }: { onAdded: () => Promise<void>; onIssued: (issued: IssuedToken) => void }) {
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
      setName('')
      setSource('')
      setResult(null)
      await onAdded()
      if (made.token && made.setup) onIssued({ path: made.path, token: made.token, setup: made.setup })
    })
  }
  const test = () => run(async () => { setResult(await api.testPath({ sourceAddress: source.trim() })) })
  return (
    <form class="path-form" aria-label={t('Add path')} onSubmit={save} noValidate>
      <h2>{t('Add path')}</h2>
      <fieldset class="path-kind">
        <legend>{t('Kind')}</legend>
        <label><input type="radio" name="path-kind" checked={kind === 'server'} onChange={() => setKind('server')} />{t('Uplink of this server')}</label>
        <label><input type="radio" name="path-kind" checked={kind === 'agent'} onChange={() => { setKind('agent'); setResult(null) }} />{t('Agent at another place')}</label>
      </fieldset>
      <p class="muted small">{kind === 'agent'
        ? t('An agent is the same program spng on another machine. It asks this server for its checks over HTTPS, measures them from where it stands and delivers the rounds. After adding, the token and the commands that set the agent up are shown once.')
        : <>{t('A path with a source address sends its packets from that address of this machine, so over the uplink that owns it. The operating system must route that address over the uplink.')} <a href={`${DOCS_URL}paths.md`} target="_blank" rel="noopener">{t('The guide to paths shows how.')}</a></>}</p>
      <div class="check-grid">
        <label>{t('Name')}<input type="text" value={name} placeholder={kind === 'agent' ? t('Office') : t('Uplink B')} onInput={(e) => setName(e.currentTarget.value)} /></label>
        {kind === 'server' && <div class="field">
          <label for="path-source">{t('Source address')}</label>
          <input id="path-source" type="text" value={source} spellcheck={false} placeholder="192.0.2.10" aria-describedby="path-source-hint" onInput={(e) => { setSource(e.currentTarget.value); setResult(null) }} />
          <span id="path-source-hint" class="muted small">{t('empty: let the system choose')}</span>
        </div>}
      </div>
      <div class="actions">
        <button type="submit" class="primary" disabled={busy}>{t('Add path')}</button>
        {kind === 'server' && <button type="button" disabled={busy} onClick={test}>{t('Test path')}</button>}
      </div>
      {result && <p class={`test-result ${result.rtts.length ? 'ok' : 'bad'}`} role="status">{testText(source.trim(), result)}</p>}
      <Alert error={error} />
    </form>
  )
}

/** What an agent last told the server: contact, version and its latest problem. */
function AgentState({ path }: { path: Path }) {
  if (!path.hasToken) return <p class="agent-state warn small">{t('No token: no agent can measure this path.')}</p>
  if (!path.lastSeen) return <p class="agent-state muted small">{t('Has not called in yet.')}</p>
  return (
    <p class={`agent-state small${path.offline || path.agentProblem ? ' warn' : ' muted'}`}>
      {path.offline && <><strong>{t('Offline')}</strong>{' · '}</>}
      {t('Last contact {date}', { date: new Date(path.lastSeen).toLocaleString() })}
      {path.agentVersion && <>{' · '}{t('Version {version}', { version: path.agentVersion })}</>}
      {path.agentProblem && <><br />{path.agentProblem}</>}
    </p>
  )
}

/** One path: its name and source address, with editing and deleting. The path Server cannot be deleted. An agent
 * also shows its state, the switch for checks with credentials and its token. */
function PathRow({ path, onChanged, onIssued }: { path: Path; onChanged: () => Promise<void>; onIssued: (issued: IssuedToken) => void }) {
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
  const issue = () => {
    if (path.hasToken && !confirm(t('Issue a new token for "{name}"? The current token stops working, and the agent needs the new one.', { name: path.name }))) return
    void act(async () => onIssued(await api.issueToken(path.id)))
  }
  const revoke = () => {
    if (!confirm(t('Revoke the token of "{name}"? Its agent stops measuring until it gets a new token.', { name: path.name }))) return
    void act(() => api.revokeToken(path.id))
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
            {path.kind === 'agent' && <AgentState path={path} />}
            {path.kind === 'agent' && (
              <label class="small">
                <input type="checkbox" checked={Boolean(path.allowCredentials)} onChange={() => void act(() => api.patchPath(path.id, { allowCredentials: !path.allowCredentials }))} />
                {t('May run checks with credentials')}
              </label>
            )}
          </div>
          <div class="actions">
            <button type="button" onClick={() => setEditing(true)}>{t('Edit')}</button>
            {path.kind === 'agent' && <button type="button" onClick={issue}>{t('Issue a new token')}</button>}
            {path.kind === 'agent' && path.hasToken && <button type="button" onClick={revoke}>{t('Revoke token')}</button>}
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
  const [issued, setIssued] = useState<IssuedToken | null>(null)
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
          <p class="muted">{t('A check can measure its host over several paths at once: from the server, over another uplink of the server, or from an agent at another place. Each path gets its own line in the graph and its own alarms.')}</p>
        </div>
      </header>
      <Alert error={error} />
      <ul class="path-list">
        {paths.map((p) => <PathRow key={`${p.id}-${p.name}-${p.sourceAddress}-${p.usage}`} path={p} onChanged={changed} onIssued={setIssued} />)}
      </ul>
      {issued && <AgentSetupPanel issued={issued} onDone={() => setIssued(null)} />}
      <AddPath onAdded={changed} onIssued={setIssued} />
      <h2>{t('Path groups')}</h2>
      <p class="muted">{t('A check that chooses a group measures over every path in it, also over paths added to the group later.')}</p>
      {groups.length === 0 && <p class="muted">{t('No group yet.')}</p>}
      {groups.map((g) => <GroupRow key={g.id} group={g} paths={paths} onChanged={changed} />)}
      <AddGroup paths={paths} onAdded={changed} />
    </section>
  )
}
