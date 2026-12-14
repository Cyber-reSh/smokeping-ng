import { useCallback, useEffect, useMemo, useState } from 'preact/hooks'
import { api, type SeriesResponse, type Target } from '../api'
import { Alert } from '../components/Alert'
import { SmokeGraph } from '../components/SmokeGraph'
import { GRAPH_REFRESH_SECONDS, RANGES } from '../defaults'
import { t } from '../i18n'
import { linkClick, navigate } from '../router'
import { pathOf, useApp } from '../state'

type Span = { preset: string } | { from: number; to: number }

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
  return (
    <section class="page">
      <header class="page-head">
        <div><p class="crumb">{pathOf(app.targets, target.parentId) || t('Top level')}</p><h1>{target.name}</h1></div>
        <Actions target={target} />
      </header>
      <button type="button" class="primary" onClick={() => app.openAdd(target.id)}>{t('Add endpoint here')}</button>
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
  const [span, setSpan] = useState<Span>({ preset: RANGES[0]?.id ?? '3h' })
  const [data, setData] = useState<SeriesResponse | null>(null)
  const [error, setError] = useState<unknown>(null)
  const [tick, setTick] = useState(0)
  const check = app.checks.find((c) => c.targetId === target.id && c.enabled)

  const bounds = useMemo(() => {
    if ('preset' in span) {
      const hours = RANGES.find((r) => r.id === span.preset)?.hours ?? 3
      const to = Date.now()
      return { from: to - hours * 3600e3, to }
    }
    return span
    // tick makes preset ranges slide forward with every refresh
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [span, tick])

  const load = useCallback(async () => {
    try {
      const r = await api.series(target.id, new Date(bounds.from).toISOString(), new Date(bounds.to).toISOString(), Math.min(2000, Math.round(window.innerWidth)))
      setData(r)
      setError(null)
    } catch (e) {
      setError(e)
    }
  }, [target.id, bounds])

  useEffect(() => { setData(null); setSpan({ preset: RANGES[0]?.id ?? '3h' }) }, [target.id])
  useEffect(() => { void load() }, [load])
  useEffect(() => {
    if (!('preset' in span) || GRAPH_REFRESH_SECONDS <= 0) return
    const timer = setInterval(() => setTick((n) => n + 1), GRAPH_REFRESH_SECONDS * 1000)
    return () => clearInterval(timer)
  }, [span])

  const stepSeconds = data?.bucketSeconds || check?.stepSeconds || 30
  return (
    <section class="page">
      <header class="page-head">
        <div>
          <p class="crumb">{pathOf(app.targets, target.parentId) || t('Top level')}</p>
          <h1>{target.name}</h1>
          <p class="muted">{target.address} · {check ? t('Ping every {n} s', { n: check.stepSeconds || stepSeconds }) : t('No active check')}</p>
        </div>
        <Actions target={target} />
      </header>
      <div class="ranges" role="group" aria-label={t('Time range')}>
        {RANGES.map((r) => (
          <button key={r.id} type="button" aria-pressed={'preset' in span && span.preset === r.id} onClick={() => setSpan({ preset: r.id })}>{t(r.label)}</button>
        ))}
        {!('preset' in span) && <button type="button" onClick={() => setSpan({ preset: RANGES[0]?.id ?? '3h' })}>{t('Reset zoom')}</button>}
      </div>
      {data?.lastError && <Alert error={t('The last measurement could not run: {reason}', { reason: data.lastError })} kind="warning" />}
      <Alert error={error} />
      <SmokeGraph
        points={data?.points ?? []}
        from={bounds.from}
        to={bounds.to}
        stepSeconds={stepSeconds}
        lossSteps={app.lossSteps}
        onZoom={(from, to) => setSpan({ from, to })}
      />
    </section>
  )
}
