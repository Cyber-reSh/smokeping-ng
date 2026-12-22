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
import { pathOf, targetByKey, targetKey, targetPath, useApp } from '../state'
import { cn } from '../ui/Button'
import { Empty } from '../ui/Controls'
import { inputClass } from '../ui/Feedback'
import { Page, PageHeader } from '../ui/Page'

type Loaded = { data?: SeriesResponse; error?: unknown }

export function Compare() {
  const app = useApp()
  const gv = useGraphView('/compare', ['hosts'])
  const { bounds, view, log } = gv
  // The hosts in the order of the list on the left: by their folder path.
  const hosts = useMemo(() => app.targets.filter((x) => x.kind === 'host').sort((a, b) => pathOf(app.targets, a.id).localeCompare(pathOf(app.targets, b.id))), [app.targets])
  const wanted = parseHosts(gv.params.get('hosts'), COMPARE_MAX_HOSTS).map((key) => targetByKey(hosts, key)?.id ?? 0)
  const ids = wanted.filter((id, i) => id > 0 && wanted.indexOf(id) === i)
  const key = ids.join(',')
  const [loaded, setLoaded] = useState<Record<number, Loaded>>({})
  const [hidden, setHidden] = useState<number[]>([])
  const [find, setFind] = useState('')

  const setIds = (next: number[]) => gv.show(view, { extra: next.length ? { hosts: next.map((id) => targetKey(hosts.find((h) => h.id === id) ?? { id })).join(',') } : {} }, true)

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
      href: targetPath(target),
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
  const unknown = wanted.filter((id) => id === 0).length
  const heading = describeRange(view, (id) => t('Last {range}', { range: t(labelOf(id)) }), (ms) => new Date(ms).toLocaleString())
  const full = ids.length >= COMPARE_MAX_HOSTS

  const words = find.trim().toLowerCase()
  const listed = words ? hosts.filter((h) => `${pathOf(app.targets, h.id)} ${h.address}`.toLowerCase().includes(words)) : hosts
  return (
    <Page wide>
      <PageHeader title={t('Compare hosts')} description={t('Several hosts in one graph: the median round trip time of each as a line in its own color.')} />
      <div class="grid items-start gap-6 lg:grid-cols-[16rem_minmax(0,1fr)]">
        <aside class="min-w-0 rounded-xl border bg-card lg:sticky lg:top-4" aria-labelledby="compare-pick">
          <div class="flex items-baseline gap-2 border-b px-4 py-3">
            <h2 id="compare-pick" class="text-sm font-semibold">{t('Choose hosts')}</h2>
            <span class="ml-auto text-xs text-muted-foreground num">({t('{count} of {max}', { count: ids.length, max: COMPARE_MAX_HOSTS })})</span>
          </div>
          {hosts.length === 0 ? <p class="p-4 text-muted-foreground">{t('Nothing is monitored yet. Add an endpoint first.')}</p> : (
            <>
              <div class="p-2"><input type="search" class={inputClass} placeholder={t('Find a host')} aria-label={t('Find a host to compare')} value={find} onInput={(e) => setFind(e.currentTarget.value)} /></div>
              <ul class="max-h-[32vh] overflow-y-auto px-2 pb-2 lg:max-h-[60vh]">
                {listed.map((h) => {
                  const on = ids.includes(h.id)
                  const color = on ? colorAt(ids.indexOf(h.id), COMPARE_COLORS) : undefined
                  return (
                    <li key={h.id}>
                      <label class={cn('flex items-center gap-2.5 rounded-md px-2 py-1.5 text-[13px] hover:bg-hover', !on && full && 'opacity-50')}>
                        <input type="checkbox" class="size-4 accent-[var(--brand)]" checked={on} disabled={!on && full}
                          onChange={() => setIds(on ? ids.filter((x) => x !== h.id) : [...ids, h.id])} />
                        <span class="min-w-0 flex-1 truncate">{pathOf(app.targets, h.id)}</span>
                        {color && <i class="h-1 w-3 shrink-0 rounded-full" style={{ background: color }} aria-hidden="true" />}
                      </label>
                    </li>
                  )
                })}
                {listed.length === 0 && <li class="px-2 py-3 text-xs text-muted-foreground">{t('No host matches.')}</li>}
              </ul>
            </>
          )}
          {full && <p class="border-t px-4 py-2 text-xs text-muted-foreground">{t('The comparison is full. Remove a host to add another one.')}</p>}
        </aside>
        <div class="min-w-0 space-y-4">
          {unknown > 0 && <Alert kind="warning" error={t('{count} host(s) of this link do not exist any more or are beyond the limit of {max}. They are left out.', { count: unknown, max: COMPARE_MAX_HOSTS })} />}
          {ids.length === 0 ? (
            <Empty title={t('Pick the hosts to compare')}
              body={t('Tick the hosts on the left; each one adds its line. The link of this page keeps your choice, so you can bookmark or share it.')} />
          ) : (
            <>
              {failures.map((f) => <Alert key={f} kind="warning" error={f} />)}
              <CompareGraph
                toolbar={<GraphToolbar gv={gv} smokeSwitch={false} heading={heading} />}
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
        </div>
      </div>
    </Page>
  )
}
