import { useState } from 'preact/hooks'
import type { ActiveAlert, Check, Target } from '../api'
import { DROP_EDGE_SHARE } from '../defaults'
import { linkClick } from '../router'
import { childrenOf, isWithin } from '../state'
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
  /** Puts a dragged item at index inside parentId; without it the tree cannot be rearranged by dragging. */
  onPlace?: (id: number, parentId: number, index: number) => void
}

type Zone = 'before' | 'after' | 'into'

/** Where a drop at clientY lands on a row: near the top or bottom edge beside it, otherwise inside a folder. */
function zoneOf(el: Element, clientY: number, folder: boolean): Zone {
  const r = el.getBoundingClientRect()
  const share = r.height > 0 ? (clientY - r.top) / r.height : 0.5
  if (!folder) return share < 0.5 ? 'before' : 'after'
  if (share < DROP_EDGE_SHARE) return 'before'
  if (share > 1 - DROP_EDGE_SHARE) return 'after'
  return 'into'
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
export function Tree({ targets, checks, alarms = [], selected, stepSeconds = 30, onPlace }: Props) {
  const [dragging, setDragging] = useState(0)
  const [hint, setHint] = useState<{ id: number; zone: Zone } | null>(null)
  // The place a drop on row x at zone means, or null where the item cannot go (onto itself or into itself).
  const placement = (moved: number, x: Target, zone: Zone): { parentId: number; index: number } | null => {
    const parentId = zone === 'into' ? x.id : x.parentId
    if (!moved || moved === x.id || (parentId !== 0 && isWithin(targets, parentId, moved))) return null
    const others = childrenOf(targets, parentId).filter((c) => c.id !== moved)
    if (zone === 'into') return { parentId, index: others.length }
    const at = others.findIndex((c) => c.id === x.id)
    return { parentId, index: zone === 'before' ? at : at + 1 }
  }
  const movedOf = (e: DragEvent) => Number(e.dataTransfer?.getData('text/plain')) || dragging
  // Drag and drop on the rows of the tree; the menu of an item page offers the same with buttons.
  const dnd = (x: Target) => (onPlace ? {
    draggable: true,
    onDragStart: (e: DragEvent) => {
      e.dataTransfer?.setData('text/plain', String(x.id))
      if (e.dataTransfer) e.dataTransfer.effectAllowed = 'move'
      setDragging(x.id)
    },
    onDragEnd: () => { setDragging(0); setHint(null) },
    onDragOver: (e: DragEvent) => {
      const zone = zoneOf(e.currentTarget as Element, e.clientY ?? 0, x.kind === 'folder')
      if (!placement(movedOf(e), x, zone)) return
      e.preventDefault()
      if (e.dataTransfer) e.dataTransfer.dropEffect = 'move'
      if (hint?.id !== x.id || hint.zone !== zone) setHint({ id: x.id, zone })
    },
    onDragLeave: () => setHint((h) => (h?.id === x.id ? null : h)),
    onDrop: (e: DragEvent) => {
      e.preventDefault()
      const moved = movedOf(e)
      const place = placement(moved, x, zoneOf(e.currentTarget as Element, e.clientY ?? 0, x.kind === 'folder'))
      setDragging(0)
      setHint(null)
      if (place) onPlace(moved, place.parentId, place.index)
    },
  } : {})
  const dropClass = (x: Target) => [dragging === x.id ? 'dragging' : '', hint?.id === x.id ? `drop-${hint.zone}` : ''].filter(Boolean).join(' ')
  // A host with an alarm and every folder above it carry a marker.
  const byId = new Map(targets.map((x) => [x.id, x]))
  const alarming = new Set<number>()
  for (const a of alarms) for (let cur = byId.get(a.targetId); cur; cur = cur.parentId ? byId.get(cur.parentId) : undefined) alarming.add(cur.id)
  const marker = (id: number) => alarming.has(id) && <span class="badge badge-bad badge-icon" role="img" aria-label={t('Alarm active')}><Icon name="alarms" /></span>
  const render = (parent: number) => {
    const items = childrenOf(targets, parent)
    if (items.length === 0) return null
    return (
      <ul class="tree">
        {items.map((x) => {
          if (x.kind === 'folder') {
            return (
              <li key={x.id}>
                <details open>
                  <summary>
                    <a href={`/targets/${x.id}`} onClick={linkClick} class={dropClass(x) || undefined} aria-current={selected === x.id ? 'page' : undefined} {...dnd(x)}>{x.name}</a>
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
              <a href={`/targets/${x.id}`} onClick={linkClick} class={`host ${dropClass(x)}`.trim()} {...dnd(x)} aria-current={selected === x.id ? 'page' : undefined} title={hostLabel(summary, stepSeconds)}>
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
