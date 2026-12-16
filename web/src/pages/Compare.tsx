import { useEffect, useMemo, useState } from 'preact/hooks'
import { api, ApiError, type SeriesResponse, type Target } from '../api'
import { Alert } from '../components/Alert'
import { CompareGraph } from '../components/CompareGraph'
import { GraphToolbar } from '../components/GraphToolbar'
import { COMPARE_COLORS, COMPARE_MAX_HOSTS } from '../defaults'
import { colorAt, parseHosts, type CompareSeries } from '../graph/compare'
import { estimateStepSeconds } from '../graph/math'
import { describeRange } from '../graph/range'
import { labelOf, useGraphView } from '../graph/useGraphView'
import { t } from '../i18n'
import { pathOf, useApp } from '../state'

type Loaded = { data?: SeriesResponse; error?: unknown }

export function Compare() {
  const app = useApp()
  const gv = useGraphView('/compare', ['hosts'])
  const { bounds, view, log } = gv
  // The hosts in the order of the list on the left: by their folder path.
  const hosts = useMemo(() => app.targets.filter((x) => x.kind === 'host').sort((a, b) => pathOf(app.targets, a.id).localeCompare(pathOf(app.targets, b.id))), [app.targets])
  const wanted = parseHosts(gv.params.get('hosts'), COMPARE_MAX_HOSTS)
  const ids = wanted.filter((id) => hosts.some((h) => h.id === id))
  const key = ids.join(',')
  const [loaded, setLoaded] = useState<Record<number, Loaded>>({})
  const [hidden, setHidden] = useState<number[]>([])
  // Open at first when nothing is chosen; afterwards it stays as the person left it, also while ticking hosts.
  const [pickerOpen, setPickerOpen] = useState(ids.length === 0)

  const setIds = (next: number[]) => gv.show(view, { extra: next.length ? { hosts: next.join(',') } : {} }, true)

  useEffect(() => {
    if (ids.length === 0) return
    let current = true
    const from = new Date(bounds.from).toISOString()
    const to = new Date(bounds.to).toISOString()
    const points = Math.min(2000, Math.round(window.innerWidth))
    void Promise.all(ids.map(async (id): Promise<[number, Loaded]> => {
      try { return [id, { data: await api.series(id, from, to, points) }] } catch (e) { return [id, { error: e }] }
    })).then((rows) => { if (current) setLoaded(Object.fromEntries(rows)) })
    return () => { current = false }
    // key stands for the list of ids
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key, bounds])

  const series: CompareSeries[] = ids.map((id, i) => {
    const target = hosts.find((h) => h.id === id) as Target
    const data = loaded[id]?.data
    const check = app.checks.find((c) => c.targetId === id && c.enabled)
    const points = data?.points ?? []
    return {
      id,
      name: target.name,
      color: colorAt(i, COMPARE_COLORS),
      points,
      stepMs: estimateStepSeconds(points, data?.bucketSeconds || check?.stepSeconds || 30) * 1000,
      visible: !hidden.includes(id),
    }
  })
  const failures = ids.filter((id) => loaded[id]?.error).map((id) => {
    const e = loaded[id]?.error
    const reason = e instanceof ApiError ? `${e.message} ${e.hint}`.trim() : e instanceof Error ? e.message : String(e)
    return t('The measurements of {name} could not be loaded: {reason}', { name: hosts.find((h) => h.id === id)?.name ?? String(id), reason })
  })
  const unknown = wanted.length - ids.length
  const heading = describeRange(view, (id) => t('Last {range}', { range: t(labelOf(id)) }), (ms) => new Date(ms).toLocaleString())
  const full = ids.length >= COMPARE_MAX_HOSTS

  return (
    <section class="page">
      <header class="page-head">
        <div>
          <p class="crumb">{t('Graphs')}</p>
          <h1>{t('Compare hosts')}</h1>
          <p class="muted">{t('Several hosts in one graph: the median round trip time of each as a line in its own color.')}</p>
        </div>
      </header>

      <details class="compare-picker" open={pickerOpen} onToggle={(e) => setPickerOpen((e.currentTarget as HTMLDetailsElement).open)}>
        <summary>{t('Choose hosts')} <span class="muted small">({t('{count} of {max}', { count: ids.length, max: COMPARE_MAX_HOSTS })})</span></summary>
        {hosts.length === 0 ? <p class="muted">{t('Nothing is monitored yet. Add an endpoint first.')}</p> : (
          <ul class="compare-list">
            {hosts.map((h) => {
              const on = ids.includes(h.id)
              return (
                <li key={h.id}>
                  <label>
                    <input
                      type="checkbox"
                      checked={on}
                      disabled={!on && full}
                      onChange={() => setIds(on ? ids.filter((x) => x !== h.id) : [...ids, h.id])}
                    />
                    {pathOf(app.targets, h.id)}
                  </label>
                </li>
              )
            })}
          </ul>
        )}
        {full && <p class="muted small">{t('The comparison is full. Remove a host to add another one.')}</p>}
      </details>
      {unknown > 0 && <Alert kind="warning" error={t('{count} host(s) of this link do not exist any more or are beyond the limit of {max}. They are left out.', { count: unknown, max: COMPARE_MAX_HOSTS })} />}

      {ids.length === 0 ? (
        <div class="empty">
          <h2>{t('Pick the hosts to compare')}</h2>
          <p>{t('Tick the hosts above; each one adds its line. The link of this page keeps your choice, so you can bookmark or share it.')}</p>
        </div>
      ) : (
        <>
          <GraphToolbar gv={gv} smokeSwitch={false} />
          {failures.map((f) => <Alert key={f} kind="warning" error={f} />)}
          <h2 class="graph-title">{heading}</h2>
          <CompareGraph
            series={series}
            from={bounds.from}
            to={bounds.to}
            logScale={log}
            rangeText={heading}
            onToggle={(id) => setHidden(hidden.includes(id) ? hidden.filter((x) => x !== id) : [...hidden, id])}
            onRemove={(id) => setIds(ids.filter((x) => x !== id))}
            onZoom={(from, to) => gv.show({ from, to })}
            onZoomBy={gv.zoomBy}
            onPan={gv.pan}
            onReset={gv.reset}
          />
        </>
      )}
    </section>
  )
}
