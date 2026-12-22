import type { ComponentChildren } from 'preact'
import { useId, useRef } from 'preact/hooks'
import { cn } from './Button'

export type Tone = 'ok' | 'warn' | 'bad' | 'none' | 'neutral'

const TONE_PILL: Record<Tone, string> = {
  ok: 'border-ok/25 bg-ok-soft text-ok',
  warn: 'border-warn/25 bg-warn-soft text-warn',
  bad: 'border-bad/25 bg-bad-soft text-bad',
  none: 'border-border bg-muted text-none',
  neutral: 'border-border text-muted-foreground',
}
export const TONE_DOT: Record<Tone, string> = { ok: 'bg-ok-dot', warn: 'bg-warn-dot', bad: 'bg-bad-dot', none: 'bg-none-dot', neutral: 'bg-none-dot' }
export const TONE_TEXT: Record<Tone, string> = { ok: 'text-ok', warn: 'text-warn', bad: 'text-bad', none: 'text-none', neutral: 'text-muted-foreground' }

const TONE_BORDER: Record<Tone, string> = { ok: 'border-ok-dot', warn: 'border-warn-dot', bad: 'border-bad-dot', none: 'border-none-dot', neutral: 'border-none-dot' }

/** One shape per state, so a mark reads without its colour: circle answers, triangle degraded, square down, and
    outlines for a check that cannot run (square), a missing measurement (ring) and a switched-off check (faint ring). */
function markShape(tone: Tone, state?: string): string {
  if (state === 'error') return cn('rounded-[1px] border-2', TONE_BORDER[tone])
  if (state === 'off') return cn('rounded-full border-2 opacity-60', TONE_BORDER[tone])
  switch (tone) {
    case 'ok': return cn('rounded-full', TONE_DOT[tone])
    case 'warn': return cn('[clip-path:polygon(50%_0,100%_100%,0_100%)]', TONE_DOT[tone])
    case 'bad': return cn('rounded-[1px]', TONE_DOT[tone])
    default: return cn('rounded-full border-2', TONE_BORDER[tone])
  }
}

/** A state mark. It always comes with text next to it or a label for screen readers. */
export function Dot({ tone, label, class: cls, state }: { tone: Tone; label?: string; class?: string; state?: string }) {
  return <span data-state={state} class={cn('inline-block size-[9px] shrink-0', markShape(tone, state), cls)} role={label ? 'img' : undefined} aria-label={label} aria-hidden={label ? undefined : true} />
}

/** A pill with a state dot and text. */
export function Badge({ tone, children, dot = true, class: cls }: { tone: Tone; children: ComponentChildren; dot?: boolean; class?: string }) {
  return (
    <span class={cn('inline-flex items-center gap-1.5 whitespace-nowrap rounded-full border px-2 py-0.5 text-xs font-medium', TONE_PILL[tone], cls)}>
      {dot && <Dot tone={tone} />}
      {children}
    </span>
  )
}

/** A count in a small round label, red when it asks for attention. */
export function Count({ n, urgent, label }: { n: number; urgent?: boolean; label?: string }) {
  return <span class={cn('ml-auto rounded-full px-1.5 text-[11px] font-semibold num', urgent ? 'bg-bad-dot text-white' : 'bg-muted text-muted-foreground')} aria-label={label}>{n}</span>
}

/** An on/off switch with its label to the right. */
export function Switch({ checked, onChange, label, disabled, hideLabel, id }: { checked: boolean; onChange: (next: boolean) => void; label: string; disabled?: boolean; hideLabel?: boolean; id?: string }) {
  return (
    <button id={id} type="button" role="switch" aria-checked={checked} disabled={disabled} onClick={() => onChange(!checked)}
      class="group touch-area inline-flex items-center gap-2 rounded-md text-[13px] text-muted-foreground hover:text-foreground disabled:opacity-50">
      <span class={cn('relative inline-flex h-5 w-9 shrink-0 rounded-full border border-transparent transition-colors', checked ? 'bg-primary' : 'bg-input')}>
        <span class={cn('absolute top-0.5 size-3.5 rounded-full bg-background shadow transition-transform', checked ? 'translate-x-4.5' : 'translate-x-0.5')} />
      </span>
      {hideLabel ? <span class="sr-only">{label}</span> : label}
    </button>
  )
}

export interface Option { id: string; label: string; short?: string; title?: string }

/** A row of mutually exclusive buttons, for few choices that are worth seeing at once. */
export function Segmented({ label, options, value, onChange, compact, class: cls }: { label: string; options: Option[]; value: string | null; onChange: (id: string) => void; compact?: boolean; class?: string }) {
  return (
    <div role="group" aria-label={label} class={cn('inline-flex rounded-md bg-muted p-0.5', cls)}>
      {options.map((o) => (
        <button key={o.id} type="button" aria-pressed={value === o.id} title={o.title} aria-label={compact && o.short ? o.label : undefined}
          onClick={() => onChange(o.id)}
          class={cn('h-8 whitespace-nowrap rounded px-3 text-[13px] font-medium transition-colors',
            value === o.id ? 'bg-card text-foreground shadow-xs' : 'text-muted-foreground hover:text-foreground')}>
          {compact && o.short ? o.short : o.label}
        </button>
      ))}
    </div>
  )
}

export interface TabItem { id: string; label: string; count?: number }

/** Tabs after the WAI pattern: arrow keys, Home and End move between them, the panel follows. */
export function Tabs({ label, tabs, value, onChange, children, class: cls, id }: { label: string; tabs: TabItem[]; value: string; onChange: (id: string) => void; children?: ComponentChildren; class?: string; /** Base of the ids, for a panel the page renders itself as `${id}-panel`. */ id?: string }) {
  const generated = useId()
  const base = id ?? generated
  const list = useRef<HTMLDivElement>(null)
  const move = (e: KeyboardEvent, i: number) => {
    const last = tabs.length - 1
    const next = e.key === 'ArrowRight' ? (i === last ? 0 : i + 1) : e.key === 'ArrowLeft' ? (i === 0 ? last : i - 1) : e.key === 'Home' ? 0 : e.key === 'End' ? last : -1
    if (next < 0) return
    e.preventDefault()
    onChange(tabs[next]!.id)
    list.current?.querySelectorAll<HTMLElement>('[role="tab"]')[next]?.focus()
  }
  return (
    <>
      <div ref={list} role="tablist" aria-label={label} class={cn('-mb-px flex gap-5 overflow-x-auto', cls)}>
        {tabs.map((tab, i) => {
          const on = tab.id === value
          return (
            <button key={tab.id} type="button" role="tab" id={`${base}-${tab.id}`} aria-selected={on} aria-controls={`${base}-panel`} tabIndex={on ? 0 : -1}
              onClick={() => onChange(tab.id)} onKeyDown={(e) => move(e, i)}
              class={cn('inline-flex items-center gap-1.5 whitespace-nowrap border-b-2 pb-2.5 pt-1 text-sm font-medium transition-colors',
                on ? 'border-foreground text-foreground' : 'border-transparent text-muted-foreground hover:text-foreground')}>
              {tab.label}
              {tab.count !== undefined && <span class="rounded bg-muted px-1.5 text-xs text-muted-foreground num">{tab.count}</span>}
            </button>
          )
        })}
      </div>
      {children !== undefined && <div role="tabpanel" id={`${base}-panel`} aria-labelledby={`${base}-${value}`} tabIndex={0} class="outline-none">{children}</div>}
    </>
  )
}

/** A keyboard key. */
export function Kbd({ children }: { children: ComponentChildren }) {
  return <kbd class="inline-flex h-5 min-w-5 items-center justify-center rounded border border-border bg-muted px-1 font-sans text-[11px] font-medium text-muted-foreground">{children}</kbd>
}

/** A grey block in the shape of content that is still loading. */
export function Skeleton({ class: cls }: { class?: string }) {
  return <div class={cn('animate-pulse rounded-md bg-muted motion-reduce:animate-none', cls)} aria-hidden="true" />
}

/** A bordered surface. */
export function Card({ children, class: cls }: { children: ComponentChildren; class?: string }) {
  return <div class={cn('rounded-xl border bg-card shadow-xs', cls)}>{children}</div>
}

/** An empty place that says why it is empty and what to do. */
export function Empty({ title, body, action, class: cls }: { title: string; body?: ComponentChildren; action?: ComponentChildren; class?: string }) {
  return (
    <div class={cn('flex flex-col items-center gap-2 rounded-xl border border-dashed px-6 py-10 text-center', cls)}>
      <p class="font-medium">{title}</p>
      {body && <p class="max-w-prose text-muted-foreground">{body}</p>}
      {action && <div class="mt-2 flex flex-wrap justify-center gap-2">{action}</div>}
    </div>
  )
}
