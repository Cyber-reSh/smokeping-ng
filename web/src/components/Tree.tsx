import type { ActiveAlert, Check, Target } from '../api'
import { linkClick } from '../router'
import { Icon } from './Icon'
import { t } from '../i18n'
import { hostLabel, LEGEND_STATES, stateHelp, stateName, summarize, type HostState } from '../status'

interface Props {
  targets: Target[]
  checks: Check[]
  alarms?: ActiveAlert[]
  selected: number
  /** The step of a check without its own, for the words of a host without measurements. */
  stepSeconds?: number
}

/** The colored mark of a state; the words go to screen readers or stand next to it. */
export function StateDot({ state, label }: { state: HostState; label?: string }) {
  return <span class={`dot dot-${state}`} role={label ? 'img' : undefined} aria-label={label} aria-hidden={label ? undefined : 'true'} />
}

/** The state as a word on its color, with the dot; for lists where the reader scans for problems. */
export function StateBadge({ state }: { state: HostState }) {
  return <span class={`state-badge state-${state}`}><span class={`dot dot-${state}`} aria-hidden="true" />{stateName(state)}</span>
}

/** What the colors of the marks mean. */
export function StateLegend() {
  return (
    <details class="state-legend">
      <summary>{t('What the colors mean')}</summary>
      <ul>
        {LEGEND_STATES.map((s) => <li key={s}><StateDot state={s} /><span><strong>{stateName(s)}</strong> {stateHelp(s)}</span></li>)}
      </ul>
    </details>
  )
}

/** Folders and hosts as a nested list. Every host carries the mark of its state, an alarm a second marker. */
export function Tree({ targets, checks, alarms = [], selected, stepSeconds = 30 }: Props) {
  const children = new Map<number, Target[]>()
  for (const x of targets) children.set(x.parentId, [...(children.get(x.parentId) ?? []), x])
  // A host with an alarm and every folder above it carry a marker.
  const byId = new Map(targets.map((x) => [x.id, x]))
  const alarming = new Set<number>()
  for (const a of alarms) for (let cur = byId.get(a.targetId); cur; cur = cur.parentId ? byId.get(cur.parentId) : undefined) alarming.add(cur.id)
  const marker = (id: number) => alarming.has(id) && <span class="badge badge-bad badge-icon" role="img" aria-label={t('Alarm active')}><Icon name="alarms" /></span>
  const render = (parent: number) => {
    const items = (children.get(parent) ?? []).slice().sort((a, b) => (a.kind === b.kind ? a.name.localeCompare(b.name) : a.kind === 'folder' ? -1 : 1))
    if (items.length === 0) return null
    return (
      <ul class="tree">
        {items.map((x) => {
          if (x.kind === 'folder') {
            return (
              <li key={x.id}>
                <details open>
                  <summary>
                    <a href={`/targets/${x.id}`} onClick={linkClick} aria-current={selected === x.id ? 'page' : undefined}>{x.name}</a>
                    {marker(x.id)}
                  </summary>
                  {render(x.id)}
                </details>
              </li>
            )
          }
          const summary = summarize(checks, x.id)
          return (
            <li key={x.id}>
              <a href={`/targets/${x.id}`} onClick={linkClick} class="host" aria-current={selected === x.id ? 'page' : undefined} title={hostLabel(summary, stepSeconds)}>
                <StateDot state={summary.state} label={hostLabel(summary, stepSeconds)} />
                {x.name}
                {marker(x.id)}
              </a>
            </li>
          )
        })}
      </ul>
    )
  }
  if (targets.length === 0) return <p class="muted tree-empty">{t('Nothing is monitored yet.')}</p>
  return <nav aria-label={t('Monitored endpoints')}>{render(0)}</nav>
}
