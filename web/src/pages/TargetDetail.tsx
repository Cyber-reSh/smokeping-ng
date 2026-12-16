import { useCallback, useEffect, useRef, useState } from 'preact/hooks'
import { api, type SeriesResponse, type Target } from '../api'
import { Alert } from '../components/Alert'
import { Icon } from '../components/Icon'
import { GraphToolbar } from '../components/GraphToolbar'
import { Checks } from '../components/Checks'
import { Traces } from '../components/Traces'
import { COMPARE_COLORS, COMPARE_MAX_HOSTS } from '../defaults'
import { CompareGraph } from '../components/CompareGraph'
import { SmokeGraph } from '../components/SmokeGraph'
import { colorAt, hostsBelow, type CompareSeries } from '../graph/compare'
import { estimateStepSeconds } from '../graph/math'
import { describeRange } from '../graph/range'
import { labelOf as rangeLabel, useGraphView } from '../graph/useGraphView'
import { labelOf } from '../checks'
import { t } from '../i18n'
import { linkClick, navigate } from '../router'
import { CloneHost } from '../components/CloneHost'
import { TargetPaths } from '../components/TargetPaths'
import { FolderCard, HostLines } from '../components/Overview'
import { StateBadge } from '../components/Tree'
import { detailOf, hostLabel, summarize } from '../status'
import { childrenOf, pathOf, useApp } from '../state'

export function TargetDetail({ id }: { id: number }) {
  const app = useApp()
  const target = app.targets.find((x) => x.id === id)
  if (!target) return <section class="page"><Alert error={t('This item does not exist (any more). Pick another one in the list.')} kind="warning" /></section>
  return target.kind === 'folder' ? <FolderView target={target} /> : <HostView target={target} />
}

function Actions({ target }: { target: Target }) {
  const app = useApp()
  const [error, setError] = useState<unknown>(null)
  const [cloning, setCloning] = useState(false)
  const [editing, setEditing] = useState<'rename' | 'move' | null>(null)
  const remove = async () => {
    const what = target.kind === 'folder' ? t('the folder "{name}" with everything inside', { name: target.name }) : t('"{name}" with all its measurements', { name: target.name })
    if (!confirm(t('Delete {what}? This cannot be undone.', { what }))) return
    try { await api.deleteTarget(target.id); await app.reload(); navigate('/') } catch (e) { setError(e) }
  }
  // One place up or down among the items of the same folder.
  const siblings = childrenOf(app.targets, target.parentId)
  const at = siblings.findIndex((x) => x.id === target.id)
  const shift = async (index: number) => {
    setError(null)
    try { await api.patchTarget(target.id, { index }); await app.reload() } catch (e) { setError(e) }
  }
  const menu = useRef<HTMLDetailsElement>(null)
  // Closes the menu before its action opens a dialog or asks for confirmation.
  const pick = (action: () => void) => () => { if (menu.current) menu.current.open = false; action() }
  return (
    <>
      <details class="menu down" ref={menu}>
        <summary aria-label={t('More actions for {label}', { label: target.name })} title={t('More actions')}><Icon name="more" /></summary>
        <div class="menu-items">
          <button type="button" onClick={pick(() => setEditing('rename'))}>{t('Rename')}</button>
          <button type="button" onClick={pick(() => setEditing('move'))}>{t('Move')}</button>
          <button type="button" disabled={at <= 0} onClick={pick(() => void shift(at - 1))}>{t('Move up')}</button>
          <button type="button" disabled={at < 0 || at >= siblings.length - 1} onClick={pick(() => void shift(at + 1))}>{t('Move down')}</button>
          {target.kind === 'host' && <button type="button" onClick={pick(() => setCloning(true))}>{t('Clone host')}</button>}
          <button type="button" class="danger" onClick={pick(() => void remove())}>{t('Delete')}</button>
        </div>
      </details>
      {cloning && <CloneHost source={target} onClose={() => setCloning(false)} />}
      {editing && <EditTarget target={target} mode={editing} onClose={() => setEditing(null)} />}
      <Alert error={error} />
    </>
  )
}

/** Where an item sits: links to the overview and to each folder above it. */
function Crumbs({ target }: { target: Target }) {
  const app = useApp()
  const byId = new Map(app.targets.map((x) => [x.id, x]))
  const chain: Target[] = []
  for (let cur = byId.get(target.parentId); cur; cur = cur.parentId ? byId.get(cur.parentId) : undefined) chain.unshift(cur)
  return (
    <nav class="crumbs" aria-label={t('Breadcrumb')}>
      <ol>
        <li><a href="/" onClick={linkClick}>{t('Overview')}</a></li>
        {chain.map((f) => <li key={f.id}><a href={`/targets/${f.id}`} onClick={linkClick}>{f.name}</a></li>)}
      </ol>
    </nav>
  )
}

function FolderView({ target }: { target: Target }) {
  const app = useApp()
  const kids = app.targets.filter((x) => x.parentId === target.id)
  const folders = kids.filter((x) => x.kind === 'folder')
  const hosts = kids.filter((x) => x.kind === 'host')
  const below = hostsBelow(app.targets, target.id)
  return (
    <section class="page page-wide">
      <header class="page-head">
        <div><Crumbs target={target} /><h1>{target.name}</h1></div>
        <div class="head-actions">
        {below.length > 1 && <a class="button" href={`/compare?hosts=${below.slice(0, COMPARE_MAX_HOSTS).join(',')}`} onClick={linkClick}>{t('Compare the hosts in this folder')}</a>}
        <a class="button" href={`/import?folder=${target.id}`} onClick={linkClick}>{t('Import hosts here')}</a>
        <button type="button" onClick={() => app.openNewFolder(target.id)}><Icon name="folder" />{t('New subfolder')}</button>
        <button type="button" class="primary" onClick={() => app.openAdd(target.id)}>{t('Add endpoint here')}</button>
        <Actions target={target} />
        </div>
      </header>
      {kids.length === 0 && <p class="muted">{t('This folder is empty.')}</p>}
      {folders.length > 0 && <><h2 class="section-title first">{t('Folders')}</h2><ul class="folder-cards">{folders.map((f) => <FolderCard key={f.id} folder={f} />)}</ul></>}
      {hosts.length > 0 && <><h2 class={`section-title${folders.length ? '' : ' first'}`}>{t('Hosts')}</h2><HostLines hosts={hosts} label={t('Hosts in {name}', { name: target.name })} /></>}
      <section class="folder-checks" aria-label={t('Checks for every host in this folder')}>
        <h2>{t('Checks for every host in this folder')}</h2>
        <p class="muted small">{t('Every host in this folder and its subfolders measures these checks with its own address. A host keeps its own check of the same kind and name.')}</p>
        <Checks target={target} selectedId={undefined} from={0} to={0} onSelect={() => undefined} />
        <TargetPaths target={target} />
      </section>
    </section>
  )
}

/** Rename a host or folder, or move it into another folder. */
function EditTarget({ target, mode, onClose }: { target: Target; mode: 'rename' | 'move'; onClose: () => void }) {
  const app = useApp()
  const dialog = useRef<HTMLDialogElement>(null)
  const [name, setName] = useState(target.name)
  const [parent, setParent] = useState(target.parentId)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<unknown>(null)
  useEffect(() => {
    const d = dialog.current
    if (d && !d.open) d.showModal()
  }, [])
  // A folder cannot move into itself or one of its own subfolders.
  const inside = (id: number): boolean => {
    for (let cur = app.targets.find((x) => x.id === id); cur; cur = app.targets.find((x) => x.id === cur!.parentId)) if (cur.id === target.id) return true
    return false
  }
  const folders = app.targets.filter((x) => x.kind === 'folder' && !inside(x.id))
  const save = async (e: Event) => {
    e.preventDefault()
    const patch = mode === 'rename' ? { name: name.trim() } : { parentId: parent }
    if (mode === 'rename' && (!patch.name || patch.name === target.name)) return onClose()
    if (mode === 'move' && parent === target.parentId) return onClose()
    setBusy(true)
    setError(null)
    try {
      await api.patchTarget(target.id, patch)
      await app.reload()
      onClose()
    } catch (err) {
      setError(err)
    } finally {
      setBusy(false)
    }
  }
  const title = mode === 'rename' ? t('Rename {name}', { name: target.name }) : t('Move {name}', { name: target.name })
  return (
    <dialog ref={dialog} class="dialog" onClose={onClose} aria-labelledby="edit-title">
      <form onSubmit={save} class="stack">
        <h2 id="edit-title">{title}</h2>
        {mode === 'rename' ? (
          <label>{t('Name')}<input value={name} onInput={(e) => setName(e.currentTarget.value)} autofocus required /></label>
        ) : (
          <label>
            {t('Folder')}
            <select value={parent} onChange={(e) => setParent(Number(e.currentTarget.value))} autofocus>
              <option value={0}>{t('Top level')}</option>
              {folders.map((f) => <option key={f.id} value={f.id}>{pathOf(app.targets, f.id)}</option>)}
            </select>
          </label>
        )}
        <Alert error={error} />
        <div class="dialog-actions">
          <button type="button" onClick={onClose}>{t('Cancel')}</button>
          <button type="submit" class="primary" disabled={busy}>{busy ? t('Saving…') : mode === 'rename' ? t('Rename') : t('Move')}</button>
        </div>
      </form>
    </dialog>
  )
}

function HostView({ target }: { target: Target }) {
  const app = useApp()
  const here = `/targets/${target.id}`
  const gv = useGraphView(here, ['check', 'path'])
  const { view, bounds, log, smoke, show } = gv
  const [data, setData] = useState<SeriesResponse | null>(null)
  const [many, setMany] = useState<Record<number, SeriesResponse>>({})
  const [hidden, setHidden] = useState<number[]>([])
  const [error, setError] = useState<unknown>(null)
  const hostChecks = app.checks.filter((c) => c.targetId === target.id)
  const summary = summarize(app.checks, target.id)
  // the check named in the address, else the first active one, else any
  const named = Number(gv.params.get('check'))
  const check = hostChecks.find((c) => c.id === named) ?? hostChecks.find((c) => c.enabled) ?? hostChecks[0]
  // A check over two or more paths shows them all in one graph, or one of them when ?path= names its row.
  const measured = check?.paths ?? []
  const picked = measured.find((p) => String(p.checkId) === gv.params.get('path'))
  const all = measured.length > 1 && !picked
  const rowId = picked?.checkId ?? measured[0]?.checkId ?? check?.id
  const rowKey = all ? measured.map((p) => p.checkId).join(',') : String(rowId)

  const load = useCallback(async () => {
    const from = new Date(bounds.from).toISOString()
    const to = new Date(bounds.to).toISOString()
    const points = Math.min(2000, Math.round(window.innerWidth))
    try {
      if (all) {
        const rows = await Promise.all(measured.map(async (p) => [p.checkId, await api.series(target.id, from, to, points, p.checkId)] as const))
        setMany(Object.fromEntries(rows))
      } else {
        setData(await api.series(target.id, from, to, points, rowId))
      }
      setError(null)
    } catch (e) {
      setError(e)
    }
    // rowKey stands for the rows that are drawn
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [target.id, bounds, rowKey])

  useEffect(() => { setData(null); setMany({}) }, [target.id, rowKey])
  useEffect(() => { void load() }, [load])
  const series: CompareSeries[] = all ? measured.map((p, i) => {
    const points = many[p.checkId]?.points ?? []
    return {
      id: p.checkId, name: p.name, color: colorAt(i, COMPARE_COLORS), points,
      stepMs: estimateStepSeconds(points, many[p.checkId]?.bucketSeconds || check?.stepSeconds || 30) * 1000,
      visible: !hidden.includes(p.checkId),
      href: `${here}?check=${check?.id ?? ''}&path=${p.checkId}`,
    }
  }) : []
  const choosePath = (value: string) => gv.show(gv.view, { extra: { check: String(check?.id ?? ''), ...(value === 'all' ? {} : { path: value }) } })

  const stepSeconds = estimateStepSeconds(data?.points ?? [], data?.bucketSeconds || check?.stepSeconds || 30)
  const heading = describeRange(view, (id) => t('Last {range}', { range: t(rangeLabel(id)) }), (ms) => new Date(ms).toLocaleString())
  return (
    <section class="page page-wide">
      <header class="page-head">
        <div>
          <Crumbs target={target} />
          <h1>{target.name}</h1>
          <p class="muted">{target.address} · <span>{check?.enabled ? t('{label} every {n} s', { label: labelOf(check), n: data?.probe?.stepSeconds ?? (check.stepSeconds || stepSeconds) }) : t('No active check')}</span></p>
        </div>
        <div class="head-actions">
          <a class="button" href={`/compare?hosts=${target.id}`} onClick={linkClick}>{t('Compare with other hosts')}</a>
          <Actions target={target} />
        </div>
      </header>
      <p class={`host-state state-${summary.state}`} aria-label={hostLabel(summary, check?.stepSeconds || app.stepSeconds)}>
        <StateBadge state={summary.state} />
        {summary.main && summary.state !== 'off' && <span class="muted">{detailOf(summary.state, summary.main.row, check?.stepSeconds || app.stepSeconds)}</span>}
      </p>
      <GraphToolbar gv={gv} smokeSwitch={!all}>
        {measured.length > 1 && (
          <label class="inline">{t('Path')}
            <select value={all ? 'all' : String(rowId)} onChange={(e) => choosePath(e.currentTarget.value)}>
              <option value="all">{t('All paths')}</option>
              {measured.map((p) => <option key={p.checkId} value={String(p.checkId)}>{p.name}</option>)}
            </select>
          </label>
        )}
      </GraphToolbar>
      {data?.lastError && <Alert error={t('The last measurement could not run: {reason}', { reason: data.lastError })} kind="warning" />}
      <Alert error={error} />
      <h2 class="graph-title">{heading}</h2>
      {all ? (
        <CompareGraph
          series={series}
          from={bounds.from}
          to={bounds.to}
          logScale={log}
          rangeText={heading}
          paths
          onToggle={(id) => setHidden(hidden.includes(id) ? hidden.filter((x) => x !== id) : [...hidden, id])}
          onZoom={(from, to) => show({ from, to })}
          onZoomBy={gv.zoomBy}
          onPan={gv.pan}
          onReset={gv.reset}
        />
      ) : <SmokeGraph
        title={[target.name, check && check.kind !== 'icmp' ? labelOf(check) : '', measured.length > 1 && picked ? t('via {path}', { path: picked.name }) : ''].filter(Boolean).join(' ')}
        rangeText={heading}
        points={data?.points ?? []}
        from={bounds.from}
        to={bounds.to}
        stepSeconds={stepSeconds}
        lossSteps={app.lossSteps}
        probe={data?.probe}
        logScale={log}
        showSmoke={smoke}
        onZoom={(from, to) => show({ from, to })}
        onZoomBy={gv.zoomBy}
        onPan={gv.pan}
        onReset={gv.reset}
      />}
      <h2 class="section-title">{t('Checks')}</h2>
      <Checks target={target} selectedId={check?.id} from={bounds.from} to={bounds.to} onSelect={(id) => gv.show(gv.view, { extra: { check: String(id) } })} />
      <TargetPaths target={target} />
      <Traces targetId={target.id} />
    </section>
  )
}
