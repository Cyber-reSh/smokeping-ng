import type { ComponentChildren } from 'preact'
import { useEffect, useId, useRef } from 'preact/hooks'
import { t } from '../i18n'
import { Icon } from '../components/Icon'
import { buttonClass, cn } from './Button'

interface LayerProps {
  title: string
  description?: ComponentChildren
  onClose: () => void
  children?: ComponentChildren
  footer?: ComponentChildren
  /** Fires on submit of the form that wraps the body; the dialog stays open until onClose. */
  onSubmit?: (e: Event) => void
  wide?: boolean
}

/** A native modal dialog: the browser keeps focus inside and Escape closes it. */
function Layer({ title, description, onClose, children, footer, onSubmit, wide, side }: LayerProps & { side: boolean }) {
  const ref = useRef<HTMLDialogElement>(null)
  const id = useId()
  useEffect(() => {
    const d = ref.current
    if (d && !d.open) d.showModal()
    const back = document.activeElement as HTMLElement | null
    return () => back?.focus?.()
  }, [])
  const body = (
    <>
      <header class={cn('flex items-start gap-3', side ? 'border-b px-5 py-4' : 'px-5 pt-5')}>
        <div class="min-w-0 flex-1">
          <h2 id={`${id}-title`} class="text-base font-semibold">{title}</h2>
          {description && <p class="mt-1 text-muted-foreground">{description}</p>}
        </div>
        <button type="button" class={buttonClass('ghost', 'icon-sm', '-mr-2 -mt-1')} aria-label={t('Close')} onClick={onClose}><Icon name="close" /></button>
      </header>
      <div class={cn('px-5', side ? 'flex-1 overflow-y-auto py-4' : 'py-4')}>{children}</div>
      {footer && <footer class={cn('flex flex-wrap justify-end gap-2 px-5', side ? 'border-t py-3' : 'pb-5')}>{footer}</footer>}
    </>
  )
  return (
    <dialog ref={ref} aria-labelledby={`${id}-title`} onClose={onClose} onCancel={(e) => { e.preventDefault(); onClose() }}
      onClick={(e) => { if (e.target === ref.current) onClose() }}
      class={cn('m-0 max-h-none max-w-none bg-transparent p-0 text-foreground backdrop:bg-backdrop',
        side ? 'ml-auto h-dvh w-full sm:w-[min(36rem,100vw)]' : 'm-auto w-[min(32rem,calc(100vw-2rem))]', wide && !side && 'w-[min(48rem,calc(100vw-2rem))]')}>
      {onSubmit
        ? <form method="dialog" onSubmit={(e) => { e.preventDefault(); onSubmit(e) }} class={cn('flex flex-col border bg-card shadow-xl', side ? 'h-full' : 'max-h-[85dvh] rounded-xl')}>{body}</form>
        : <div class={cn('flex flex-col border bg-card shadow-xl', side ? 'h-full' : 'max-h-[85dvh] rounded-xl')}>{body}</div>}
    </dialog>
  )
}

/** A centred dialog for a short task. */
export function Dialog(props: LayerProps) { return <Layer {...props} side={false} /> }

/** A panel from the right for longer forms; the page stays visible next to it. */
export function Sheet(props: LayerProps) { return <Layer {...props} side /> }
