import { useCallback, useEffect, useRef, useState } from 'preact/hooks'
import { api, ApiError, type SeriesResponse, type Target } from '../api'
import { Alert } from '../components/Alert'
import { Icon } from '../components/Icon'
import { GraphToolbar } from '../components/GraphToolbar'
import { Checks } from '../components/Checks'
import { Traces } from '../components/Traces'
import { COMPARE_COLORS, COMPARE_MAX_HOSTS } from '../defaults'
import { CompareGraph } from '../components/CompareGraph'
import { SmokeGraph } from '../components/SmokeGraph'
import { StagePanel } from '../components/StagePanel'
import { colorAt, hostsBelow, type CompareSeries } from '../graph/compare'
import { estimateStepSeconds } from '../graph/math'
import { describeRange } from '../graph/range'
import { labelOf as rangeLabel, useGraphView } from '../graph/useGraphView'
import { labelOf } from '../checks'
import { t, tn } from '../i18n'
import { Button, buttonClass, cn } from '../ui/Button'
import { Empty, Tabs, TONE_TEXT } from '../ui/Controls'
import { Dialog } from '../ui/Dialog'
import { Field, confirmAction, inputClass, toast } from '../ui/Feedback'
import { Menu } from '../ui/Menu'
import { Page, PageHeader, SectionTitle } from '../ui/Page'
import { linkClick, navigate } from '../router'
import { CloneHost } from '../components/CloneHost'
import { TargetPlaces } from '../components/TargetPlaces'
import { FolderCard, HostTiles, folderSummary } from '../components/Overview'
import { FolderGlyph, StateBadge, toneOf } from '../components/Tree'
import { detailOf, hostLabel, summarize } from '../status'
import { childrenOf, pathOf, targetKey, targetPath, useApp } from '../state'

export function TargetDetail({ id }: { id: number }) {
  const app = useApp()
  const target = app.targets.find((x) => x.id === id)
  if (!target) {
    return (
      <Page wide>
        <PageHeader title={t('Not found')} />
        <Empty title={t('This item does not exist (any more). Pick another one in the list.')}
          action={<a class={buttonClass('outline')} href="/" onClick={linkClick}>{t('Open the overview')}</a>} />
      </Page>
    )
  }
  // The key gives every item its own page state, so nothing of the previous one shows up.
  return target.kind === 'folder' ? <FolderView key={target.id} target={target} /> : <HostView key={target.id} target={target} />
}

function Actions({ target }: { target: Target }) {
  const app = useApp()
  const [cloning, setCloning] = useState(false)
  const [editing, setEditing] = useState<'rename' | 'move' | null>(null)
  const fail = (e: unknown) => toast(e instanceof ApiError ? e.message : t('The change could not be saved.'), { kind: 'error', detail: e instanceof ApiError ? e.hint : t('Check the connection to the server and try again.') })
  const remove = async () => {
    const hosts = target.kind === 'folder' ? hostsBelow(app.targets, target.id).length : 0
    const ok = await confirmAction(target.kind === 'folder'
      ? {
          title: t('Delete the folder "{name}"?', { name: target.name }),
          body: hosts ? tn(hosts, 'The folder holds {n} host. Both go to the trash and are no longer measured. You can restore them with their measurements.', 'The folder holds {n} hosts. They go to the trash with it and are no longer measured. You can restore them with their measurements.', { n: hosts }) : t('The folder goes to the trash. You can restore it there.'),
          action: t('Move to trash'),
        }
      : { title: t('Delete the host "{name}"?', { name: target.name }), body: t('It goes to the trash and is no longer measured. You can restore it with its checks and measurements.'), action: t('Move to trash') })
    if (!ok) return
    const parent = app.targets.find((x) => x.id === target.parentId)
    try { await api.deleteTarget(target.id); await app.reload(); navigate(parent ? targetPath(parent) : '/'); toast(t('"{name}" is in the trash.', { name: target.name }), { kind: 'ok' }) } catch (e) { fail(e) }
  }
  // One place up or down among the items of the same folder.
  const siblings = childrenOf(app.targets, target.parentId)
  const at = siblings.findIndex((x) => x.id === target.id)
  const shift = async (index: number) => {
    try { await api.patchTarget(target.id, { index }); await app.reload() } catch (e) { fail(e) }
  }
  return (
    <>
      <Menu label={t('More actions for {label}', { label: target.name })} variant="outline" size="icon" items={[
        { label: t('Rename'), icon: 'edit', onSelect: () => setEditing('rename') },
        { label: t('Move'), icon: 'folder', onSelect: () => setEditing('move') },
        { label: t('Move up'), disabled: at <= 0, onSelect: () => void shift(at - 1) },
        { label: t('Move down'), disabled: at < 0 || at >= siblings.length - 1, onSelect: () => void shift(at + 1) },
        target.kind === 'host' && { label: t('Clone host'), icon: 'copy', onSelect: () => setCloning(true) },
        'separator',
        { label: t('Delete'), icon: 'trash', danger: true, onSelect: () => void remove() },
      ]} />
      {cloning && <CloneHost source={target} onClose={() => setCloning(false)} />}
      {editing && <EditTarget target={target} mode={editing} onClose={() => setEditing(null)} />}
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
    <nav aria-label={t('Breadcrumb')} class="mb-1">
      <ol class="flex flex-wrap items-center gap-1 text-xs text-muted-foreground">
        <li><a class="touch-area hover:text-foreground" href="/" onClick={linkClick}>{t('Overview')}</a></li>
        {chain.map((f) => <li key={f.id} class="flex items-center gap-1"><Icon name="right" class="size-3" /><a class="touch-area hover:text-foreground" href={targetPath(f)} onClick={linkClick}>{f.name}</a></li>)}
      </ol>
    </nav>
  )
}

function FolderView({ target }: { target: Target }) {
  const app = useApp()
  const kids = childrenOf(app.targets, target.id)
  const folders = kids.filter((x) => x.kind === 'folder')
  const hosts = kids.filter((x) => x.kind === 'host')
  const below = hostsBelow(app.targets, target.id)
  const inside = folderSummary(app.targets, app.checks, target.id)
  return (
    <Page wide>
      <PageHeader crumbs={<Crumbs target={target} />} title={target.name} mark={<FolderGlyph state={inside.state} ground="bg-background" />}
        description={<>
          {tn(below.length, '{n} host in this folder and below', '{n} hosts in this folder and below', { n: below.length })}
          {inside.parts.map((p) => <span key={p.state}> · <span class={TONE_TEXT[toneOf(p.state)]}>{p.text}</span></span>)}
        </>}
        actions={<>
          {below.length > 1 && <a class={buttonClass('outline')} href={`/compare?hosts=${below.slice(0, COMPARE_MAX_HOSTS).map((id) => targetKey(app.targets.find((x) => x.id === id) ?? { id })).join(',')}`} onClick={linkClick}><Icon name="compare" />{t('Compare hosts')}</a>}
          <Menu label={t('Add')} icon="plus" variant="default" text={t('Add')} align="end" items={[
            { label: t('Add endpoint here'), icon: 'plus', onSelect: () => app.openAdd(target.id) },
            { label: t('New subfolder'), icon: 'folder', onSelect: () => app.openNewFolder(target.id) },
            { label: t('Import hosts here'), icon: 'import', onSelect: () => navigate(`/import?folder=${target.id}`) },
          ]} />
          <Actions target={target} />
        </>} />
      {kids.length === 0 && (
        <div class="flex flex-col items-center gap-3 rounded-xl border border-dashed px-6 py-10 text-center">
          <p class="font-medium">{t('This folder is empty.')}</p>
          <p class="max-w-prose text-muted-foreground">{t('Add an endpoint, a subfolder or import many hosts at once. Checks below apply to every host that lands here.')}</p>
          <div class="flex flex-wrap justify-center gap-2">
            <Button variant="default" onClick={() => app.openAdd(target.id)}><Icon name="plus" />{t('Add endpoint here')}</Button>
            <Button onClick={() => app.openNewFolder(target.id)}><Icon name="folder" />{t('New subfolder')}</Button>
          </div>
        </div>
      )}
      <div class="space-y-8">
      {folders.length > 0 && (
        <section aria-labelledby="folder-folders">
          <SectionTitle id="folder-folders">{t('Folders')}</SectionTitle>
          <ul class="grid gap-3 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4">{folders.map((f) => <FolderCard key={f.id} folder={f} />)}</ul>
        </section>
      )}
      {hosts.length > 0 && (
        <section aria-labelledby="folder-hosts">
          <SectionTitle id="folder-hosts">{t('Hosts')}</SectionTitle>
          <HostTiles hosts={hosts} label={t('Hosts in {name}', { name: target.name })} />
        </section>
      )}
      </div>
      <section aria-label={t('Checks for every host in this folder')} class="mt-10 rounded-xl border bg-card p-5">
        <h2 class="font-semibold">{t('Checks for every host in this folder')}</h2>
        <p class="mt-1 text-muted-foreground">{t('Every host in this folder and its subfolders measures these checks with its own address. A host keeps its own check of the same kind and name.')}</p>
        <div class="mt-4"><Checks target={target} selectedId={undefined} from={0} to={0} onSelect={() => undefined} /></div>
        <TargetPlaces target={target} />
      </section>
    </Page>
  )
}

/** Rename a host or folder, or move it into another folder. */
function EditTarget({ target, mode, onClose }: { target: Target; mode: 'rename' | 'move'; onClose: () => void }) {
  const app = useApp()
  const [name, setName] = useState(target.name)
  const [parent, setParent] = useState(target.parentId)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<unknown>(null)
  // A folder cannot move into itself or one of its own subfolders.
  const inside = (id: number): boolean => {
    for (let cur = app.targets.find((x) => x.id === id); cur; cur = app.targets.find((x) => x.id === cur!.parentId)) if (cur.id === target.id) return true
    return false
  }
  const folders = app.targets.filter((x) => x.kind === 'folder' && !inside(x.id))
  const save = async () => {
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
    <Dialog title={title} onClose={onClose} onSubmit={() => void save()}
      footer={<>
        <Button onClick={onClose}>{t('Cancel')}</Button>
        <Button type="submit" variant="default" disabled={busy}>{busy ? t('Saving…') : mode === 'rename' ? t('Rename') : t('Move')}</Button>
      </>}>
      {mode === 'rename' ? (
        <Field label={t('Name')}><input class={inputClass} value={name} onInput={(e) => setName(e.currentTarget.value)} autofocus required /></Field>
      ) : (
        <Field label={t('Folder')} help={t('A folder moves with everything inside it.')}>
          <select class={inputClass} value={parent} onChange={(e) => setParent(Number(e.currentTarget.value))} autofocus>
            <option value={0}>{t('Top level')}</option>
            {folders.map((f) => <option key={f.id} value={f.id}>{pathOf(app.targets, f.id)}</option>)}
          </select>
        </Field>
      )}
      <div class="mt-3"><Alert error={error} /></div>
    </Dialog>
  )
}

function HostView({ target }: { target: Target }) {
  const app = useApp()
  const here = targetPath(target)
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

  const asked = useRef(0) // the newest request; older answers are dropped
  const load = useCallback(async () => {
    const mine = ++asked.current
    const from = new Date(bounds.from).toISOString()
    const to = new Date(bounds.to).toISOString()
    const points = Math.min(2000, Math.round(window.innerWidth))
    try {
      if (all) {
        const rows = await Promise.all(measured.map(async (p) => [p.checkId, await api.series(target.id, from, to, points, p.checkId)] as const))
        if (mine === asked.current) setMany(Object.fromEntries(rows))
      } else {
        const series = await api.series(target.id, from, to, points, rowId)
        if (mine === asked.current) setData(series)
      }
      if (mine === asked.current) setError(null)
    } catch (e) {
      if (mine === asked.current) setError(e)
    }
    // rowKey stands for the rows that are drawn
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [target.id, bounds, rowKey])

  // A link to one trace, as in a notification, opens the traces.
  // the tab was called paths before it was named Measured from; old links keep working
  const tabParam = gv.params.get('tab') === 'paths' ? 'places' : gv.params.get('tab')
  const tab = HOST_TABS.find((x) => x === tabParam) ?? (gv.params.get('trace') ? 'traces' : 'graph')
  // A tab other than the graph sits in the address with the view, so a link opens the same tab.
  const openTab = (id: string) => {
    const q = new URLSearchParams(location.search)
    if (id === 'graph') q.delete('tab')
    else q.set('tab', id)
    const s = q.toString()
    navigate(`${here}${s ? `?${s}` : ''}`)
  }

  useEffect(() => { setData(null); setMany({}) }, [target.id, rowKey])
  useEffect(() => { if (tab === 'graph') void load() }, [load, tab])
  const series: CompareSeries[] = all ? measured.map((p, i) => {
    const points = many[p.checkId]?.points ?? []
    return {
      id: p.checkId, name: p.name, color: colorAt(i, COMPARE_COLORS), points,
      stepMs: estimateStepSeconds(points, many[p.checkId]?.bucketSeconds || check?.stepSeconds || 30) * 1000,
      visible: !hidden.includes(p.checkId),
      href: `${here}?check=${check?.id ?? ''}&path=${p.checkId}`,
    }
  }) : []

  const stepSeconds = estimateStepSeconds(data?.points ?? [], data?.bucketSeconds || check?.stepSeconds || 30)
  const heading = describeRange(view, (id) => t('Last {range}', { range: t(rangeLabel(id)) }), (ms) => new Date(ms).toLocaleString())
  const step = check?.stepSeconds || app.stepSeconds
  const select = cn(inputClass, 'h-8 w-auto py-0 pr-8 text-[13px]')
  const toolbar = (
    <GraphToolbar gv={gv} heading={heading}>
      {hostChecks.length > 1 && (
        <label class="flex items-center gap-2 text-[13px] text-muted-foreground">{t('Check')}
          <select class={select} value={String(check?.id ?? '')} onChange={(e) => gv.show(gv.view, { extra: { check: e.currentTarget.value } })}>
            {hostChecks.map((c) => <option key={c.id} value={String(c.id)}>{labelOf(c)}</option>)}
          </select>
        </label>
      )}
      {measured.length > 1 && picked && (
        <a class={buttonClass('outline', 'sm')} href={`${here}?check=${check?.id ?? ''}`} onClick={linkClick}>{t('All places')}</a>
      )}
    </GraphToolbar>
  )
  const tabs = [
    { id: 'graph', label: t('Graph') },
    { id: 'checks', label: t('Checks'), count: hostChecks.length },
    { id: 'places', label: t('Measured from') },
    { id: 'traces', label: t('Traces') },
  ]
  return (
    <Page wide>
      <PageHeader crumbs={<Crumbs target={target} />} title={target.name}
        badge={
          <span class="inline-flex" aria-label={hostLabel(summary, step)}><StateBadge state={summary.state} /></span>
        }
        description={<>{summary.main && summary.state !== 'off' && summary.state !== 'ok' && <span class={TONE_TEXT[toneOf(summary.state)]}>{detailOf(summary.state, summary.main.row, step)} · </span>}{target.address} · <span>{check?.enabled ? t('{label} every {n} s', { label: labelOf(check), n: data?.probe?.stepSeconds ?? step }) : t('No active check')}</span></>}
        actions={<>
          <a class={buttonClass('outline')} href={`/compare?hosts=${targetKey(target)}`} onClick={linkClick} aria-label={t('Compare with other hosts')}><Icon name="compare" />{t('Compare')}</a>
          <Actions target={target} />
        </>}>
        <Tabs id={`host-${target.id}`} label={t('Sections of {name}', { name: target.name })} tabs={tabs} value={tab} onChange={openTab} />
      </PageHeader>
      <div role="tabpanel" id={`host-${target.id}-panel`} aria-labelledby={`host-${target.id}-${tab}`} class="space-y-4">
        {tab === 'graph' && <>
          {data?.lastError && <Alert error={t('The last measurement could not run: {reason}', { reason: data.lastError })} kind="warning" />}
          {data?.notice && <Alert error={data.notice} kind="warning" />}
          <Alert error={error} />
          {all ? (
            <CompareGraph toolbar={toolbar} series={series} from={bounds.from} to={bounds.to} logScale={log} rangeText={heading} paths smoke={smoke}
              onToggle={(id) => setHidden(hidden.includes(id) ? hidden.filter((x) => x !== id) : [...hidden, id])}
              onZoom={(from, to) => show({ from, to })} onZoomBy={gv.zoomBy} onPan={gv.pan} onReset={gv.reset} />
          ) : <SmokeGraph
            toolbar={toolbar}
            title={[target.name, check && check.kind !== 'icmp' ? labelOf(check) : '', measured.length > 1 && picked ? t('via {place}', { place: picked.name }) : ''].filter(Boolean).join(' ')}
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
          {!all && check && <StagePanel checkId={data?.checkId ?? check.id} kind={check.kind} from={bounds.from} to={bounds.to} />}
        </>}
        {tab === 'checks' && <Checks target={target} selectedId={check?.id} from={bounds.from} to={bounds.to} onSelect={(id) => gv.show(gv.view, { extra: { check: String(id) } })} />}
        {tab === 'places' && <TargetPlaces framed target={target} empty={
          <Empty title={t('This host is measured from the server only.')}
            body={t('Add a satellite or an uplink on the page Satellites to measure it from a second place as well.')}
            action={<a class={buttonClass('outline')} href="/satellites" onClick={linkClick}>{t('Open satellites')}</a>} />
        } />}
        {tab === 'traces' && <Traces targetId={target.id} />}
      </div>
    </Page>
  )
}

const HOST_TABS = ['graph', 'checks', 'places', 'traces'] as const
