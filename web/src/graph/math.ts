// Pure calculations behind the smoke graph. Nothing here touches the DOM, so everything is unit tested.

/** One time bucket as the API delivers it. `ranks` holds the sorted round trip times in milliseconds. */
export interface Point {
  at: string
  sent: number
  loss: number
  median: number | null
  ranks: number[]
}

/** One smoke band: all values between `from` and `to`; level 0 is the outermost band. */
export interface Band {
  from: number
  to: number
  level: number
}

export interface View {
  width: number
  height: number
  /** Start and end of the visible range in epoch milliseconds. */
  from: number
  to: number
  /** Value (ms) at the top edge of the plot. */
  yMax: number
}

/** A stretch of consecutive points without gaps. All y values are pixels measured from the top. */
export interface Run {
  xs: number[]
  /** upper[k][i] is the pixel y of the upper edge of band k at point i (small y = high value). */
  upper: number[][]
  lower: number[][]
  median: number[]
  loss: number[]
  /** Index of each point in the input array. */
  index: number[]
}

export interface Outage {
  x0: number
  x1: number
}

export interface Geometry {
  runs: Run[]
  outages: Outage[]
  bandCount: number
}

export interface Stats {
  current: number | null
  avg: number | null
  min: number | null
  max: number | null
  loss: number | null
}

/** Smallest value range (ms) the vertical axis shows, so that a flat line does not fill the whole plot. */
export const MIN_Y_MAX_MS = 10

/** Linear interpolation quantile of an ascending list. */
export function quantile(sorted: number[], q: number): number {
  if (sorted.length === 0) return NaN
  const pos = (sorted.length - 1) * q
  const lo = Math.floor(pos)
  const hi = Math.ceil(pos)
  const a = sorted[lo] as number
  const b = sorted[hi] as number
  return a + (b - a) * (pos - lo)
}

/** floor(n/2) nested bands; band k reaches from ranks[k] to ranks[n-1-k]. */
export function buildBands(ranks: number[]): Band[] {
  const bands: Band[] = []
  const n = ranks.length
  for (let k = 0; k < Math.floor(n / 2); k++) {
    bands.push({ from: ranks[k] as number, to: ranks[n - 1 - k] as number, level: k })
  }
  return bands
}

/** The number of bands the series draws: the one of the point with the most answers. */
export function bandCountFor(points: Point[]): number {
  let most = 0
  for (const p of points) most = Math.max(most, p.ranks.length)
  return Math.floor(most / 2)
}

/** Parses the setting graph.loss_color_steps ("0:#2fbf4a,0.05:#2f8fe0,...") and skips broken items. */
export function parseLossSteps(setting: string): Array<[number, string]> {
  const out: Array<[number, string]> = []
  for (const item of setting.split(',')) {
    const [share, color] = item.trim().split(':')
    const n = Number(share)
    if (share === undefined || share === '' || !Number.isFinite(n) || !color || !/^#[0-9a-fA-F]{3,8}$/.test(color.trim())) continue
    out.push([n, color.trim()])
  }
  return out
}

/** The color of the first step whose share is at least the loss; odd values get the last color. */
export function lossColor(loss: number, steps: Array<[number, string]>): string {
  for (const [share, color] of steps) if (loss <= share) return color
  return steps.length ? (steps[steps.length - 1] as [number, string])[1] : '#888888'
}

/** Axis ticks from 0 up to a rounded maximum that is at least `max`. */
export function niceTicks(max: number): { ticks: number[]; max: number } {
  const top = max > 0 ? max : 1
  const raw = top / 5
  const mag = Math.pow(10, Math.floor(Math.log10(raw)))
  const norm = raw / mag
  const step = (norm <= 1 ? 1 : norm <= 2 ? 2 : norm <= 5 ? 5 : 10) * mag
  let n = Math.ceil(top / step - 1e-9)
  if (n * step < top) n++
  const ticks: number[] = []
  for (let i = 0; i <= n; i++) ticks.push(Number((i * step).toPrecision(12)))
  return { ticks, max: ticks[ticks.length - 1] as number }
}

/** The value at the top of the plot: the largest answer plus 10% headroom. */
export function yMaxFor(points: Point[]): number {
  let top = 0
  for (const p of points) {
    const last = p.ranks[p.ranks.length - 1]
    if (last !== undefined) top = Math.max(top, last)
  }
  return top > 0 ? Math.max(top * 1.1, MIN_Y_MAX_MS * 0.1) : MIN_Y_MAX_MS
}

/**
 * Turns points into pixel geometry. A run ends where the median is missing (all packets lost) or where
 * two points lie more than 1.5 steps apart. Fully lost rounds become outage columns.
 */
export function buildGeometry(points: Point[], view: View, stepMs: number): Geometry {
  const bandCount = bandCountFor(points)
  const span = view.to - view.from
  const xOf = (ms: number) => ((ms - view.from) / span) * view.width
  const yOf = (v: number) => view.height - (v / view.yMax) * view.height
  const runs: Run[] = []
  const outages: Outage[] = []

  let run: Run | null = null
  let lastTime = 0
  const flush = () => {
    if (run && run.xs.length > 0) runs.push(run)
    run = null
  }
  const fresh = (): Run => ({
    xs: [],
    upper: Array.from({ length: bandCount }, () => [] as number[]),
    lower: Array.from({ length: bandCount }, () => [] as number[]),
    median: [],
    loss: [],
    index: [],
  })

  points.forEach((p, i) => {
    const t = Date.parse(p.at)
    if (!Number.isFinite(t) || t < view.from || t > view.to) return
    if (p.median === null || p.ranks.length === 0) {
      flush()
      outages.push({
        x0: Math.max(0, xOf(t - stepMs / 2)),
        x1: Math.min(view.width, xOf(t + stepMs / 2)),
      })
      lastTime = t
      return
    }
    if (run && t - lastTime > stepMs * 1.5) flush()
    if (!run) run = fresh()
    const current: Run = run
    const medianY = yOf(p.median)
    const bands = buildBands(p.ranks)
    current.xs.push(xOf(t))
    for (let k = 0; k < bandCount; k++) {
      const band = bands[k]
      ;(current.upper[k] as number[]).push(band ? yOf(band.to) : medianY)
      ;(current.lower[k] as number[]).push(band ? yOf(band.from) : medianY)
    }
    current.median.push(medianY)
    current.loss.push(p.loss)
    current.index.push(i)
    lastTime = t
  })
  flush()
  return { runs, outages, bandCount }
}

/** Index of the point nearest to the pixel x, or -1 without points. */
export function hitTest(points: Point[], xOf: (ms: number) => number, px: number): number {
  let best = -1
  let bestDist = Infinity
  points.forEach((p, i) => {
    const d = Math.abs(xOf(Date.parse(p.at)) - px)
    if (d < bestDist) {
      bestDist = d
      best = i
    }
  })
  return best
}

/** Summary numbers for the header above the graph. Loss is weighted by the packets sent. */
export function computeStats(points: Point[]): Stats {
  if (points.length === 0) return { current: null, avg: null, min: null, max: null, loss: null }
  let current: number | null = null
  let sum = 0
  let count = 0
  let min = Infinity
  let max = -Infinity
  let lost = 0
  let sent = 0
  for (const p of points) {
    if (p.median !== null) {
      current = p.median
      sum += p.median
      count++
    }
    const first = p.ranks[0]
    const last = p.ranks[p.ranks.length - 1]
    if (first !== undefined) min = Math.min(min, first)
    if (last !== undefined) max = Math.max(max, last)
    lost += p.loss * p.sent
    sent += p.sent
  }
  return {
    current,
    avg: count ? sum / count : null,
    min: Number.isFinite(min) ? min : null,
    max: Number.isFinite(max) ? max : null,
    loss: sent ? lost / sent : null,
  }
}

/** The text version of the graph for screen readers and for people who prefer numbers. */
export function toTable(points: Point[], formatTime: (iso: string) => string): { headers: string[]; rows: string[][] } {
  const ms = (v: number | undefined | null) => (v === undefined || v === null ? '–' : v.toFixed(2))
  return {
    headers: ['Time', 'Median (ms)', 'Min (ms)', 'Max (ms)', 'Loss'],
    rows: points.map((p) => [
      formatTime(p.at),
      ms(p.median),
      ms(p.ranks[0]),
      ms(p.ranks[p.ranks.length - 1]),
      `${Math.round(p.loss * 100)}%`,
    ]),
  }
}
