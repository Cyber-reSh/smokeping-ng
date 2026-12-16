import { useEffect, useRef, useState } from 'preact/hooks'
import { api, type SeriesResponse, type Target } from '../api'
import { CARD_GRAPH_POINTS } from '../defaults'
import { estimateStepSeconds } from '../graph/math'
import { t, tn } from '../i18n'
import { linkClick } from '../router'
import { pathOf, useApp } from '../state'
import { countBelow, detailOf, severityOf, summarize, worst, type HostState, type HostSummary } from '../status'
import { SmokeGraph } from './SmokeGraph'
import { StateBadge, StateDot } from './Tree'

/** Loads once the element comes near the screen, so a folder with hundreds of hosts asks only for what is seen. */
function useNearScreen<T extends Element>(): [preact.RefObject<T | null>, boolean] {
  const ref = useRef<T>(null)
  const [near, setNear] = useState(typeof IntersectionObserver === 'undefined')
  useEffect(() => {
    if (near || !ref.current) return
    const o = new IntersectionObserver((entries) => { if (entries.some((e) => e.isIntersecting)) setNear(true) }, { rootMargin: '200px' })
    o.observe(ref.current)
    return () => o.disconnect()
  }, [near])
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

/** One host on an overview: its state in words and a small smoke graph of its main check. */
export function HostLine({ target, summary, showPath }: { target: Target; summary: HostSummary; showPath?: boolean }) {
  const app = useApp()
  const [ref, near] = useNearScreen<HTMLLIElement>()
  const [data, setData] = useState<SeriesResponse | null>(null)
  const [loaded, setLoaded] = useState(false)
  const main = summary.main
  const rowId = main?.row.checkId
  const to = Date.now()
  const from = to - app.overviewHours * 3600e3
  // Reload with every reload of the list, so the small graphs follow the states next to them.
  useEffect(() => {
    if (!near || !rowId) return
    let current = true
    api.series(target.id, new Date(from).toISOString(), new Date(to).toISOString(), CARD_GRAPH_POINTS, rowId)
      .then((r) => { if (current) setData(r) })
      .catch(() => { if (current) setData(null) })
      .finally(() => { if (current) setLoaded(true) })
    return () => { current = false }
    // the list of checks changes with every reload
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [near, rowId, target.id, app.checks, app.overviewHours])
  const step = main?.check.stepSeconds || app.stepSeconds
  const text = main ? detailOf(summary.state, main.row, step) : t('No check')
  const alarm = app.alarms.some((a) => a.targetId === target.id)
  return (
    <li ref={ref} class={`host-line state-${summary.state}`}>
      <a href={`/targets/${target.id}`} onClick={linkClick} class="host-line-head">
        <span class="host-line-name">
          <strong>{target.name}</strong>
          <span class="muted small">{showPath && target.parentId ? `${pathOf(app.targets, target.parentId)} · ` : ''}{target.address}</span>
        </span>
        <span class="host-line-state">
          <StateBadge state={summary.state} />
          {alarm && <span class="state-badge state-down">{t('Alarm')}</span>}
          {text && <span>{text}</span>}
        </span>
      </a>
      <div class="host-line-graph" aria-hidden="true">
        {main && <SmokeGraph compact title={target.name} rangeText="" points={data?.points ?? []} loading={!loaded} from={from} to={to}
          stepSeconds={estimateStepSeconds(data?.points ?? [], data?.bucketSeconds || step)} lossSteps={app.lossSteps} />}
      </div>
    </li>
  )
}

/** A folder on an overview: how many hosts below it are in which state. */
export function FolderCard({ folder }: { folder: Target }) {
  const app = useApp()
  const counts = countBelow(app.targets, app.checks, folder.id)
  const total = Object.values(counts).reduce((a, b) => a + b, 0)
  const state: HostState = total ? worst((Object.keys(counts) as HostState[]).filter((k) => counts[k] > 0)) : 'nodata'
  const parts = (['down', 'error', 'degraded', 'nodata'] as HostState[]).filter((k) => counts[k] > 0)
  return (
    <li>
      <a href={`/targets/${folder.id}`} onClick={linkClick} class={`folder-card state-${state}`}>
        <span class="folder-card-name"><StateDot state={state} />{folder.name}</span>
        <span class="muted small">{tn(total, '{n} host', '{n} hosts', { n: total })}{parts.map((k) => ` · ${counts[k]} ${stateWord(k)}`).join('')}</span>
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

/** Hosts as lines with small graphs, the worst first. */
export function HostLines({ hosts, label, showPath }: { hosts: Target[]; label: string; showPath?: boolean }) {
  const app = useApp()
  const summaries = new Map(hosts.map((h) => [h.id, summarize(app.checks, h.id)]))
  return (
    <ul class="host-lines" aria-label={label}>
      {worstFirst(hosts, summaries).map((h) => <HostLine key={h.id} target={h} summary={summaries.get(h.id)!} showPath={showPath} />)}
    </ul>
  )
}
