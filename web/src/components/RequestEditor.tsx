import { useState } from 'preact/hooks'
import { Button, cn } from '../ui/Button'
import { inputClass } from '../ui/Feedback'
import { Icon } from './Icon'
import { t } from '../i18n'
import { authHeader, BODY_METHODS, fmtSize, joinHeaders, joinQuery, parseHeaders, prettyJson, splitQuery, type AuthKind, type Row } from '../request'
import type { CheckTestResult } from '../api'

const METHODS = ['GET', 'HEAD', 'POST', 'PUT', 'PATCH', 'DELETE', 'OPTIONS']
const BODY_TYPES = [
  { id: 'raw', label: 'Text as it is' },
  { id: 'json', label: 'JSON' },
  { id: 'form', label: 'Form (name=value&…)' },
]
const AUTH_KINDS: Array<{ id: AuthKind; label: string }> = [
  { id: 'bearer', label: 'Token (Bearer)' },
  { id: 'basic', label: 'User name and password (Basic)' },
  { id: 'apikey', label: 'API key in a header' },
]

interface RowsProps {
  rows: Row[]
  onChange: (rows: Row[]) => void
  title: string
  nameLabel: string
  valueLabel: string
  addLabel: string
  namePlaceholder?: string
}

/** A table of name and value pairs with a button to add one and a button to remove each. */
function Rows({ rows, onChange, title, nameLabel, valueLabel, addLabel, namePlaceholder }: RowsProps) {
  const change = (i: number, key: keyof Row, value: string) => onChange(rows.map((r, j) => (j === i ? { ...r, [key]: value } : r)))
  return (
    <div class="space-y-2">
      {rows.map((r, i) => (
        <div key={i} class="grid grid-cols-[minmax(0,1fr)_minmax(0,1.4fr)_auto] items-center gap-2">
          <input class={cn(inputClass, 'font-mono text-xs')} aria-label={`${title}: ${nameLabel} ${i + 1}`} value={r.name} placeholder={namePlaceholder} spellcheck={false}
            onInput={(e) => change(i, 'name', (e.currentTarget as HTMLInputElement).value)} />
          <input class={cn(inputClass, 'font-mono text-xs')} aria-label={`${title}: ${valueLabel} ${i + 1}`} value={r.value} spellcheck={false}
            onInput={(e) => change(i, 'value', (e.currentTarget as HTMLInputElement).value)} />
          <Button size="icon-sm" variant="ghost" aria-label={`${t('Remove')} ${r.name || i + 1}`} onClick={() => onChange(rows.filter((_, j) => j !== i))}><Icon name="trash" /></Button>
        </div>
      ))}
      <Button size="sm" onClick={() => onChange([...rows, { name: '', value: '' }])}><Icon name="plus" />{addLabel}</Button>
    </div>
  )
}

interface Props {
  /** The form values; the editor reads method, path, headers, bodyType and body. */
  f: Record<string, string>
  set: (key: string, value: string) => void
  /** The usual path, shown as the placeholder of the path field. */
  pathPlaceholder: string
}

/**
 * The editor of an HTTP request: method and path with the parameters of the query as a table, the headers as a table
 * with helpers for the usual kinds of authorization, and the body with its type. It keeps the rows while they are being
 * typed and writes the same texts into the fields the form saves. The form gives it a new key when its fields are
 * replaced, so the rows start again from them.
 */
export function RequestEditor({ f, set, pathPlaceholder }: Props) {
  const [params, setParams] = useState<Row[]>(() => splitQuery(f.path ?? '').rows)
  const [headers, setHeaders] = useState<Row[]>(() => parseHeaders(f.headers ?? ''))
  const [auth, setAuth] = useState<AuthKind | ''>('')
  const [a, setA] = useState('')
  const [b, setB] = useState('')
  const method = f.method || 'GET'
  const takesBody = BODY_METHODS.includes(method)
  const bodyType = f.bodyType || 'raw'
  const bodyProblem = takesBody && bodyType === 'json' && (f.body ?? '').trim() !== '' && prettyJson(f.body ?? '') === null

  const editParams = (rows: Row[]) => {
    setParams(rows)
    set('path', joinQuery(splitQuery(f.path ?? '').base, rows))
  }
  const editHeaders = (rows: Row[]) => {
    setHeaders(rows)
    set('headers', joinHeaders(rows))
  }
  const addAuth = () => {
    if (!auth) return
    editHeaders([...headers.filter((r) => r.name.trim() !== '' || r.value.trim() !== ''), authHeader(auth, a, b)])
    setAuth('')
    setA('')
    setB('')
  }

  return (
    <div class="space-y-4">
      <div class="grid gap-3 sm:grid-cols-[10rem_minmax(0,1fr)]">
        <label class="grid content-start gap-1.5 text-sm font-medium">{t('Method')}
          <select class={inputClass} value={method} onChange={(e) => set('method', (e.currentTarget as HTMLSelectElement).value)}>
            {METHODS.map((m) => <option key={m} value={m}>{m}</option>)}
          </select>
        </label>
        <label class="grid content-start gap-1.5 text-sm font-medium">{t('Path')}
          <input class={cn(inputClass, 'font-mono text-xs')} value={f.path ?? ''} placeholder={pathPlaceholder} spellcheck={false}
            onInput={(e) => { const v = (e.currentTarget as HTMLInputElement).value; set('path', v); setParams(splitQuery(v).rows) }} />
        </label>
      </div>

      <fieldset class="space-y-2">
        <legend class="text-sm font-medium">{t('Parameters')}</legend>
        <p class="text-xs text-muted-foreground">{t('Written into the path as ?name=value&…, encoded as the web needs it.')}</p>
        <Rows rows={params} onChange={editParams} title={t('Parameter')} nameLabel={t('name')} valueLabel={t('value')} addLabel={t('Add parameter')} namePlaceholder="page" />
      </fieldset>

      <fieldset class="space-y-2">
        <legend class="text-sm font-medium">{t('Headers')}</legend>
        <p class="text-xs text-muted-foreground">{t('A saved value is shown as •••••• and stays as it is until you type a new one.')}</p>
        <Rows rows={headers} onChange={editHeaders} title={t('Header')} nameLabel={t('name')} valueLabel={t('value')} addLabel={t('Add header')} namePlaceholder="Accept" />
        <div class="grid gap-2 rounded-lg border bg-muted/40 p-3 sm:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_minmax(0,1fr)_auto] sm:items-end">
          <label class="grid content-start gap-1.5 text-xs font-medium">{t('Add authorization')}
            <select class={inputClass} value={auth} onChange={(e) => setAuth((e.currentTarget as HTMLSelectElement).value as AuthKind | '')}>
              <option value="">{t('Choose a kind')}</option>
              {AUTH_KINDS.map((k) => <option key={k.id} value={k.id}>{t(k.label)}</option>)}
            </select>
          </label>
          {auth && (
            <>
              <label class="grid content-start gap-1.5 text-xs font-medium">{auth === 'bearer' ? t('Token') : auth === 'basic' ? t('User name') : t('Header name')}
                <input class={inputClass} type={(auth === 'bearer' ? 'password' : 'text') as 'text'} value={a} spellcheck={false} onInput={(e) => setA((e.currentTarget as HTMLInputElement).value)} />
              </label>
              {auth !== 'bearer' && (
                <label class="grid content-start gap-1.5 text-xs font-medium">{auth === 'basic' ? t('Password') : t('Key')}
                  <input class={inputClass} type="password" autocomplete="new-password" value={b} spellcheck={false} onInput={(e) => setB((e.currentTarget as HTMLInputElement).value)} />
                </label>
              )}
              <Button size="sm" onClick={addAuth}>{t('Add the header')}</Button>
            </>
          )}
        </div>
      </fieldset>

      {takesBody ? (
        <fieldset class="space-y-2">
          <legend class="text-sm font-medium">{t('Body')}</legend>
          <div class="flex flex-wrap items-end gap-3">
            <label class="grid content-start gap-1.5 text-xs font-medium">{t('Body type')}
              <select class={cn(inputClass, 'w-auto min-w-44')} value={bodyType} onChange={(e) => set('bodyType', (e.currentTarget as HTMLSelectElement).value)}>
                {BODY_TYPES.map((o) => <option key={o.id} value={o.id}>{t(o.label)}</option>)}
              </select>
            </label>
            {bodyType === 'json' && (
              <Button size="sm" disabled={!(f.body ?? '').trim() || bodyProblem} onClick={() => set('body', prettyJson(f.body ?? '') ?? (f.body ?? ''))}>{t('Format the JSON')}</Button>
            )}
          </div>
          <label class="grid gap-1.5 text-sm font-medium"><span class="sr-only">{t('Body')}</span>
            <textarea class={cn(inputClass, 'h-auto py-2 font-mono text-xs')} rows={5} value={f.body ?? ''} spellcheck={false} aria-invalid={bodyProblem || undefined}
              onInput={(e) => set('body', (e.currentTarget as HTMLTextAreaElement).value)} />
          </label>
          <p class={cn('text-xs', bodyProblem ? 'text-bad' : 'text-muted-foreground')} role={bodyProblem ? 'alert' : undefined}>
            {bodyProblem ? t('This is no valid JSON. Correct it, or choose the body type "Text as it is".') : t('Sent with the request. The body type sets the Content-Type header unless you add one yourself.')}
          </p>
        </fieldset>
      ) : (
        <p class="text-xs text-muted-foreground">{t('The method {method} sends no body. Choose POST, PUT, PATCH or DELETE to send one.', { method })}</p>
      )}
    </div>
  )
}

/** What the last answer of a test round looked like: the status, the protocol, the type and size, and the first characters. */
export function AnswerPanel({ answer }: { answer: NonNullable<CheckTestResult['answer']> }) {
  const good = answer.status >= 200 && answer.status < 400
  return (
    <div class="space-y-2 rounded-lg border bg-muted/30 p-3" aria-label={t('The answer of the test')}>
      <div class="flex flex-wrap items-baseline gap-x-3 gap-y-1 text-[13px]">
        <span class={cn('rounded-md px-2 py-0.5 font-mono text-xs font-semibold', good ? 'bg-ok-soft text-ok' : 'bg-bad-soft text-bad')}>{answer.status}</span>
        <span class="text-muted-foreground">{answer.protocol}</span>
        {answer.contentType && <span class="text-muted-foreground">{answer.contentType}</span>}
        <span class="text-muted-foreground">{fmtSize(answer.size)}</span>
      </div>
      {answer.snippet && <pre class="max-h-40 overflow-auto whitespace-pre-wrap break-all rounded-md border bg-card p-2 font-mono text-xs">{answer.snippet}</pre>}
    </div>
  )
}
