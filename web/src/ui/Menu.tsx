import type { ComponentChildren } from 'preact'
import { useEffect, useRef, useState } from 'preact/hooks'
import { Icon, type IconName } from '../components/Icon'
import { buttonClass, cn, type Size, type Variant } from './Button'

/** Closes an open layer on Escape and on a press outside of it; focus goes back to the trigger. */
function useDismiss(open: boolean, close: (refocus: boolean) => void, ...inside: Array<{ current: HTMLElement | null }>) {
  useEffect(() => {
    if (!open) return
    const down = (e: PointerEvent) => { if (!inside.some((r) => r.current?.contains(e.target as Node))) close(false) }
    const key = (e: KeyboardEvent) => { if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); close(true) } }
    document.addEventListener('pointerdown', down, true)
    document.addEventListener('keydown', key, true)
    return () => { document.removeEventListener('pointerdown', down, true); document.removeEventListener('keydown', key, true) }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open])
}

export interface MenuItem { label: string; onSelect: () => void; icon?: IconName; danger?: boolean; disabled?: boolean; hint?: string }

interface MenuProps {
  label: string
  items: Array<MenuItem | 'separator' | false | null | undefined>
  icon?: IconName
  text?: ComponentChildren
  variant?: Variant
  size?: Size
  align?: 'start' | 'end'
  class?: string
}

/** A button that opens a list of actions. Arrow keys, Home and End move, Enter runs, Escape closes. */
export function Menu({ label, items, icon = 'more', text, variant = 'ghost', size, align = 'end', class: cls }: MenuProps) {
  const [open, setOpen] = useState(false)
  const trigger = useRef<HTMLButtonElement>(null)
  const list = useRef<HTMLDivElement>(null)
  const close = (refocus: boolean) => { setOpen(false); if (refocus) trigger.current?.focus() }
  useDismiss(open, close, trigger, list)
  useEffect(() => { if (open) list.current?.querySelector<HTMLElement>('[role="menuitem"]:not([disabled])')?.focus() }, [open])

  const keys = (e: KeyboardEvent) => {
    const all = [...(list.current?.querySelectorAll<HTMLElement>('[role="menuitem"]:not([disabled])') ?? [])]
    const i = all.indexOf(document.activeElement as HTMLElement)
    const to = e.key === 'ArrowDown' ? (i + 1) % all.length : e.key === 'ArrowUp' ? (i - 1 + all.length) % all.length : e.key === 'Home' ? 0 : e.key === 'End' ? all.length - 1 : -1
    if (e.key === 'Tab') return close(false)
    if (to < 0) return
    e.preventDefault()
    all[to]?.focus()
  }
  const shown = items.filter(Boolean) as Array<MenuItem | 'separator'>
  return (
    <div class={cn('relative inline-flex', cls)}>
      <button ref={trigger} type="button" aria-haspopup="menu" aria-expanded={open} aria-label={text ? undefined : label} title={text ? undefined : label}
        class={buttonClass(variant, size ?? (text ? 'md' : 'icon-sm'))}
        onClick={() => setOpen(!open)}
        onKeyDown={(e) => { if (e.key === 'ArrowDown' && !open) { e.preventDefault(); setOpen(true) } }}>
        {icon && <Icon name={icon} />}{text}
      </button>
      {open && (
        <div ref={list} role="menu" aria-label={label} onKeyDown={keys}
          class={cn('absolute top-full z-50 mt-1 min-w-48 rounded-lg border bg-popover p-1 text-sm shadow-lg', align === 'end' ? 'right-0' : 'left-0')}>
          {shown.map((item, i) => item === 'separator'
            ? <div key={`s${i}`} role="separator" class="-mx-1 my-1 h-px bg-border" />
            : (
              <button key={item.label} type="button" role="menuitem" tabIndex={-1} disabled={item.disabled}
                onClick={() => { close(true); item.onSelect() }}
                class={cn('flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left outline-none hover:bg-hover focus:bg-hover disabled:opacity-50',
                  item.danger && 'text-bad')}>
                {item.icon && <Icon name={item.icon} />}
                <span class="flex-1">{item.label}</span>
                {item.hint && <span class="text-xs text-muted-foreground">{item.hint}</span>}
              </button>
            ))}
        </div>
      )}
    </div>
  )
}

/** A layer under a trigger for a small form or a choice. `trigger` gets the open state and a toggle. */
export function Popover({ trigger, children, align = 'start', label, class: cls }: {
  trigger: (open: boolean, toggle: () => void) => ComponentChildren
  children: (close: () => void) => ComponentChildren
  align?: 'start' | 'end'
  label: string
  class?: string
}) {
  const [open, setOpen] = useState(false)
  const wrap = useRef<HTMLDivElement>(null)
  const panel = useRef<HTMLDivElement>(null)
  const close = (refocus: boolean) => { setOpen(false); if (refocus) wrap.current?.querySelector<HTMLElement>('button')?.focus() }
  useDismiss(open, close, wrap)
  useEffect(() => { if (open) panel.current?.querySelector<HTMLElement>('input, select, button')?.focus() }, [open])
  return (
    <div ref={wrap} class={cn('relative inline-flex', cls)}>
      {trigger(open, () => setOpen(!open))}
      {open && (
        <div ref={panel} role="dialog" aria-label={label} class={cn('absolute top-full z-50 mt-1 w-max max-w-[min(24rem,90vw)] rounded-lg border bg-popover p-3 shadow-lg', align === 'end' ? 'right-0' : 'left-0')}>
          {children(() => close(true))}
        </div>
      )}
    </div>
  )
}
