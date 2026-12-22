import { useEffect, useMemo, useState } from 'preact/hooks'
import type { ActiveAlert, Check, Target } from '../api'
import { DROP_EDGE_SHARE, TREE_CLOSED_KEY } from '../defaults'
import { linkClick } from '../router'
import { childrenOf, isWithin, targetPath } from '../state'
import { Icon } from './Icon'
import { t } from '../i18n'
import { hostLabel, LEGEND_STATES, stateHelp, stateName, summarize, worst, type HostState } from '../status'
import { cn } from '../ui/Button'
import { Dot, TONE_TEXT, type Tone } from '../ui/Controls'
import { inputClass } from '../ui/Feedback'

/** The tone of the interface for a state of a host. */
export function toneOf(s: HostState): Tone {
  switch (s) {
    case 'ok': return 'ok'
    case 'degraded': return 'warn'
    case 'down': case 'error': return 'bad'
    default: return 'none'
  }
}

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

/** The mark of a state, its shape and colour; the words go to screen readers or stand next to it. */
export function StateDot({ state, label }: { state: HostState; label?: string }) {
  return <Dot tone={toneOf(state)} label={label} state={state} />
}

/** The mark of a folder: the folder shape, with the worst state below it at its corner. A folder without hosts has no dot. */
export function FolderGlyph({ state, ground = 'bg-sidebar' }: { state?: HostState; /** The colour behind the folder, which also surrounds its mark. */ ground?: string }) {
  return (
    <span class="relative inline-flex w-[18px] shrink-0 items-center justify-center" role="img"
      aria-label={state ? t('Folder, {state}', { state: stateName(state) }) : t('Folder')}>
      <Icon name="folder-fill" class="size-[18px] text-muted-foreground" />
      {state && <span class={cn('absolute -bottom-1 -right-1 grid size-[11px] place-items-center rounded-full', ground)}><Dot tone={toneOf(state)} state={state} class="size-[7px]" /></span>}
    </span>
  )
}

/** The state as a word with its dot, for lists where the reader scans for problems. */
export function StateBadge({ state }: { state: HostState }) {
  const tone = toneOf(state)
  return (
    <span class={cn('inline-flex items-center gap-1.5 whitespace-nowrap rounded-full border px-2 py-0.5 text-xs font-medium',
      tone === 'ok' ? 'border-ok/25 bg-ok-soft' : tone === 'warn' ? 'border-warn/25 bg-warn-soft' : tone === 'bad' ? 'border-bad/25 bg-bad-soft' : 'bg-muted', TONE_TEXT[tone])}>
      <StateDot state={state} />{stateName(state)}
    </span>
  )
}

/** What the colours of the marks mean. */
export function StateLegend() {
  return (
    <details class="group mx-2 mt-2 text-xs text-muted-foreground">
      <summary class="cursor-pointer list-none rounded px-2 py-1 hover:text-foreground">{t('What the colors mean')}</summary>
      <ul class="mt-1 space-y-1.5 px-2 pb-2">
        {LEGEND_STATES.map((s) => <li key={s} class="flex gap-2"><span class="flex w-[18px] shrink-0 justify-center"><StateDot state={s} /></span><span class="-mt-1"><strong class="font-medium text-foreground">{stateName(s)}</strong> {stateHelp(s)}</span></li>)}
        <li class="flex gap-2"><span class="flex w-[18px] shrink-0 justify-center" aria-hidden="true"><Icon name="folder-fill" /></span><span class="-mt-1"><strong class="font-medium text-foreground">{t('Folder')}</strong> {t('Its mark shows the worst state of the hosts inside')}</span></li>
      </ul>
    </details>
  )
}

function readClosed(): Set<number> {
  try { return new Set((JSON.parse(localStorage.getItem(TREE_CLOSED_KEY) ?? '[]') as number[]).filter(Number.isFinite)) } catch { return new Set() }
}

/** Folders and hosts as a tree with a filter. Folders fold away, rows can be dragged, arrow keys move between rows. */
export function Tree({ targets, checks, alarms = [], selected, stepSeconds = 30, onPlace }: Props) {
  const [dragging, setDragging] = useState(0)
  const [hint, setHint] = useState<{ id: number; zone: Zone } | null>(null)
  const [closed, setClosed] = useState(readClosed)
  const [filter, setFilter] = useState('')
  // The row the keyboard was on last. The tree is one stop for the Tab key; the arrow keys move inside it.
  const [active, setActive] = useState(0)
  useEffect(() => { try { localStorage.setItem(TREE_CLOSED_KEY, JSON.stringify([...closed])) } catch { /* private mode keeps it for this page */ } }, [closed])
  const toggle = (id: number, open?: boolean) => setClosed((c) => {
    const n = new Set(c)
    if (open ?? n.has(id)) n.delete(id)
    else n.add(id)
    return n
  })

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
  const dnd = (x: Target) => (onPlace && !filter ? {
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

  const byId = useMemo(() => new Map(targets.map((x) => [x.id, x])), [targets])
  // A host with an alarm and every folder above it carry a marker.
  const alarming = new Set<number>()
  for (const a of alarms) for (let cur = byId.get(a.targetId); cur; cur = cur.parentId ? byId.get(cur.parentId) : undefined) alarming.add(cur.id)
  const states = new Map(targets.filter((x) => x.kind === 'host').map((x) => [x.id, summarize(checks, x.id)]))
  const inside = (id: number): Target[] => childrenOf(targets, id).flatMap((c) => (c.kind === 'folder' ? [c, ...inside(c.id)] : [c]))
  const below = (id: number): Target[] => inside(id).filter((x) => x.kind === 'host')
  // With a filter the matching items and the folders that lead to them stay, all open; a matching folder keeps its content.
  const q = filter.trim().toLowerCase()
  const keep = new Set<number>()
  if (q) {
    for (const x of targets) {
      if (!(`${x.name} ${x.kind === 'host' ? x.address : ''}`.toLowerCase().includes(q))) continue
      for (let cur: Target | undefined = x; cur; cur = cur.parentId ? byId.get(cur.parentId) : undefined) keep.add(cur.id)
      if (x.kind === 'folder') for (const c of inside(x.id)) keep.add(c.id)
    }
  }
  const marker = (id: number) => alarming.has(id) && <span class="ml-auto inline-flex text-bad" role="img" aria-label={t('Alarm active')}><Icon name="alarms" class="size-3.5" /></span>

  // Folder names are set stronger than host names, so the two read apart even without their marks.
  const rowClass = (x: Target, on: boolean) => cn(
    'flex h-8 min-w-0 flex-1 items-center gap-1.5 rounded-md px-1.5 text-[13px] focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring pointer-coarse:h-10',
    on ? 'bg-hover font-medium text-foreground' : cn(x.kind === 'folder' ? 'font-medium text-foreground' : 'text-muted-foreground hover:text-foreground', 'hover:bg-hover'),
    dragging === x.id && 'opacity-50',
    hint?.id === x.id && (hint.zone === 'into' ? 'ring-2 ring-ring' : hint.zone === 'before' ? 'shadow-[inset_0_2px_0_var(--ring)]' : 'shadow-[inset_0_-2px_0_var(--ring)]'),
  )

  // The rows on the screen, top to bottom. One of them takes the Tab key: the row the keyboard was on, else the
  // open host or folder, else the first row.
  const visible: number[] = []
  const walk = (parent: number) => {
    for (const x of childrenOf(targets, parent)) {
      if (q && !keep.has(x.id)) continue
      visible.push(x.id)
      if (x.kind === 'folder' && (Boolean(q) || !closed.has(x.id))) walk(x.id)
    }
  }
  walk(0)
  const tabStop = visible.includes(active) ? active : visible.includes(selected) ? selected : visible[0]
  const stop = (id: number) => (id === tabStop ? 0 : -1)

  const render = (parent: number, depth: number) => {
    const items = childrenOf(targets, parent).filter((x) => !q || keep.has(x.id))
    if (items.length === 0) return null
    return (
      <ul role={depth === 0 ? undefined : 'group'} class={cn(depth > 0 && 'ml-3 border-l')}>
        {items.map((x) => {
          if (x.kind === 'folder') {
            const open = Boolean(q) || !closed.has(x.id)
            const hosts = below(x.id)
            const state = hosts.length ? worst(hosts.map((h) => states.get(h.id)?.state ?? 'nodata')) : undefined
            const filled = targets.some((c) => c.parentId === x.id)
            return (
              <li key={x.id}>
                <div class="flex items-center">
                  {filled ? (
                    <button type="button" class="grid h-8 w-6 shrink-0 place-items-center rounded text-muted-foreground hover:bg-hover pointer-coarse:h-10" tabIndex={-1}
                      aria-expanded={open} aria-label={open ? t('Fold {name}', { name: x.name }) : t('Unfold {name}', { name: x.name })} onClick={() => toggle(x.id)}>
                      <Icon name={open ? 'down' : 'right'} class="size-3.5" />
                    </button>
                  ) : <span class="w-6 shrink-0" />}
                  <a href={targetPath(x)} onClick={linkClick} data-tree-row={x.id} data-folder="" aria-expanded={filled ? open : undefined} tabIndex={stop(x.id)}
                    class={rowClass(x, selected === x.id)} aria-current={selected === x.id ? 'page' : undefined} title={x.name} {...dnd(x)}>
                    <FolderGlyph state={state} />
                    <span class="truncate">{x.name}</span>
                    {marker(x.id)}
                  </a>
                  <span class="w-6 shrink-0 text-right text-[11px] text-muted-foreground num" aria-hidden="true">{hosts.length}</span>
                </div>
                {open && render(x.id, depth + 1)}
              </li>
            )
          }
          const summary = states.get(x.id) ?? summarize(checks, x.id)
          const label = hostLabel(summary, stepSeconds)
          return (
            <li key={x.id} class="pl-6">
              <a href={targetPath(x)} onClick={linkClick} data-tree-row={x.id} tabIndex={stop(x.id)} class={rowClass(x, selected === x.id)} {...dnd(x)}
                aria-current={selected === x.id ? 'page' : undefined} title={`${x.name} · ${label}`}>
                <span class="flex w-[18px] shrink-0 justify-center"><StateDot state={summary.state} label={label} /></span>
                <span class="truncate">{x.name}</span>
                {marker(x.id)}
              </a>
            </li>
          )
        })}
      </ul>
    )
  }

  // Up and down move between visible rows; left folds a folder or goes to its parent, right unfolds.
  const keys = (e: KeyboardEvent) => {
    const el = e.target as HTMLElement
    const id = Number(el.dataset.treeRow)
    if (!id || !['ArrowDown', 'ArrowUp', 'ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(e.key)) return
    const rows = [...(e.currentTarget as HTMLElement).querySelectorAll<HTMLElement>('[data-tree-row]')]
    const i = rows.indexOf(el)
    const x = byId.get(id)
    e.preventDefault()
    if (e.key === 'ArrowDown') rows[i + 1]?.focus()
    else if (e.key === 'ArrowUp') rows[i - 1]?.focus()
    else if (e.key === 'Home') rows[0]?.focus()
    else if (e.key === 'End') rows.at(-1)?.focus()
    else if (e.key === 'ArrowRight' && x?.kind === 'folder') { if (closed.has(id)) toggle(id, true); else rows[i + 1]?.focus() }
    else if (e.key === 'ArrowLeft') {
      if (x?.kind === 'folder' && !closed.has(id) && !q) toggle(id, false)
      else if (x?.parentId) rows.find((r) => Number(r.dataset.treeRow) === x.parentId)?.focus()
    }
  }

  if (targets.length === 0) return <p class="px-4 py-2 text-[13px] text-muted-foreground">{t('Nothing is monitored yet.')}</p>
  const tree = render(0, 0)
  return (
    <div class="space-y-1.5">
      <div class="px-2">
        <input type="search" class={cn(inputClass, 'h-8 text-[13px]')} placeholder={t('Filter by name or address')} aria-label={t('Filter hosts and folders')}
          value={filter} onInput={(e) => setFilter(e.currentTarget.value)} />
      </div>
      <nav aria-label={t('Monitored endpoints')} class="px-2" onKeyDown={keys}
        onFocusIn={(e) => { const id = Number((e.target as HTMLElement).dataset?.treeRow); if (id) setActive(id) }}>
        {tree ?? <p class="px-2 py-1 text-[13px] text-muted-foreground">{t('Nothing matches "{text}".', { text: filter.trim() })}</p>}
      </nav>
    </div>
  )
}
