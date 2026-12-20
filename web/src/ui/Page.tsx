import type { ComponentChildren } from 'preact'
import { cn } from './Button'

/** The frame of a page: the header with title and actions, then the content at a readable width. */
export function Page({ children, class: cls }: { children: ComponentChildren; class?: string }) {
  return <section class={cn('mx-auto w-full max-w-[1400px] px-4 pb-16 sm:px-6', cls)}>{children}</section>
}

export function PageHeader({ title, description, crumbs, badge, mark, actions, children }: {
  title: ComponentChildren
  /** Sits before the title and says what kind of thing the page shows. */
  mark?: ComponentChildren
  description?: ComponentChildren
  crumbs?: ComponentChildren
  badge?: ComponentChildren
  actions?: ComponentChildren
  /** Sits under the header row, for tabs. */
  children?: ComponentChildren
}) {
  return (
    <header class={cn('-mx-4 mb-6 border-b px-4 sm:-mx-6 sm:px-6', children ? 'pt-4' : 'py-4')}>
      {crumbs}
      <div class="flex flex-wrap items-center gap-x-3 gap-y-2">
        {mark && <span class="-mr-1 inline-flex">{mark}</span>}
        <h1 class="min-w-0 truncate text-xl font-semibold tracking-tight">{title}</h1>
        {badge}
        {description && <p class="min-w-0 text-muted-foreground">{description}</p>}
        {actions && <div class="ml-auto flex flex-wrap items-center gap-2">{actions}</div>}
      </div>
      {children && <div class="mt-3">{children}</div>}
    </header>
  )
}

/** A heading inside a page with an optional count and actions on the right. */
export function SectionTitle({ id, children, actions }: { id?: string; children: ComponentChildren; actions?: ComponentChildren }) {
  return (
    <div class="mb-3 flex items-center gap-2">
      <h2 id={id} class="text-sm font-semibold">{children}</h2>
      {actions && <div class="ml-auto flex items-center gap-2">{actions}</div>}
    </div>
  )
}
