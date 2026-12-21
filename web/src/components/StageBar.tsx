import { fmtMs } from '../graph/legend'
import { t } from '../i18n'
import { orderedStages, stageColor, stageInfo } from '../stages'

interface Props {
  /** Milliseconds per stage. */
  stages: Record<string, number>
  /** The kind of the check, which names the stage after the request. */
  kind?: string
  /** What the bar stands for, read out by screen readers. */
  label: string
}

/** One bar that shows where the time went, with a line per stage under it: the name, the time and the share. */
export function StageBar({ stages, kind = '', label }: Props) {
  const names = orderedStages(Object.keys(stages)).filter((s) => (stages[s] ?? 0) >= 0)
  const total = names.reduce((sum, s) => sum + (stages[s] ?? 0), 0)
  if (!names.length || total <= 0) return null
  return (
    <div class="space-y-2">
      <div class="flex h-3 w-full overflow-hidden rounded-full bg-muted" role="img"
        aria-label={`${label}: ${names.map((s) => `${stageInfo(s, kind).label} ${fmtMs(stages[s] ?? 0)}`).join(', ')}`}>
        {names.map((s) => (
          <span key={s} style={{ width: `${((stages[s] ?? 0) / total) * 100}%`, background: stageColor(s) }} title={stageInfo(s, kind).label} />
        ))}
      </div>
      <ul class="grid gap-x-6 gap-y-1 text-[13px] sm:grid-cols-2 xl:grid-cols-3">
        {names.map((s) => {
          const info = stageInfo(s, kind)
          return (
            <li key={s} class="flex items-baseline gap-2" title={info.help}>
              <span class="size-2.5 shrink-0 translate-y-px rounded-sm" style={{ background: stageColor(s) }} aria-hidden="true" />
              <span class="truncate">{info.label}</span>
              <span class="ml-auto tabular-nums text-muted-foreground">{fmtMs(stages[s] ?? 0)}</span>
              <span class="w-10 text-right tabular-nums text-xs text-muted-foreground" aria-label={t('{share} percent of the time', { share: Math.round(((stages[s] ?? 0) / total) * 100) })}>
                {Math.round(((stages[s] ?? 0) / total) * 100)} %
              </span>
            </li>
          )
        })}
      </ul>
    </div>
  )
}
