import { useCallback, useEffect, useMemo, useState } from 'preact/hooks'
import { api, type SeriesResponse, type Target } from '../api'
import { Alert } from '../components/Alert'
import { SmokeGraph } from '../components/SmokeGraph'
import { GRAPH_REFRESH_SECONDS, MAX_SPAN_HOURS, MIN_SPAN_SECONDS, PAN_BUTTON_SHARE, RANGES, ZOOM_FACTOR } from '../defaults'
import { estimateStepSeconds } from '../graph/math'
import { panSpan, readView, viewQuery, zoomSpan, describeRange, type View } from '../graph/range'
import { t } from '../i18n'
import { linkClick, navigate, useSearch } from '../router'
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

const DEFAULT_RANGE = RANGES[0]?.id ?? '3h'
const PRESET_IDS = RANGES.map((r) => r.id)
const hoursOf = (id: string) => RANGES.find((r) => r.id === id)?.hours ?? 3
const labelOf = (id: string) => RANGES.find((r) => r.id === id)?.label ?? id

/** The value of an <input type="datetime-local"> for a time: local time without seconds. */
function localInput(ms: number): string {
  const d = new Date(ms - new Date(ms).getTimezoneOffset() * 60e3)
  return d.toISOString().slice(0, 16)
}

function HostView({ target }: { target: Target }) {
  const app = useApp()
  const search = useSearch()
  const q = useMemo(() => new URLSearchParams(search), [search])
  const view = useMemo(() => readView(q, PRESET_IDS, DEFAULT_RANGE), [q])
  const log = q.get('scale') === 'log'
  const smoke = q.get('smoke') !== 'off'
  const [data, setData] = useState<SeriesResponse | null>(null)
  const [error, setError] = useState<unknown>(null)
  const [tick, setTick] = useState(0)
  const [custom, setCustom] = useState(false)
  const [note, setNote] = useState('')
  const check = app.checks.find((c) => c.targetId === target.id && c.enabled)
  const here = `/targets/${target.id}`

  /** Shows another range, scale or smoke setting by changing the address, so that the link always matches the screen. */
  const show = (v: View, o: { log?: boolean; smoke?: boolean } = {}, replace = false) =>
    navigate(here + viewQuery(v, DEFAULT_RANGE, { log: o.log ?? log, smoke: o.smoke ?? smoke }), replace)

  const bounds = useMemo(() => {
    if ('preset' in view) {
      const to = Date.now()
      return { from: to - hoursOf(view.preset) * 3600e3, to }
    }
    return view
    // tick makes preset ranges slide forward with every refresh
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [view, tick])

  const load = useCallback(async () => {
    try {
      const r = await api.series(target.id, new Date(bounds.from).toISOString(), new Date(bounds.to).toISOString(), Math.min(2000, Math.round(window.innerWidth)))
      setData(r)
      setError(null)
    } catch (e) {
      setError(e)
    }
  }, [target.id, bounds])

  useEffect(() => { setData(null); setCustom(false); setNote('') }, [target.id])
  useEffect(() => { void load() }, [load])
  useEffect(() => {
    if (!('preset' in view) || GRAPH_REFRESH_SECONDS <= 0) return
    const timer = setInterval(() => setTick((n) => n + 1), GRAPH_REFRESH_SECONDS * 1000)
    return () => clearInterval(timer)
  }, [view])

  const minMs = MIN_SPAN_SECONDS * 1000
  const maxMs = MAX_SPAN_HOURS * 3600e3
  const zoomBy = (factor: number, anchor: number) => show(zoomSpan(bounds, factor, anchor, minMs, maxMs))
  const pan = (share: number) => show(panSpan(bounds, share, Date.now()), {}, true)
  const live = 'preset' in view

  const applyCustom = (e: Event) => {
    e.preventDefault()
    const form = e.currentTarget as HTMLFormElement
    const from = new Date((form.elements.namedItem('from') as HTMLInputElement).value).getTime()
    const to = new Date((form.elements.namedItem('to') as HTMLInputElement).value).getTime()
    if (!Number.isFinite(from) || !Number.isFinite(to)) return setNote(t('Enter both a start and an end time.'))
    if (from >= to) return setNote(t('The start must lie before the end. Swap the two times or choose a later end.'))
    if (to - from > maxMs) return setNote(t('The longest range is {days} days. Choose a shorter one.', { days: Math.round(MAX_SPAN_HOURS / 24) }))
    if (to - from < minMs) return setNote(t('The shortest range is {seconds} seconds. Choose a longer one.', { seconds: MIN_SPAN_SECONDS }))
    setNote('')
    setCustom(false)
    show({ from, to })
  }

  const copyLink = async () => {
    try {
      await navigator.clipboard.writeText(location.href)
      setNote(t('The link to this graph is copied. It opens exactly this range.'))
    } catch {
      prompt(t('Copy the link to this graph'), location.href)
    }
  }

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
      <div class="graph-tools">
        <div class="ranges" role="group" aria-label={t('Time range')}>
          {RANGES.map((r) => (
            <button key={r.id} type="button" aria-pressed={'preset' in view && view.preset === r.id} onClick={() => show({ preset: r.id })}>{t(r.label)}</button>
          ))}
          <button type="button" aria-pressed={custom || !live} onClick={() => setCustom(!custom)}>{t('Custom range')}</button>
        </div>
        <div class="tool-group" role="group" aria-label={t('Move and zoom')}>
          <button type="button" onClick={() => pan(-PAN_BUTTON_SHARE)}>{t('◀ Earlier')}</button>
          <button type="button" onClick={() => pan(PAN_BUTTON_SHARE)} disabled={live || bounds.to >= Date.now()}>{t('Later ▶')}</button>
          <button type="button" onClick={() => zoomBy(1 / ZOOM_FACTOR, 0.5)} disabled={bounds.to - bounds.from <= minMs}>{t('Zoom in')}</button>
          <button type="button" onClick={() => zoomBy(ZOOM_FACTOR, 0.5)} disabled={bounds.to - bounds.from >= maxMs}>{t('Zoom out')}</button>
          {!live && <button type="button" onClick={() => show({ preset: DEFAULT_RANGE })}>{t('Back to live')}</button>}
        </div>
        <div class="tool-group" role="group" aria-label={t('Display')}>
          <button type="button" aria-pressed={log} onClick={() => show(view, { log: !log }, true)}>{t('Logarithmic scale')}</button>
          <button type="button" aria-pressed={smoke} onClick={() => show(view, { smoke: !smoke }, true)}>{t('Smoke')}</button>
          <button type="button" onClick={copyLink}>{t('Copy link')}</button>
        </div>
      </div>
      {custom && (
        <form class="custom-range" onSubmit={applyCustom} aria-label={t('Custom range')}>
          <label>{t('From')}<input name="from" type="datetime-local" defaultValue={localInput(bounds.from)} /></label>
          <label>{t('To')}<input name="to" type="datetime-local" defaultValue={localInput(bounds.to)} /></label>
          <button type="submit" class="primary">{t('Show range')}</button>
        </form>
      )}
      {note && <p class="muted" role="status">{note}</p>}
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
        onZoomBy={zoomBy}
        onPan={pan}
        onReset={() => show({ preset: DEFAULT_RANGE })}
      />
    </section>
  )
}
