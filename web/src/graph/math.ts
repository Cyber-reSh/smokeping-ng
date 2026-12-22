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
  /** Value (ms) at the bottom edge on a logarithmic axis. Without it the axis is linear and starts at 0. */
  yMin?: number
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

/** A round with some, but not all, packets lost: a thin column in the color of its loss. */
export interface LossMark {
  x: number
  loss: number
}

export interface Geometry {
  runs: Run[]
  outages: Outage[]
  lossMarks: LossMark[]
  bandCount: number
}

export interface Stats {
  current: number | null
  /** Average of the medians. */
  avg: number | null
  /** Fastest and slowest single answer. */
  min: number | null
  max: number | null
  /** Lowest and highest median. */
  medianMin: number | null
  medianMax: number | null
  /** Standard deviation of the medians. */
  sd: number | null
  /** Share of lost packets over the whole range (0 to 1), and the lowest, highest and latest loss of a round. */
  loss: number | null
  lossMin: number | null
  lossMax: number | null
  lossNow: number | null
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

/**
 * The distance between neighbouring points in seconds: the larger of the announced step and the typical (median)
 * distance in the data. Merged points lie further apart than the check's step, and the graph must not take that
 * for gaps.
 */
export function estimateStepSeconds(points: Point[], announced: number): number {
  const gaps: number[] = []
  for (let i = 1; i < points.length; i++) {
    const g = (Date.parse((points[i] as Point).at) - Date.parse((points[i - 1] as Point).at)) / 1000
    if (g > 0) gaps.push(g)
  }
  if (gaps.length === 0) return announced
  gaps.sort((a, b) => a - b)
  return Math.max(announced, gaps[Math.floor(gaps.length / 2)] as number)
}

/** So many rounds in a row at about the same distance were measured on purpose at that distance: no gap. */
const REGULAR_DISTANCES = 3
/** Two distances are about the same up to this factor, and a distance beyond this factor of the step is a gap. */
const GAP_FACTOR = 1.5

/**
 * The step at every point: the distance to the point before it where the rounds followed each other regularly with a
 * longer interval than the step the graph is told, else that step. The interval of a check can change inside the range.
 */
export function stepsAt(times: number[], stepMs: number): number[] {
  const distance = (i: number) => (i >= 1 && i < times.length ? (times[i] as number) - (times[i - 1] as number) : NaN)
  return times.map((_, i) => {
    const own = distance(i)
    if (!(own > stepMs * GAP_FACTOR)) return stepMs // also at the first point, which has no distance
    const alike = (d: number) => Math.max(d, own) <= Math.min(d, own) * GAP_FACTOR
    let row = 1
    for (let j = i - 1; row < REGULAR_DISTANCES && alike(distance(j)); j--) row++
    for (let j = i + 1; row < REGULAR_DISTANCES && alike(distance(j)); j++) row++
    return row >= REGULAR_DISTANCES ? own : stepMs
  })
}

/** The smallest positive value in the series, or null without answers. */
export function minPositive(points: Point[]): number | null {
  let low = Infinity
  for (const p of points) for (const r of p.ranks) if (r > 0 && r < low) low = r
  return Number.isFinite(low) ? low : null
}

/** Axis of a logarithmic scale: from a power of ten below the smallest answer to one above the largest. */
export function logAxis(points: Point[]): { ticks: number[]; min: number; max: number } {
  const low = minPositive(points) ?? 1
  let top = 0
  for (const p of points) {
    const last = p.ranks[p.ranks.length - 1]
    if (last !== undefined) top = Math.max(top, last)
  }
  const min = Math.pow(10, Math.floor(Math.log10(low)))
  let max = Math.pow(10, Math.ceil(Math.log10(Math.max(top, low * 1.01))))
  if (max <= min) max = min * 10
  const ticks: number[] = []
  for (let decade = min; decade < max * 0.999; decade *= 10) {
    for (const m of [1, 2, 5]) {
      const v = Number((decade * m).toPrecision(12))
      if (v >= min && v <= max) ticks.push(v)
    }
  }
  ticks.push(max)
  return { ticks, min, max }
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
 * two points lie more than 1.5 steps apart. A part of the range that was measured with a longer interval keeps its
 * line (stepsAt). Fully lost rounds become outage columns: each reaches half way to its neighbouring rounds and at
 * most half a step, so a column covers its own round also where the rounds lie closer together than the step the
 * graph is told (the step of a check can be raised later).
 */
export function buildGeometry(points: Point[], view: View, stepMs: number): Geometry {
  const bandCount = bandCountFor(points)
  const span = view.to - view.from
  const xOf = (ms: number) => ((ms - view.from) / span) * view.width
  const yOf = yScale(view)
  const runs: Run[] = []
  const outages: Outage[] = []
  const lossMarks: LossMark[] = []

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

  const times = points.map((p) => Date.parse(p.at))
  const steps = stepsAt(times, stepMs)
  // Half the distance to the neighbouring round, at most half a step; without a neighbour half a step.
  const reach = (t: number, other: number | undefined, step = stepMs) =>
    Math.min(step, other !== undefined && Number.isFinite(other) && other !== t ? Math.abs(other - t) : step) / 2

  points.forEach((p, i) => {
    const t = times[i] as number
    if (!Number.isFinite(t) || t < view.from || t > view.to) return
    if (p.median === null || p.ranks.length === 0) {
      flush()
      outages.push({
        x0: Math.max(0, xOf(t - reach(t, times[i - 1], steps[i]))),
        x1: Math.min(view.width, xOf(t + reach(t, times[i + 1], steps[i + 1]))),
      })
      lastTime = t
      return
    }
    if (run && t - lastTime > (steps[i] as number) * GAP_FACTOR) flush()
    if (p.loss > 0) lossMarks.push({ x: xOf(t), loss: p.loss })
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
  return { runs, outages, lossMarks, bandCount }
}

/** Maps a value in ms to a pixel y measured from the top, on a linear or (with view.yMin) a logarithmic axis. */
export function yScale(view: View): (v: number) => number {
  const { height, yMax, yMin } = view
  if (yMin !== undefined && yMin > 0 && yMax > yMin) {
    const lo = Math.log10(yMin)
    const hi = Math.log10(yMax)
    return (v) => height - ((Math.log10(Math.max(v, yMin)) - lo) / (hi - lo)) * height
  }
  return (v) => height - (v / yMax) * height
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
  if (points.length === 0) {
    return { current: null, avg: null, min: null, max: null, medianMin: null, medianMax: null, sd: null, loss: null, lossMin: null, lossMax: null, lossNow: null }
  }
  let current: number | null = null
  let sum = 0
  let count = 0
  let min = Infinity
  let max = -Infinity
  let mMin = Infinity
  let mMax = -Infinity
  let lossMin = Infinity
  let lossMax = -Infinity
  let lost = 0
  let sent = 0
  for (const p of points) {
    if (p.median !== null) {
      current = p.median
      sum += p.median
      count++
      mMin = Math.min(mMin, p.median)
      mMax = Math.max(mMax, p.median)
    }
    lossMin = Math.min(lossMin, p.loss)
    lossMax = Math.max(lossMax, p.loss)
    const first = p.ranks[0]
    const last = p.ranks[p.ranks.length - 1]
    if (first !== undefined) min = Math.min(min, first)
    if (last !== undefined) max = Math.max(max, last)
    lost += p.loss * p.sent
    sent += p.sent
  }
  const avg = count ? sum / count : null
  let variance = 0
  if (avg !== null) for (const p of points) if (p.median !== null) variance += (p.median - avg) ** 2
  return {
    current,
    avg,
    min: Number.isFinite(min) ? min : null,
    max: Number.isFinite(max) ? max : null,
    medianMin: Number.isFinite(mMin) ? mMin : null,
    medianMax: Number.isFinite(mMax) ? mMax : null,
    sd: avg !== null ? Math.sqrt(variance / count) : null,
    loss: sent ? lost / sent : null,
    lossMin: Number.isFinite(lossMin) ? lossMin : null,
    lossMax: Number.isFinite(lossMax) ? lossMax : null,
    lossNow: (points[points.length - 1] as Point).loss,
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
