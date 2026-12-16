import { useCallback, useEffect, useState } from 'preact/hooks'
import { api, type TraceHop, type TraceRecord } from '../api'
import { t } from '../i18n'
import { useSearch } from '../router'
import { Button, cn } from '../ui/Button'
import { Alert } from './Alert'
import { Icon } from './Icon'

const when = (iso: string) => new Date(iso).toLocaleString()

/** What a saved trace found, in words. */
function resultOf(tr: TraceRecord): string {
  if (tr.status === 'failed') return t('failed')
  return tr.reached ? t('reached the destination') : t('did not reach the destination')
}

const ms = (hop: TraceHop, value: number) => (hop.received > 0 ? value.toFixed(1) : '–')

function HopTable({ hops }: { hops: TraceHop[] }) {
  return (
    <div class="relative overflow-x-auto rounded-xl border bg-card">
      <table class="w-full text-left text-[13px] num" aria-label={t('Hops of the trace')}>
        <thead class="bg-muted/60 text-xs text-muted-foreground"><tr>{[t('Hop'), t('Host'), t('Loss'), t('Min (ms)'), t('Avg (ms)'), t('Max (ms)')].map((h, i) => <th key={h} scope="col" class={cn('px-3 py-2 font-medium', i > 1 && 'text-right')}>{h}</th>)}</tr></thead>
        <tbody>
          {hops.map((h) => (
            <tr key={h.ttl} data-notable={h.notable ? 'true' : undefined} class={cn('border-t', h.notable && 'bg-bad-soft')}>
              <td class="px-3 py-1.5 text-muted-foreground">{h.ttl}</td>
              <td class="px-3 py-1.5">
                {h.address === '' ? <span class="text-muted-foreground">{t('no answer')}</span> : h.name ? <>{h.name} <span class="font-mono text-xs text-muted-foreground">({h.address})</span></> : <span class="font-mono text-xs">{h.address}</span>}
                {h.note && <span class={cn('ml-2 text-xs', h.notable ? 'font-medium text-bad' : 'text-muted-foreground')}>{t(h.note)}</span>}
              </td>
              <td class="px-3 py-1.5 text-right">{h.lossPercent.toFixed(0)} %</td>
              <td class="px-3 py-1.5 text-right">{ms(h, h.minMs)}</td>
              <td class="px-3 py-1.5 text-right">{ms(h, h.avgMs)}</td>
              <td class="px-3 py-1.5 text-right">{ms(h, h.maxMs)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

/** The path to a host: a button that measures it now, the saved traces and the hop table of the one that is open. */
export function Traces({ targetId }: { targetId: number }) {
  const search = useSearch()
  const wanted = Number(new URLSearchParams(search).get('trace')) || 0
  const [list, setList] = useState<TraceRecord[]>([])
  const [loaded, setLoaded] = useState(false)
  const [open, setOpen] = useState<TraceRecord | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<unknown>(null)

  const load = useCallback(async () => {
    try {
      setList(await api.traces(targetId))
    } catch (e) {
      setError(e)
    }
    setLoaded(true)
  }, [targetId])

  useEffect(() => { setOpen(null); setLoaded(false); void load() }, [load])

  // A trace named in the address opens, also one that is older than the list.
  useEffect(() => {
    if (!wanted || !loaded) return
    const found = list.find((x) => x.id === wanted)
    if (found) { setOpen(found); return }
    api.trace(wanted).then((r) => { if (r.trace.targetId === targetId) setOpen(r.trace) }, (e) => setError(e))
  }, [wanted, loaded, targetId])

  const measure = async () => {
    setBusy(true)
    setError(null)
    try {
      const r = await api.traceTarget(targetId)
      setOpen(r.trace)
    } catch (e) {
      setError(e)
    }
    setBusy(false)
    await load() // a trace that failed is saved too, so the list shows it
  }

  return (
    <section class="grid gap-6 lg:grid-cols-[minmax(0,1fr)_18rem]" aria-labelledby="traces-title">
      <div class="min-w-0 space-y-3">
        <div class="flex flex-wrap items-center gap-3">
          <h2 id="traces-title" class="font-semibold">{t('Path to the host')}</h2>
          <Button variant="default" class="ml-auto" onClick={() => void measure()} disabled={busy}><Icon name="paths" />{busy ? t('Measuring the path…') : t('Trace the path now')}</Button>
        </div>
        <Alert error={error} />
        {open ? (
          <div class="space-y-3">
            <p class="flex flex-wrap items-baseline gap-x-2">
              <strong class="trace-result font-medium">{t('{time}: the trace {result}.', { time: when(open.at), result: resultOf(open) })}</strong>
              <span class="font-mono text-xs text-muted-foreground">{open.address}</span>
            </p>
            {open.status === 'failed' && <Alert error={open.error} kind="warning" />}
            {open.hops.length > 0 && <HopTable hops={open.hops} />}
          </div>
        ) : loaded && list.length === 0 ? (
          <p class="rounded-xl border border-dashed px-5 py-8 text-center text-muted-foreground">{t('No path has been measured for this host yet. Press the button, or wait for an alarm: it measures the path by itself.')}</p>
        ) : null}
      </div>
      <div>
        <h3 class="mb-2 text-sm font-semibold">{t('Recent traces')}</h3>
        {loaded && list.length === 0 && <p class="text-xs text-muted-foreground">{t('None yet.')}</p>}
        {list.length > 0 && (
          <ul class="space-y-0.5" aria-label={t('Recent traces')}>
            {list.map((x) => (
              <li key={x.id}>
                <button type="button" aria-current={open?.id === x.id ? 'true' : undefined} onClick={() => setOpen(x)}
                  class={cn('w-full rounded-md px-2.5 py-1.5 text-left text-[13px] hover:bg-hover', open?.id === x.id && 'bg-muted font-medium')}>
                  <span class="block">{when(x.at)}</span>
                  <span class="text-xs text-muted-foreground">{x.source === 'alarm' ? t('Alarm') : t('Manual')} · <span class="trace-state">{resultOf(x)}</span></span>
                </button>
              </li>
            ))}
          </ul>
        )}
      </div>
    </section>
  )
}
