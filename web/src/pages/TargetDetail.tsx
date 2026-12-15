import { useCallback, useEffect, useState } from 'preact/hooks'
import { api, type SeriesResponse, type Target } from '../api'
import { Alert } from '../components/Alert'
import { GraphToolbar } from '../components/GraphToolbar'
import { PingSettings } from '../components/PingSettings'
import { Traces } from '../components/Traces'
import { COMPARE_MAX_HOSTS } from '../defaults'
import { SmokeGraph } from '../components/SmokeGraph'
import { hostsBelow } from '../graph/compare'
import { estimateStepSeconds } from '../graph/math'
import { describeRange } from '../graph/range'
import { labelOf, useGraphView } from '../graph/useGraphView'
import { t } from '../i18n'
import { linkClick, navigate } from '../router'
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
        <button type="button" class="danger" onClick={remove}>{t('Delete')}</button>
      </div>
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
    </section>
  )
}

function HostView({ target }: { target: Target }) {
  const app = useApp()
  const here = `/targets/${target.id}`
  const gv = useGraphView(here)
  const { view, bounds, log, smoke, show } = gv
  const [data, setData] = useState<SeriesResponse | null>(null)
  const [error, setError] = useState<unknown>(null)
  const check = app.checks.find((c) => c.targetId === target.id && c.enabled)

  const load = useCallback(async () => {
    try {
      const r = await api.series(target.id, new Date(bounds.from).toISOString(), new Date(bounds.to).toISOString(), Math.min(2000, Math.round(window.innerWidth)))
      setData(r)
      setError(null)
    } catch (e) {
      setError(e)
    }
  }, [target.id, bounds])

  useEffect(() => { setData(null) }, [target.id])
  useEffect(() => { void load() }, [load])

  const stepSeconds = estimateStepSeconds(data?.points ?? [], data?.bucketSeconds || check?.stepSeconds || 30)
  const heading = describeRange(view, (id) => t('Last {range}', { range: t(labelOf(id)) }), (ms) => new Date(ms).toLocaleString())
  return (
    <section class="page">
      <header class="page-head">
        <div>
          <p class="crumb">{pathOf(app.targets, target.parentId) || t('Top level')}</p>
          <h1>{target.name}</h1>
          <p class="muted">{target.address} · {check ? t('Ping every {n} s', { n: data?.probe?.stepSeconds ?? (check.stepSeconds || stepSeconds) }) : t('No active check')}</p>
        </div>
        <Actions target={target} />
      </header>
      {check && <PingSettings check={check} />}
      <GraphToolbar gv={gv}>
        <a class="button" href={`/compare?hosts=${target.id}`} onClick={linkClick}>{t('Compare with other hosts')}</a>
      </GraphToolbar>
      {data?.lastError && <Alert error={t('The last measurement could not run: {reason}', { reason: data.lastError })} kind="warning" />}
      <Alert error={error} />
      <h2 class="graph-title">{heading}</h2>
      <SmokeGraph
        title={target.name}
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
      />
      <Traces targetId={target.id} />
    </section>
  )
}
