import { useEffect, useMemo, useRef, useState } from 'preact/hooks'
import type { Check, Target } from '../api'
import { PALETTE_RESULTS } from '../defaults'
import { t } from '../i18n'
import { rankItems } from '../palette'
import { navigate } from '../router'
import { pathOf, targetPath } from '../state'
import { numbersOf, summarize } from '../status'
import { folderSummary } from './Overview'
import { cn } from '../ui/Button'
import { Kbd } from '../ui/Controls'
import { Icon, type IconName } from './Icon'
import { FolderGlyph, StateDot } from './Tree'

export interface PaletteAction { id: string; text: string; icon: IconName; run: () => void; keys?: string }

interface Entry { key: string; group: string; text: string; hint?: string; icon?: IconName; target?: Target; folderId?: number; run: () => void }

interface Props {
  targets: Target[]
  checks: Check[]
  pages: Array<{ href: string; text: string; icon: IconName }>
  actions: PaletteAction[]
  onClose: () => void
}

/** Jumps to any host, folder or page, or runs an action, by typing a few letters. */
export function CommandPalette({ targets, checks, pages, actions, onClose }: Props) {
  const ref = useRef<HTMLDialogElement>(null)
  const input = useRef<HTMLInputElement>(null)
  const [query, setQuery] = useState('')
  const [active, setActive] = useState(0)
  useEffect(() => {
    const back = document.activeElement as HTMLElement | null
    if (ref.current && !ref.current.open) ref.current.showModal()
    input.current?.focus()
    return () => back?.focus?.()
  }, [])

  const all = useMemo<Entry[]>(() => [
    ...targets.filter((x) => x.kind === 'host').map((x) => ({ key: `h${x.id}`, group: t('Hosts'), text: x.name, hint: [x.address, pathOf(targets, x.parentId)].filter(Boolean).join(' · '), target: x, run: () => navigate(targetPath(x)) })),
    ...targets.filter((x) => x.kind === 'folder').map((x) => ({ key: `f${x.id}`, group: t('Folders'), text: x.name, hint: pathOf(targets, x.parentId), folderId: x.id, run: () => navigate(targetPath(x)) })),
    ...pages.map((p) => ({ key: `p${p.href}`, group: t('Pages'), text: p.text, icon: p.icon, run: () => navigate(p.href) })),
    ...actions.map((a) => ({ key: `a${a.id}`, group: t('Actions'), text: a.text, icon: a.icon, hint: a.keys, run: a.run })),
  ], [targets, pages, actions])

  const groups = useMemo(() => {
    const ranked = rankItems(query, all)
    const out = new Map<string, Entry[]>()
    for (const e of ranked) {
      const list = out.get(e.group) ?? []
      if (list.length < PALETTE_RESULTS) out.set(e.group, [...list, e])
    }
    return [...out]
  }, [all, query])
  const flat = groups.flatMap(([, list]) => list)
  useEffect(() => setActive(0), [query])

  const choose = (e?: Entry) => { if (!e) return; onClose(); e.run() }
  const keys = (e: KeyboardEvent) => {
    if (e.key === 'ArrowDown') { e.preventDefault(); setActive((i) => Math.min(flat.length - 1, i + 1)) }
    else if (e.key === 'ArrowUp') { e.preventDefault(); setActive((i) => Math.max(0, i - 1)) }
    else if (e.key === 'Enter') { e.preventDefault(); choose(flat[active]) }
  }
  useEffect(() => { ref.current?.querySelector('[aria-selected="true"]')?.scrollIntoView?.({ block: 'nearest' }) }, [active])
  const optionId = (e: Entry) => `palette-${e.key}`

  return (
    <dialog ref={ref} aria-label={t('Search')} onClose={onClose} onCancel={(e) => { e.preventDefault(); onClose() }}
      onClick={(e) => { if (e.target === ref.current) onClose() }}
      class="mx-auto mt-[12vh] w-[min(36rem,calc(100vw-2rem))] bg-transparent p-0 text-foreground backdrop:bg-backdrop">
      <div class="overflow-hidden rounded-xl border bg-popover shadow-2xl">
        <div class="flex items-center gap-2 border-b px-3">
          <Icon name="search" class="text-muted-foreground" />
          <input ref={input} role="combobox" aria-expanded="true" aria-controls="palette-list" aria-autocomplete="list"
            aria-activedescendant={flat[active] ? optionId(flat[active]!) : undefined} aria-label={t('Search hosts, folders, pages and actions')}
            placeholder={t('Search hosts, folders, pages and actions…')} value={query} onInput={(e) => setQuery(e.currentTarget.value)} onKeyDown={keys}
            class="h-12 flex-1 bg-transparent text-[15px] outline-none placeholder:text-muted-foreground" />
          <Kbd>Esc</Kbd>
        </div>
        <div id="palette-list" role="listbox" aria-label={t('Results')} class="max-h-[min(26rem,60vh)] overflow-y-auto p-1.5">
          {flat.length === 0 && <p class="px-3 py-6 text-center text-muted-foreground">{t('Nothing matches "{text}". Try part of the name or the address.', { text: query.trim() })}</p>}
          {groups.map(([group, list]) => (
            <div key={group} role="group" aria-label={group}>
              <p class="px-2 pb-1 pt-2 text-xs font-medium text-muted-foreground" aria-hidden="true">{group}</p>
              {list.map((e) => {
                const on = flat[active] === e
                const summary = e.target ? summarize(checks, e.target.id) : undefined
                const numbers = summary?.main ? numbersOf(summary.main.row.status) : ''
                return (
                  <div key={e.key} id={optionId(e)} role="option" aria-selected={on} onMouseMove={() => setActive(flat.indexOf(e))} onClick={() => choose(e)}
                    class={cn('flex cursor-pointer items-center gap-2.5 rounded-md px-2 py-2', on && 'bg-hover')}>
                    <span class="flex w-[18px] shrink-0 justify-center">
                      {summary ? <StateDot state={summary.state} /> : e.folderId ? <FolderGlyph state={folderSummary(targets, checks, e.folderId).state} ground="bg-popover" /> : e.icon && <Icon name={e.icon} class="text-muted-foreground" />}
                    </span>
                    <span class="truncate font-medium">{e.text}</span>
                    {e.hint && <span class="truncate text-xs text-muted-foreground">{e.hint}</span>}
                    {numbers && <span class="ml-auto shrink-0 text-xs text-muted-foreground num">{numbers}</span>}
                  </div>
                )
              })}
            </div>
          ))}
        </div>
        <div class="flex items-center gap-3 border-t px-3 py-2 text-xs text-muted-foreground">
          <span class="inline-flex items-center gap-1"><Kbd>↑</Kbd><Kbd>↓</Kbd>{t('move')}</span>
          <span class="inline-flex items-center gap-1"><Kbd>↵</Kbd>{t('open')}</span>
        </div>
      </div>
    </dialog>
  )
}
