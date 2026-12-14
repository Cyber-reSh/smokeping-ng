// The state behind the range tools of a graph page: the view lives in the address, so a link always matches the screen.
import { useEffect, useMemo, useState } from 'preact/hooks'
import { GRAPH_REFRESH_SECONDS, MAX_SPAN_HOURS, MIN_SPAN_SECONDS, RANGES } from '../defaults'
import { navigate, useSearch } from '../router'
import { panSpan, readView, viewQuery, zoomSpan, type Span, type View } from './range'

export const DEFAULT_RANGE = RANGES[0]?.id ?? '3h'
const PRESET_IDS = RANGES.map((r) => r.id)
export const hoursOf = (id: string) => RANGES.find((r) => r.id === id)?.hours ?? 3
export const labelOf = (id: string) => RANGES.find((r) => r.id === id)?.label ?? id

export interface GraphView {
  view: View
  /** The visible range in epoch milliseconds; a preset ends now and slides forward with every refresh. */
  bounds: Span
  live: boolean
  log: boolean
  smoke: boolean
  minMs: number
  maxMs: number
  /** Parameters of the page itself, kept when the view changes. */
  params: URLSearchParams
  /** Shows another range, scale or smoke setting by changing the address. */
  show: (v: View, o?: { log?: boolean; smoke?: boolean; extra?: Record<string, string> }, replace?: boolean) => void
  zoomBy: (factor: number, anchor: number) => void
  pan: (share: number) => void
  reset: () => void
}

/**
 * Reads range, scale and smoke switch from the address and offers the actions that change them.
 * `path` is the page's own path and `keys` names the page's own parameters, which stay when the view changes.
 */
export function useGraphView(path: string, keys: string[] = []): GraphView {
  const search = useSearch()
  const q = useMemo(() => new URLSearchParams(search), [search])
  const view = useMemo(() => readView(q, PRESET_IDS, DEFAULT_RANGE), [q])
  const log = q.get('scale') === 'log'
  const smoke = q.get('smoke') !== 'off'
  const [tick, setTick] = useState(0)

  const bounds = useMemo<Span>(() => {
    if ('preset' in view) {
      const to = Date.now()
      return { from: to - hoursOf(view.preset) * 3600e3, to }
    }
    return view
    // tick makes preset ranges slide forward with every refresh
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [view, tick])

  useEffect(() => {
    if (!('preset' in view) || GRAPH_REFRESH_SECONDS <= 0) return
    const timer = setInterval(() => setTick((n) => n + 1), GRAPH_REFRESH_SECONDS * 1000)
    return () => clearInterval(timer)
  }, [view])

  const kept = (): Record<string, string> => {
    const out: Record<string, string> = {}
    for (const k of keys) {
      const v = q.get(k)
      if (v) out[k] = v
    }
    return out
  }
  const show: GraphView['show'] = (v, o = {}, replace = false) =>
    navigate(path + viewQuery(v, DEFAULT_RANGE, { log: o.log ?? log, smoke: o.smoke ?? smoke, extra: o.extra ?? kept() }), replace)

  const minMs = MIN_SPAN_SECONDS * 1000
  const maxMs = MAX_SPAN_HOURS * 3600e3
  return {
    view, bounds, live: 'preset' in view, log, smoke, minMs, maxMs, params: q, show,
    zoomBy: (factor, anchor) => show(zoomSpan(bounds, factor, anchor, minMs, maxMs)),
    pan: (share) => show(panSpan(bounds, share, Date.now()), {}, true),
    reset: () => show({ preset: DEFAULT_RANGE }),
  }
}
