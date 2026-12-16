import type { ComponentChildren } from 'preact'
import { useEffect, useState } from 'preact/hooks'
import { TOAST_SECONDS } from '../defaults'
import { t } from '../i18n'
import { Icon } from '../components/Icon'
import { Button, buttonClass, cn } from './Button'
import { Dialog } from './Dialog'

/* ---------- Confirm ---------- */

export interface ConfirmRequest {
  title: string
  body: ComponentChildren
  action: string
  danger?: boolean
  /** When set, the action stays disabled until this text is typed, for steps that remove a lot. */
  typeToConfirm?: string
}
type Pending = ConfirmRequest & { resolve: (ok: boolean) => void }
let showConfirm: ((p: Pending) => void) | null = null

/** Asks before a step that changes or removes something; resolves true only when the person agrees. */
export function confirmAction(request: ConfirmRequest): Promise<boolean> {
  return new Promise((resolve) => {
    if (!showConfirm) {
      // Without a host on the page there is nobody to ask, so nothing happens.
      console.error('confirmAction needs <ConfirmHost /> on the page')
      return resolve(false)
    }
    showConfirm({ ...request, resolve })
  })
}

/** Draws the confirmation that confirmAction asks for. Mount it once. */
export function ConfirmHost() {
  const [pending, setPending] = useState<Pending | null>(null)
  const [typed, setTyped] = useState('')
  useEffect(() => { showConfirm = (p) => { setTyped(''); setPending(p) }; return () => { showConfirm = null } }, [])
  if (!pending) return null
  const done = (ok: boolean) => { pending.resolve(ok); setPending(null) }
  const blocked = pending.typeToConfirm !== undefined && typed.trim() !== pending.typeToConfirm
  return (
    <Dialog title={pending.title} onClose={() => done(false)} onSubmit={() => { if (!blocked) done(true) }}
      footer={<>
        <Button onClick={() => done(false)}>{t('Cancel')}</Button>
        <Button type="submit" variant={pending.danger ? 'destructive' : 'default'} disabled={blocked}>{pending.action}</Button>
      </>}>
      <div class="space-y-3 text-muted-foreground">
        <div>{pending.body}</div>
        {pending.typeToConfirm !== undefined && (
          <label class="block space-y-1.5">
            <span class="text-foreground">{t('Type {name} to confirm.', { name: pending.typeToConfirm })}</span>
            <input class={inputClass} value={typed} onInput={(e) => setTyped(e.currentTarget.value)} autoComplete="off" spellcheck={false} />
          </label>
        )}
      </div>
    </Dialog>
  )
}

/* ---------- Toast ---------- */

export type ToastKind = 'info' | 'ok' | 'error'
interface ToastItem { id: number; text: string; detail?: string; kind: ToastKind }
let nextId = 1
let pushToast: ((item: ToastItem) => void) | null = null

/** Reports a result in a corner. Notes and successes close by themselves; errors stay until closed. */
export function toast(text: string, opts: { kind?: ToastKind; detail?: string } = {}): void {
  pushToast?.({ id: nextId++, text, detail: opts.detail, kind: opts.kind ?? 'info' })
}

/** Draws the toasts. Mount it once. */
export function Toaster() {
  const [items, setItems] = useState<ToastItem[]>([])
  const drop = (id: number) => setItems((all) => all.filter((x) => x.id !== id))
  useEffect(() => {
    pushToast = (item) => {
      setItems((all) => [...all, item])
      if (item.kind !== 'error') setTimeout(() => drop(item.id), TOAST_SECONDS * 1000)
    }
    return () => { pushToast = null }
  }, [])
  return (
    <div class="pointer-events-none fixed bottom-4 right-4 z-[60] flex w-[min(24rem,calc(100vw-2rem))] flex-col gap-2" aria-live="polite">
      {items.map((x) => (
        <div key={x.id} role={x.kind === 'error' ? 'alert' : 'status'}
          class={cn('pointer-events-auto flex items-start gap-3 rounded-lg border bg-popover p-3 shadow-lg', x.kind === 'error' && 'border-bad/40')}>
          <span class={cn('mt-0.5', x.kind === 'error' ? 'text-bad' : x.kind === 'ok' ? 'text-ok' : 'text-muted-foreground')}>
            <Icon name={x.kind === 'error' ? 'alert' : x.kind === 'ok' ? 'check' : 'info'} />
          </span>
          <div class="min-w-0 flex-1">
            <p class="font-medium">{x.text}</p>
            {x.detail && <p class="mt-0.5 text-muted-foreground">{x.detail}</p>}
          </div>
          <button type="button" class={buttonClass('ghost', 'icon-sm', '-m-1 size-7')} aria-label={t('Close')} onClick={() => drop(x.id)}><Icon name="close" /></button>
        </div>
      ))}
    </div>
  )
}

/* ---------- Fields ---------- */

export const inputClass = 'h-9 w-full min-w-0 rounded-md border border-input bg-card px-3 text-sm shadow-xs placeholder:text-muted-foreground disabled:opacity-50 aria-invalid:border-bad'

/** A label with its control, a help text and an error that says what to change. */
export function Field({ label, help, error, children, class: cls }: { label: ComponentChildren; help?: ComponentChildren; error?: string; children: ComponentChildren; class?: string }) {
  return (
    <div class={cn('space-y-1.5', cls)}>
      <label class="block space-y-1.5">
        <span class="block text-sm font-medium">{label}</span>
        {children}
      </label>
      {help && !error && <p class="text-xs text-muted-foreground">{help}</p>}
      {error && <p class="text-xs text-bad" role="alert">{error}</p>}
    </div>
  )
}

/** A read-only value with a button that copies it. If the browser refuses, the text gets selected for copying. */
export function CopyField({ label, value, multiline }: { label: string; value: string; multiline?: boolean }) {
  const copy = async (e: Event) => {
    const box = (e.currentTarget as HTMLElement).parentElement?.querySelector<HTMLInputElement | HTMLTextAreaElement>('input, textarea')
    try {
      await navigator.clipboard.writeText(value)
      toast(t('{what} is copied.', { what: label }), { kind: 'ok' })
    } catch {
      box?.select()
      toast(t('The browser did not allow copying.'), { detail: t('The text is selected: press Ctrl C to copy it.') })
    }
  }
  return (
    <div class="space-y-1.5">
      <span class="block text-sm font-medium">{label}</span>
      <div class="flex gap-2">
        {multiline
          ? <textarea readOnly aria-label={label} value={value} rows={Math.min(6, value.split('\n').length + 1)} class={cn(inputClass, 'h-auto py-2 font-mono text-xs')} />
          : <input readOnly aria-label={label} value={value} class={cn(inputClass, 'font-mono text-xs')} />}
        <Button onClick={copy} aria-label={t('Copy {what}', { what: label })}><Icon name="copy" />{t('Copy')}</Button>
      </div>
    </div>
  )
}
