import { useCallback, useEffect, useState } from 'preact/hooks'
import { api, type SeriesResponse, type Target } from '../api'
import { Alert } from '../components/Alert'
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
import { pathOf, useApp } from '../state'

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
  const rename = async () => {
    const name = prompt(t('New name'), target.name)
    if (!name || name === target.name) return
    try { await api.patchTarget(target.id, { name }); await app.reload() } catch (e) { setError(e) }
  }
  const move = async () => {
    const options = app.targets.filter((x) => x.kind === 'folder' && x.id !== target.id)
    const list = [t('0 = top level'), ...options.map((f) => `${f.id} = ${pathOf(app.targets, f.id)}`)].join('\n')
    const answer = prompt(`${t('Move into which folder? Enter its number.')}\n${list}`, String(target.parentId))
    if (answer === null) return
    try { await api.patchTarget(target.id, { parentId: Number(answer) }); await app.reload() } catch (e) { setError(e) }
  }
  const remove = async () => {
    const what = target.kind === 'folder' ? t('the folder "{name}" with everything inside', { name: target.name }) : t('"{name}" with all its measurements', { name: target.name })
    if (!confirm(t('Delete {what}? This cannot be undone.', { what }))) return
    try { await api.deleteTarget(target.id); await app.reload(); navigate('/') } catch (e) { setError(e) }
  }
  return (
    <>
      <div class="actions">
        <button type="button" onClick={rename}>{t('Rename')}</button>
        <button type="button" onClick={move}>{t('Move')}</button>
        {target.kind === 'host' && <button type="button" onClick={() => setCloning(true)}>{t('Clone host')}</button>}
        <button type="button" class="danger" onClick={remove}>{t('Delete')}</button>
      </div>
      {cloning && <CloneHost source={target} onClose={() => setCloning(false)} />}
      <Alert error={error} />
    </>
  )
}

function FolderView({ target }: { target: Target }) {
  const app = useApp()
  const kids = app.targets.filter((x) => x.parentId === target.id)
  const below = hostsBelow(app.targets, target.id)
  return (
    <section class="page">
      <header class="page-head">
        <div><p class="crumb">{pathOf(app.targets, target.parentId) || t('Top level')}</p><h1>{target.name}</h1></div>
        <Actions target={target} />
      </header>
      <div class="actions">
        <button type="button" class="primary" onClick={() => app.openAdd(target.id)}>{t('Add endpoint here')}</button>
        <a class="button" href={`/import?folder=${target.id}`} onClick={linkClick}>{t('Import hosts here')}</a>
        {below.length > 1 && <a class="button" href={`/compare?hosts=${below.slice(0, COMPARE_MAX_HOSTS).join(',')}`} onClick={linkClick}>{t('Compare the hosts in this folder')}</a>}
      </div>
      {kids.length === 0 ? <p class="muted">{t('This folder is empty.')}</p> : (
        <ul class="cards">
          {kids.map((k) => <li key={k.id}><a href={`/targets/${k.id}`} onClick={linkClick}>{k.name}<span class="muted small">{k.kind === 'folder' ? t('Folder') : k.address}</span></a></li>)}
        </ul>
      )}
      <section class="folder-checks" aria-label={t('Checks for every host in this folder')}>
        <h2>{t('Checks for every host in this folder')}</h2>
        <p class="muted small">{t('Every host in this folder and its subfolders measures these checks with its own address. A host keeps its own check of the same kind and name.')}</p>
        <Checks target={target} selectedId={undefined} from={0} to={0} onSelect={() => undefined} />
        <TargetPaths target={target} />
      </section>
    </section>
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
    <section class="page">
      <header class="page-head">
        <div>
          <p class="crumb">{pathOf(app.targets, target.parentId) || t('Top level')}</p>
          <h1>{target.name}</h1>
          <p class="muted">{target.address} · <span>{check?.enabled ? t('{label} every {n} s', { label: labelOf(check), n: data?.probe?.stepSeconds ?? (check.stepSeconds || stepSeconds) }) : t('No active check')}</span></p>
        </div>
        <Actions target={target} />
      </header>
      <Checks target={target} selectedId={check?.id} from={bounds.from} to={bounds.to} onSelect={(id) => gv.show(gv.view, { extra: { check: String(id) } })} />
      <TargetPaths target={target} />
      <GraphToolbar gv={gv} smokeSwitch={!all}>
        {measured.length > 1 && (
          <label class="inline">{t('Path')}
            <select value={all ? 'all' : String(rowId)} onChange={(e) => choosePath(e.currentTarget.value)}>
              <option value="all">{t('All paths')}</option>
              {measured.map((p) => <option key={p.checkId} value={String(p.checkId)}>{p.name}</option>)}
            </select>
          </label>
        )}
        <a class="button" href={`/compare?hosts=${target.id}`} onClick={linkClick}>{t('Compare with other hosts')}</a>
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
      <Traces targetId={target.id} />
    </section>
  )
}
