import type { ComponentChildren } from 'preact'
import { useEffect } from 'preact/hooks'
import { PRODUCT_NAME } from '../defaults'
import { cn } from './Button'

/** The frame of a page: the header with title and actions, then the content. A page of text and forms holds to
 * a readable width; with `wide` a page of graphs or cards uses a wide screen as well. Both widths are tokens of
 * the theme (--page-max, --page-max-wide). */
export function Page({ children, wide, class: cls }: { children: ComponentChildren; wide?: boolean; class?: string }) {
  return <section class={cn('mx-auto w-full px-4 pb-16 sm:px-6', wide ? 'max-w-(--page-max-wide)' : 'max-w-(--page-max)', cls)}>{children}</section>
}

/** Names the page in the browser tab, so tabs, the history and bookmarks tell the pages apart. */
export function usePageTitle(name: string) {
  useEffect(() => { document.title = name ? `${name} · ${PRODUCT_NAME}` : PRODUCT_NAME }, [name])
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
  usePageTitle(typeof title === 'string' ? title : '')
  return (
    <header class={cn('-mx-4 mb-6 border-b px-4 short:mb-3 sm:-mx-6 sm:px-6', children ? 'pt-4 short:pt-2' : 'py-4 short:py-2')}>
      {crumbs}
      <div class="flex flex-wrap items-center gap-x-3 gap-y-2">
        {mark && <span class="-mr-1 inline-flex">{mark}</span>}
        {/* On a phone a long name wraps onto up to three lines; from the sm width on it stays on one line. */}
        <h1 class="min-w-0 text-xl font-semibold tracking-tight max-sm:line-clamp-3 max-sm:break-words sm:truncate" title={typeof title === 'string' ? title : undefined}>{title}</h1>
        {badge}
        {description && <p class="min-w-0 break-words text-muted-foreground">{description}</p>}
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
