import { ApiError } from '../api'

/** Shows what went wrong and what to do next. Accepts an ApiError or plain text. */
export function Alert({ error, kind = 'error' }: { error: unknown; kind?: 'error' | 'warning' | 'info' }) {
  if (!error) return null
  const message = error instanceof ApiError ? error.message : error instanceof Error ? error.message : String(error)
  const hint = error instanceof ApiError ? error.hint : ''
  return (
    <div class={`alert alert-${kind}`} role={kind === 'error' ? 'alert' : 'status'}>
      <strong>{message}</strong>
      {hint && <span> {hint}</span>}
    </div>
  )
}
