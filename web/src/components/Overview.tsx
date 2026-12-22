import { useEffect, useRef, useState } from 'preact/hooks'
import type { CardSeries, Check, Target } from '../api'
import { cardSeries } from '../cardSeries'
import { CARD_NEAR_SCREEN_MARGIN, FOLDER_CARD_PROBLEM_NAMES } from '../defaults'
import { estimateStepSeconds } from '../graph/math'
import { t, tn } from '../i18n'
import { linkClick } from '../router'
import { pathOf, targetPath, useApp } from '../state'
import { hostsBelow } from '../graph/compare'
import { countBelow, detailUnderGraph, emptyGraphText, severityOf, stateName, summarize, worst, type HostState, type HostSummary } from '../status'
import { cn } from '../ui/Button'
import { TONE_TEXT } from '../ui/Controls'
import { SmokeGraph } from './SmokeGraph'
import { FolderGlyph, StateDot, toneOf } from './Tree'
import { Icon } from './Icon'

/** Says whether the element is on or near the screen, so a page with hundreds of hosts asks only for what is seen. */
function useNearScreen<T extends Element>(): [preact.RefObject<T | null>, boolean] {
  const ref = useRef<T>(null)
  const [near, setNear] = useState(typeof IntersectionObserver === 'undefined')
  useEffect(() => {
    if (typeof IntersectionObserver === 'undefined' || !ref.current) return
    const o = new IntersectionObserver((entries) => setNear(entries[entries.length - 1]!.isIntersecting), { rootMargin: CARD_NEAR_SCREEN_MARGIN })
    o.observe(ref.current)
    return () => o.disconnect()
  }, [])
  return [ref, near]
}

/** Hosts sorted for an overview: the worst first, then by loss, then by name. */
export function worstFirst(hosts: Target[], summaries: Map<number, HostSummary>): Target[] {
  return hosts.slice().sort((a, b) => {
    const sa = summaries.get(a.id)!, sb = summaries.get(b.id)!
    const d = severityOf(sb.state) - severityOf(sa.state)
    if (d) return d
    const la = sa.main?.row.status?.loss ?? 0, lb = sb.main?.row.status?.loss ?? 0
    return lb - la || a.name.localeCompare(b.name)
  })
}

/** A number for a card: one decimal below ten, whole numbers above, the same as the legend of the graph. */
function fmt(n: number): string {
  return String(Number(n.toFixed(n < 10 ? 1 : 0)))
}

/** What a card and a row say about a host: where it is, its median, its loss and whether an alarm is active. */
function hostFacts(app: ReturnType<typeof useApp>, target: Target, summary: HostSummary, showPath?: boolean) {
  const status = summary.main?.row.status
  const tone = toneOf(summary.state)
  return {
    alarm: app.alarms.some((a) => a.targetId === target.id),
    tone,
    median: status?.medianMs !== undefined && status.medianMs !== null ? `${fmt(status.medianMs)} ms` : '–',
    loss: status?.loss !== undefined && status.loss !== null ? t('{loss} % loss', { loss: fmt(status.loss) }) : '',
    // A colour reports a state: loss below the limits of a host that answers stays in the quiet text colour.
    lossClass: status?.loss && tone !== 'ok' ? TONE_TEXT[tone] : 'text-muted-foreground',
    where: [showPath && target.parentId ? pathOf(app.targets, target.parentId) : '', target.address].filter(Boolean).join(' · '),
  }
}

/** One host as a short row: state, name, place, median and loss. For long lists of hosts without a problem. */
export function HostRow({ target, summary, showPath }: { target: Target; summary: HostSummary; showPath?: boolean }) {
  const app = useApp()
  const { alarm, tone, median, loss, lossClass, where } = hostFacts(app, target, summary, showPath)
  return (
    <li class="min-w-0" data-view="compact">
      <a href={targetPath(target)} onClick={linkClick} title={target.name}
        class="flex h-full items-center gap-2.5 rounded-lg border bg-card px-3 py-2 shadow-xs transition-[border-color,box-shadow] hover:border-input hover:shadow-sm">
        <StateDot state={summary.state} label={undefined} />
        <span class="min-w-0 flex-1">
          <span class="block truncate font-medium">{target.name}</span>
          <span class="block truncate text-xs text-muted-foreground">{where}</span>
        </span>
        <span class="shrink-0 text-right">
          <span class="block font-semibold num">{median}</span>
          {summary.state !== 'ok'
            ? <span class={cn('block text-xs', TONE_TEXT[tone])}>{stateName(summary.state)}</span>
            : loss && <span class={cn('block text-xs num', lossClass)}>{loss}</span>}
        </span>
        {alarm && <span class="shrink-0 rounded bg-bad-soft px-1.5 text-xs font-medium text-bad">{t('Alarm')}</span>}
      </a>
    </li>
  )
}

/** One host as a card: state, median and loss in numbers, and a smoke graph of its main check. */
export function HostTile({ target, summary, showPath, hours, large }: { target: Target; summary: HostSummary; showPath?: boolean; hours: number; large?: boolean }) {
  const app = useApp()
  const [ref, near] = useNearScreen<HTMLLIElement>()
  const [data, setData] = useState<CardSeries | null>(null)
  const [loaded, setLoaded] = useState(false)
  // What the graph on the card was loaded for: the list of checks, the check and the range.
  const shown = useRef<{ checks: Check[]; rowId: number; hours: number } | null>(null)
  const main = summary.main
  const rowId = main?.row.checkId
  const to = Date.now()
  const from = to - hours * 3600e3
  // A card near the screen reloads with every reload of the list, so its graph follows the state next to it. A
  // card elsewhere waits until it comes near and loads then, when the list is newer than its graph.
  useEffect(() => {
    if (!near || !rowId) return
    const was = shown.current
    if (was && was.checks === app.checks && was.rowId === rowId && was.hours === hours) return
    let current = true
    cardSeries(rowId, hours)
      .then((r) => { if (current) { shown.current = { checks: app.checks, rowId, hours }; setData(r) } })
      // A request that fails leaves the graph the card already shows; the next reload of the list tries again.
      .catch(() => { if (current && (was?.rowId !== rowId || was.hours !== hours)) setData(null) })
      .finally(() => { if (current) setLoaded(true) })
    return () => { current = false }
  }, [near, rowId, app.checks, hours])
  const step = main?.check.stepSeconds || app.stepSeconds
  const hasChecks = app.checks.some((c) => c.targetId === target.id)
  const text = main ? detailUnderGraph(summary.state, main.row, step) : ''
  const { alarm, tone, median, loss, lossClass, where } = hostFacts(app, target, summary, showPath)
  return (
    <li ref={ref} class="min-w-0" data-view="graph">
      <a href={targetPath(target)} onClick={linkClick} title={target.name}
        class="group block h-full rounded-xl border bg-card p-4 shadow-xs transition-[border-color,box-shadow] hover:border-input hover:shadow-sm">
        <div class="flex items-start gap-2.5">
          <StateDot state={summary.state} label={undefined} />
          <div class="-mt-1 min-w-0 flex-1">
            <p class="truncate font-medium">{target.name}</p>
            <p class="truncate text-xs text-muted-foreground">{where}</p>
          </div>
          <div class="-mt-1 shrink-0 text-right">
            <p class="font-semibold num">{median}</p>
            {loss && <p class={cn('text-xs num', lossClass)}>{loss}</p>}
          </div>
        </div>
        <div class="mt-3" aria-hidden="true">
          {main
            ? <SmokeGraph compact height={large ? 'h-24' : 'h-12'} title={target.name} rangeText="" empty={emptyGraphText(main.row.status)} points={data?.points ?? []} loading={!loaded} from={from} to={to}
                stepSeconds={estimateStepSeconds(data?.points ?? [], data?.bucketSeconds || step)} lossSteps={app.lossSteps} />
            : <div class={cn('grid place-items-center rounded-md bg-muted text-xs text-muted-foreground', large ? 'h-24' : 'h-12')}>{hasChecks ? t('Its checks are switched off') : t('No check yet')}</div>}
        </div>
        {(summary.state !== 'ok' || alarm) && (
          <p class={cn('mt-2 flex flex-wrap items-center gap-x-2 text-xs', TONE_TEXT[tone === 'ok' ? 'bad' : tone])}>
            <span class="font-medium">{stateName(summary.state)}</span>
            {text && <span>{text}</span>}
            {alarm && <span class="rounded bg-bad-soft px-1.5 font-medium text-bad">{t('Alarm')}</span>}
          </p>
        )}
      </a>
    </li>
  )
}

/** Hosts as cards with a graph, or as short rows with `compact`, the worst first. The columns follow the width:
 * as many as fit with the smallest width of a card, so a wide screen shows more hosts side by side. */
export function HostTiles({ hosts, label, showPath, hours, large, compact }: { hosts: Target[]; label: string; showPath?: boolean; hours?: number; large?: boolean; compact?: boolean }) {
  const app = useApp()
  const summaries = new Map(hosts.map((h) => [h.id, summarize(app.checks, h.id)]))
  const sorted = worstFirst(hosts, summaries)
  if (compact) {
    return (
      <ul aria-label={label} class="grid grid-cols-[repeat(auto-fill,minmax(min(var(--row-min),100%),1fr))] gap-2">
        {sorted.map((h) => <HostRow key={h.id} target={h} summary={summaries.get(h.id)!} showPath={showPath} />)}
      </ul>
    )
  }
  return (
    <ul aria-label={label} class={cn('grid gap-4', large ? 'grid-cols-[repeat(auto-fill,minmax(min(var(--card-min-large),100%),1fr))]' : 'grid-cols-[repeat(auto-fill,minmax(min(var(--card-min),100%),1fr))]')}>
      {sorted.map((h) => <HostTile key={h.id} target={h} summary={summaries.get(h.id)!} showPath={showPath} hours={hours ?? app.overviewHours} large={large} />)}
    </ul>
  )
}

/** What the hosts below a folder add up to: their number, the states that need a word, and the worst state. */
export function folderSummary(targets: Target[], checks: Check[], folderId: number): { total: number; state?: HostState; words: string; parts: Array<{ state: HostState; text: string }> } {
  const counts = countBelow(targets, checks, folderId)
  const total = Object.values(counts).reduce((a, b) => a + b, 0)
  const state = total ? worst((Object.keys(counts) as HostState[]).filter((k) => counts[k] > 0)) : undefined
  // One part per state, so a page can give each count the colour of its own state.
  const parts = (['down', 'error', 'degraded', 'nodata'] as HostState[]).filter((k) => counts[k] > 0).map((k) => ({ state: k, text: `${counts[k]} ${stateWord(k)}` }))
  return { total, state, words: parts.map((p) => p.text).join(' · '), parts }
}

/** A folder on an overview: how many hosts below it are in which state, and which of them have a problem. */
export function FolderCard({ folder }: { folder: Target }) {
  const app = useApp()
  const { total, state, words } = folderSummary(app.targets, app.checks, folder.id)
  const byId = new Map(app.targets.map((x) => [x.id, x]))
  const summaries = new Map(hostsBelow(app.targets, folder.id).map((id) => [id, summarize(app.checks, id)]))
  const troubled = worstFirst([...summaries.keys()].map((id) => byId.get(id)!), summaries)
    .filter((h) => ['down', 'error', 'degraded'].includes(summaries.get(h.id)!.state))
  const names = troubled.slice(0, FOLDER_CARD_PROBLEM_NAMES).map((h) => h.name).join(', ')
  const more = troubled.length - FOLDER_CARD_PROBLEM_NAMES
  return (
    <li class="min-w-0">
      <a href={targetPath(folder)} onClick={linkClick} title={folder.name}
        class="flex h-full items-center gap-3 rounded-xl border bg-sidebar px-3 py-3 shadow-xs transition-[border-color,box-shadow] hover:border-input hover:shadow-sm">
        <span class="grid size-9 shrink-0 place-items-center rounded-md bg-muted"><FolderGlyph state={state} ground="bg-muted" /></span>
        <span class="min-w-0 flex-1">
          <span class="block truncate font-medium">{folder.name}</span>
          <span class="block text-xs text-muted-foreground">{[tn(total, '{n} host', '{n} hosts', { n: total }), words].filter(Boolean).join(' · ')}</span>
          {troubled.length > 0 && (
            <span class={cn('block truncate text-xs font-medium', TONE_TEXT[toneOf(summaries.get(troubled[0]!.id)!.state)])}>
              {more > 0 ? t('{names} and {n} more', { names, n: more }) : names}
            </span>
          )}
        </span>
        <Icon name="right" class="shrink-0 text-muted-foreground" />
      </a>
    </li>
  )
}

function stateWord(s: HostState): string {
  switch (s) {
    case 'down': return t('down')
    case 'error': return t('cannot measure')
    case 'degraded': return t('degraded')
    case 'nodata': return t('without data')
    default: return ''
  }
}
