import { useEffect, useState } from 'preact/hooks'
import { api, type StageSeriesResponse } from '../api'
import { fmtMs } from '../graph/legend'
import { t, tn } from '../i18n'
import { orderedStages, STAGE_KINDS, stageColor, stageInfo } from '../stages'
import { Alert } from './Alert'
import { StageBar } from './StageBar'

interface Props {
  checkId: number
  kind: string
  /** The range of the graph, in epoch milliseconds. */
  from: number
  to: number
}

const WIDTH = 720
const HEIGHT = 120
/** How many bars the chart over time holds at most. */
const CHART_POINTS = 120

/** The panel under the graph of a check that measures stages: the bar for the range and the stages over time. */
export function StagePanel({ checkId, kind, from, to }: Props) {
  const [data, setData] = useState<StageSeriesResponse | null>(null)
  const [error, setError] = useState<unknown>(null)
  const applies = STAGE_KINDS.has(kind)
  useEffect(() => {
    if (!applies) return
    let current = true
    setError(null)
    api.checkStages(checkId, new Date(from).toISOString(), new Date(to).toISOString(), CHART_POINTS)
      .then((r) => { if (current) setData(r) })
      .catch((e) => { if (current) { setData(null); setError(e) } })
    return () => { current = false }
  }, [checkId, from, to, applies])
  if (!applies) return null

  const stages = orderedStages(data?.stages ?? [])
  const empty = data !== null && stages.length === 0
  return (
    <section class="space-y-3 rounded-xl border bg-card p-4 shadow-xs" aria-label={t('Where the time goes')}>
      <div class="flex flex-wrap items-baseline gap-x-3 gap-y-1">
        <h2 class="text-sm font-semibold">{t('Where the time goes')}</h2>
        {data && !empty && <p class="text-xs text-muted-foreground">{tn(data.rounds, 'Median of {n} round in the range', 'Median of {n} rounds in the range', { n: data.rounds })}</p>}
      </div>
      <Alert error={error} />
      {empty && (
        <p class="text-[13px] text-muted-foreground">
          {t('No breakdown in this range. It is recorded for new rounds and kept for {days} days.', { days: data?.keepDays ?? 30 })}
        </p>
      )}
      {data && !empty && (
        <>
          <StageBar stages={data.median} kind={kind} label={t('Median time per stage')} />
          {data.points.length > 1 && <StageChart data={data} kind={kind} stages={stages} />}
        </>
      )}
    </section>
  )
}

/** The stages over time: one stacked bar per point, so a stage that grows shows up as a growing colour. */
function StageChart({ data, kind, stages }: { data: StageSeriesResponse; kind: string; stages: string[] }) {
  const totals = data.points.map((p) => stages.reduce((sum, s) => sum + (p.values[s] ?? 0), 0))
  const top = Math.max(...totals, 1)
  const slot = WIDTH / data.points.length
  const bar = Math.max(1, slot - (slot > 4 ? 1 : 0))
  const description = t('Time per stage over time. The highest bar is {max}.', { max: fmtMs(top) })
  return (
    <figure class="space-y-1">
      <svg viewBox={`0 0 ${WIDTH} ${HEIGHT}`} class="h-28 w-full" role="img" aria-label={description} preserveAspectRatio="none">
        <title>{description}</title>
        {data.points.map((p, i) => {
          let y = HEIGHT
          return (
            <g key={p.at}>
              {stages.map((s) => {
                const v = p.values[s] ?? 0
                if (v <= 0) return null
                const h = (v / top) * HEIGHT
                y -= h
                return <rect key={s} x={i * slot} y={y} width={bar} height={h} fill={stageColor(s)}><title>{`${new Date(p.at).toLocaleString()} · ${stageInfo(s, kind).label} ${fmtMs(v)}`}</title></rect>
              })}
            </g>
          )
        })}
      </svg>
      <figcaption class="flex justify-between text-xs text-muted-foreground">
        <span>{new Date(data.points[0]!.at).toLocaleString()}</span>
        <span>{t('Highest: {max}', { max: fmtMs(top) })}</span>
        <span>{new Date(data.points[data.points.length - 1]!.at).toLocaleString()}</span>
      </figcaption>
    </figure>
  )
}
