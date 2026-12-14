// Pure helpers for the time range of a graph: zoom, pan and the link that carries a range.

export interface Span {
  from: number
  to: number
}

/** What the page shows: a preset that slides forward with the clock, or a fixed range. */
export type View = { preset: string } | Span

/** Zooms around the point `anchor` (0 = left edge, 1 = right edge). A factor above 1 shows more time. */
export function zoomSpan(s: Span, factor: number, anchor: number, minMs: number, maxMs: number): Span {
  const span = s.to - s.from
  const next = Math.min(Math.max(span * factor, minMs), maxMs)
  const point = s.from + span * anchor
  const from = point - next * anchor
  return { from, to: from + next }
}

/** Moves the range by a share of its length. The end never lies after `now`: a graph of the future is empty. */
export function panSpan(s: Span, share: number, now: number): Span {
  const span = s.to - s.from
  let from = s.from + span * share
  if (from + span > now) from = now - span
  return { from, to: from + span }
}

/** Reads the range from the query of the address: ?range=30h or ?from=...&to=... (ISO times or epoch milliseconds). */
export function readView(q: URLSearchParams, presets: string[], fallback: string): View {
  const from = parseTime(q.get('from'))
  const to = parseTime(q.get('to'))
  if (from !== null && to !== null && from < to) return { from, to }
  const id = q.get('range')
  return { preset: id !== null && presets.includes(id) ? id : fallback }
}

function parseTime(text: string | null): number | null {
  if (!text) return null
  const n = /^\d{10,}$/.test(text) ? Number(text) : Date.parse(text)
  return Number.isFinite(n) ? n : null
}

/**
 * The query of the address for a range, scale and smoke switch; the defaults leave no trace. `extra` carries the
 * parameters of the page itself (for example the hosts of a comparison) and comes first.
 */
export function viewQuery(v: View, fallbackPreset: string, opts: { log: boolean; smoke: boolean; extra?: Record<string, string> }): string {
  const q = new URLSearchParams()
  for (const [k, val] of Object.entries(opts.extra ?? {})) q.set(k, val)
  if ('preset' in v) {
    if (v.preset !== fallbackPreset) q.set('range', v.preset)
  } else {
    q.set('from', new Date(Math.round(v.from / 1000) * 1000).toISOString())
    q.set('to', new Date(Math.round(v.to / 1000) * 1000).toISOString())
  }
  if (opts.log) q.set('scale', 'log')
  if (!opts.smoke) q.set('smoke', 'off')
  const s = q.toString().replace(/%2C/g, ',') // a comma is legal in a query and keeps lists readable
  return s ? `?${s}` : ''
}

/** A heading for the range: "Last 30 hours" for a preset, otherwise the two dates. */
export function describeRange(v: View, label: (id: string) => string, format: (ms: number) => string): string {
  return 'preset' in v ? label(v.preset) : `${format(v.from)} – ${format(v.to)}`
}
