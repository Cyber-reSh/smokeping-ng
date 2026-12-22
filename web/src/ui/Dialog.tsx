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
  /** Room for a longer form or a list. */
  wide?: boolean
}

/** A native modal dialog in the middle of the screen: the browser keeps focus inside and Escape closes it.
 * Title and footer stay in place; a long body scrolls between them. A click beside the dialog closes it while
 * nothing was typed into it; after that only the buttons and Escape close it, so a stray click loses no text. */
export function Dialog({ title, description, onClose, children, footer, onSubmit, wide }: LayerProps) {
  const ref = useRef<HTMLDialogElement>(null)
  const id = useId()
  // Something was typed or chosen in the dialog.
  const touched = useRef(false)
  // The pointer went down beside the dialog; a drag that began inside it and ends outside is no click beside it.
  const pressedBeside = useRef(false)
  useEffect(() => {
    // Opening moves the focus into the dialog, so the control that had it is read first.
    const back = document.activeElement as HTMLElement | null
    const d = ref.current
    if (d && !d.open) d.showModal()
    return () => back?.focus?.()
  }, [])
  const body = (
    <>
      <header class={cn('flex items-start gap-3 px-5', wide ? 'border-b py-4' : 'pt-5')}>
        <div class="min-w-0 flex-1">
          <h2 id={`${id}-title`} class="text-base font-semibold">{title}</h2>
          {description && <p class="mt-1 text-muted-foreground">{description}</p>}
        </div>
        <button type="button" class={buttonClass('ghost', 'icon-sm', '-mr-2 -mt-1')} aria-label={t('Close')} onClick={onClose}><Icon name="close" /></button>
      </header>
      <div class="min-h-0 overflow-y-auto px-5 py-4">{children}</div>
      {footer && <footer class={cn('flex flex-wrap justify-end gap-2 px-5', wide ? 'border-t py-3' : 'pb-5')}>{footer}</footer>}
    </>
  )
  const frame = 'flex max-h-[calc(100dvh-2rem)] flex-col rounded-xl border bg-card shadow-xl'
  return (
    <dialog ref={ref} aria-labelledby={`${id}-title`} onClose={onClose} onCancel={(e) => { e.preventDefault(); onClose() }}
      onInput={() => { touched.current = true }}
      onPointerDown={(e) => { pressedBeside.current = e.target === ref.current }}
      onClick={(e) => { if (e.target === ref.current && pressedBeside.current && !touched.current) onClose() }}
      class={cn('m-auto max-h-none max-w-none bg-transparent p-0 text-foreground backdrop:bg-backdrop',
        wide ? 'w-[min(40rem,calc(100vw-2rem))]' : 'w-[min(32rem,calc(100vw-2rem))]')}>
      {onSubmit
        ? <form method="dialog" onSubmit={(e) => { e.preventDefault(); onSubmit(e) }} class={frame}>{body}</form>
        : <div class={frame}>{body}</div>}
    </dialog>
  )
}
