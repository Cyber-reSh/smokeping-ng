import type { Notice } from '../api'
import { cn } from '../ui/Button'
import { Icon } from './Icon'

const STYLE = {
  error: 'border-bad/30 bg-bad-soft text-bad',
  warning: 'border-warn/30 bg-warn-soft text-warn',
  info: 'border-brand/30 bg-brand-soft text-brand',
} as const

const isNotice = (x: unknown): x is Notice => typeof x === 'object' && x !== null && 'message' in x && 'hint' in x

/** Shows what went wrong and what to do next. Accepts an ApiError, a warning of the server or plain text. */
export function Alert({ error, kind = 'error' }: { error: unknown; kind?: 'error' | 'warning' | 'info' }) {
  if (!error) return null
  const message = isNotice(error) || error instanceof Error ? error.message : String(error)
  const hint = isNotice(error) ? error.hint : ''
  return (
    <div class={cn('flex gap-2.5 rounded-lg border px-3 py-2.5 text-[13px]', STYLE[kind])} role={kind === 'error' ? 'alert' : 'status'}>
      <Icon name={kind === 'info' ? 'info' : 'alert'} class="mt-0.5 size-4 shrink-0" />
      <p class="min-w-0"><strong class="font-medium">{message}</strong>{hint && <span class="text-foreground/80"> {hint}</span>}</p>
    </div>
  )
}
