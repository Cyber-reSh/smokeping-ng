import { useState } from 'preact/hooks'
import { api, type CheckProposal, type Suggestion } from '../api'
import { Button, cn } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { Field, inputClass } from '../ui/Feedback'
import { Alert } from './Alert'
import { Icon } from './Icon'
import { navigate } from '../router'
import { pathOf, targetPath, useApp } from '../state'
import { t } from '../i18n'

/** Dialog for adding an endpoint: paste an address, see what the server finds, confirm. */
export function AddEndpoint({ parentId, onClose }: { parentId: number; onClose: () => void }) {
  const app = useApp()
  const [input, setInput] = useState('')
  const [found, setFound] = useState<Suggestion | null>(null)
  const [detectError, setDetectError] = useState<unknown>(null)
  const [name, setName] = useState('')
  const [named, setNamed] = useState(false) // the person typed a name of their own
  const [parent, setParent] = useState(parentId)
  const [step, setStep] = useState('')
  // the proposals the person has switched off, by position in the list of the server
  const [off, setOff] = useState<Set<number>>(new Set())
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<unknown>(null)

  const check = async () => {
    if (!input.trim()) return
    setBusy(true)
    setFound(null)
    setDetectError(null)
    try {
      const s = await api.detect(input)
      setFound(s)
      setOff(new Set())
      if (!named) setName(s.name)
    } catch (err) {
      setDetectError(err)
    } finally {
      setBusy(false)
    }
  }

  const add = async () => {
    setBusy(true)
    setError(null)
    try {
      const stepSeconds = step.trim() ? Number(step) : undefined
      const r = await api.createTarget({
        parentId: parent, kind: 'host', name: name.trim() || undefined, address: input,
        checks: chosen.map((c) => ({ kind: c.kind, stepSeconds: stepSeconds ?? c.stepSeconds, ...(c.settings ? { settings: c.settings } : {}) })),
      })
      await app.reload()
      onClose()
      navigate(targetPath(r.target))
    } catch (err) {
      setError(err)
    } finally {
      setBusy(false)
    }
  }

  const proposals: CheckProposal[] = found?.checks.length ? found.checks : [{ kind: 'icmp', label: t('Ping') }]
  const chosen = proposals.filter((_, i) => !off.has(i))
  const tick = (i: number) => setOff((cur) => { const next = new Set(cur); if (next.has(i)) next.delete(i); else next.add(i); return next })
  const folders = app.targets.filter((x) => x.kind === 'folder')
  const ready = found !== null || detectError != null
  return (
    <Dialog wide title={t('Add endpoint')} description={t('Paste a host name, an IP address or a full URL. Smokeping-ng extracts the host and tests it.')}
      onClose={onClose} onSubmit={() => void (ready ? add() : check())}
      footer={<>
        <Button onClick={onClose}>{t('Cancel')}</Button>
        {ready
          ? <Button type="submit" variant="default" disabled={busy || chosen.length === 0}>{busy ? t('Adding…') : t('Add endpoint')}</Button>
          : <Button type="submit" variant="default" disabled={busy || !input.trim()}>{busy ? t('Checking…') : t('Check address')}</Button>}
      </>}>
      <div class="space-y-5">
        <Field label={t('Address, host name or URL')}>
          <input class={inputClass} value={input} onInput={(e) => { setInput(e.currentTarget.value); setFound(null); setDetectError(null); if (!named) setName('') }} placeholder="api.example.com" autofocus required spellcheck={false} />
        </Field>

        {detectError != null && (
          <div class="space-y-2">
            <Alert error={detectError} />
            <p class="text-xs text-muted-foreground">{t('You can add the endpoint anyway. It is measured as soon as the name resolves, and the graph shows the gap until then.')}</p>
          </div>
        )}

        {found && (
          <>
            <div class={cn('flex gap-3 rounded-lg border p-3', found.reachable ? 'border-ok/25 bg-ok-soft' : 'border-warn/25 bg-warn-soft')}>
              <Icon name={found.reachable ? 'check' : 'alert'} class={cn('mt-0.5 shrink-0', found.reachable ? 'text-ok' : 'text-warn')} />
              <div class="min-w-0 space-y-0.5">
                <p class={cn('font-medium', found.reachable ? 'text-ok' : 'text-warn')}>{found.reachable ? t('Reachable') : t('Resolved, but does not answer pings')}</p>
                <p class="break-all font-mono text-xs">{found.host} → {found.addresses.join(', ')}</p>
                {found.notes.map((n) => <p key={n} class="text-xs text-muted-foreground">{n}</p>)}
              </div>
            </div>
            <fieldset class="space-y-2">
              <legend class="mb-2 text-sm font-medium">{t('Checks to measure')}</legend>
              {proposals.map((c, i) => (
                <label key={`${c.kind}-${c.label ?? i}`} class="flex items-center gap-2.5 rounded-md border px-3 py-2 hover:bg-hover">
                  <input type="checkbox" class="size-4 accent-[var(--brand)]" checked={!off.has(i)} onChange={() => tick(i)} /> {c.label || c.kind}
                </label>
              ))}
              {chosen.length === 0 && <p class="text-xs text-bad">{t('Tick at least one check to measure.')}</p>}
            </fieldset>
          </>
        )}

        {ready && (
          <>
            <Field label={t('Name')}><input class={inputClass} value={name} onInput={(e) => { setName(e.currentTarget.value); setNamed(e.currentTarget.value !== '') }} placeholder={found?.name ?? input} /></Field>
            <Field label={t('Folder')}>
              <select class={inputClass} value={parent} onChange={(e) => setParent(Number(e.currentTarget.value))}>
                <option value={0}>{t('Top level')}</option>
                {folders.map((f) => <option key={f.id} value={f.id}>{pathOf(app.targets, f.id)}</option>)}
              </select>
            </Field>
            <details class="group rounded-lg border">
              <summary class="flex cursor-pointer list-none items-center gap-2 px-3 py-2 text-sm font-medium"><Icon name="right" class="size-3.5 transition-transform group-open:rotate-90" />{t('Advanced')}</summary>
              <div class="border-t p-3">
                <Field label={t('Measuring interval in seconds (empty uses the server setting)')}><input class={inputClass} type="number" min={5} value={step} onInput={(e) => setStep(e.currentTarget.value)} /></Field>
              </div>
            </details>
            <Alert error={error} />
          </>
        )}
      </div>
    </Dialog>
  )
}
