import { useCallback, useEffect, useState } from 'preact/hooks'
import { api, type TraceHop, type TraceRecord } from '../api'
import { t } from '../i18n'
import { useSearch } from '../router'
import { Alert } from './Alert'

const when = (iso: string) => new Date(iso).toLocaleString()

/** What a saved trace found, in words. */
function resultOf(tr: TraceRecord): string {
  if (tr.status === 'failed') return t('failed')
  return tr.reached ? t('reached the destination') : t('did not reach the destination')
}

const ms = (hop: TraceHop, value: number) => (hop.received > 0 ? value.toFixed(1) : '–')

function HopTable({ hops }: { hops: TraceHop[] }) {
  return (
    <div class="table-scroll">
      <table class="data hops" aria-label={t('Hops of the trace')}>
        <thead><tr><th>{t('Hop')}</th><th>{t('Host')}</th><th>{t('Loss')}</th><th>{t('Min (ms)')}</th><th>{t('Avg (ms)')}</th><th>{t('Max (ms)')}</th></tr></thead>
        <tbody>
          {hops.map((h) => (
            <tr key={h.ttl} class={h.notable ? 'hop-notable' : ''}>
              <td>{h.ttl}</td>
              <td>
                {h.address === '' ? <span class="muted">{t('no answer')}</span> : h.name ? `${h.name} (${h.address})` : h.address}
                {h.note && <span class={h.notable ? 'hop-note' : 'muted small hop-note'}> {t(h.note)}</span>}
              </td>
              <td>{h.lossPercent.toFixed(0)} %</td>
              <td>{ms(h, h.minMs)}</td>
              <td>{ms(h, h.avgMs)}</td>
              <td>{ms(h, h.maxMs)}</td>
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
    <section class="traces" aria-labelledby="traces-title">
      <div class="traces-head">
        <h2 id="traces-title">{t('Path to the host')}</h2>
        <button type="button" onClick={measure} disabled={busy}>{busy ? t('Measuring the path…') : t('Trace the path now')}</button>
      </div>
      <Alert error={error} />
      {open && (
        <div class="trace-open">
          <p>
            <strong class="trace-result">{t('{time}: the trace {result}.', { time: when(open.at), result: resultOf(open) })}</strong>
            <span class="muted small"> {open.address}</span>
          </p>
          {open.status === 'failed' && <Alert error={open.error} kind="warning" />}
          {open.hops.length > 0 && <HopTable hops={open.hops} />}
        </div>
      )}
      <h3>{t('Recent traces')}</h3>
      {loaded && list.length === 0 && <p class="muted">{t('No path has been measured for this host yet. Press the button, or wait for an alarm: it measures the path by itself.')}</p>}
      {list.length > 0 && (
        <ul class="trace-list" aria-label={t('Recent traces')}>
          {list.map((x) => (
            <li key={x.id}>
              <button type="button" class={`link ${open?.id === x.id ? 'on' : ''}`} onClick={() => setOpen(x)}>
                {when(x.at)} · {x.source === 'alarm' ? t('Alarm') : t('Manual')} · <span class="trace-state">{resultOf(x)}</span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}
