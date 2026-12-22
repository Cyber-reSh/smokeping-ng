// Canvas drawing of the smoke graph. The calculations live in math.ts; this file only paints.
import { buildGeometry, logAxis, lossColor, niceTicks, yMaxFor, yScale, type Point } from './math'

export interface Palette {
  background: string
  grid: string
  text: string
  smoke: string
  outage: string
  hover: string
  selection: string
}

export interface DrawOptions {
  width: number
  height: number
  dpr: number
  from: number
  to: number
  stepMs: number
  lossSteps: Array<[number, string]>
  palette: Palette
  /** Logarithmic value axis; the default is linear. */
  logScale?: boolean
  /** Draw the smoke bands; the default is true. */
  showSmoke?: boolean
  /** A small graph without axes and labels, as on the card of a check. */
  compact?: boolean
}

/** Where a painted graph has its plot, for the layer above it that follows the pointer. */
export interface Plot {
  left: number
  top: number
  width: number
  height: number
  from: number
  to: number
  /** Pixel y of a value in ms, measured from the top of the plot. */
  yOf: (v: number) => number
  palette: Palette
}

/** What the pointer marks: a moment, and a dot per line at its value. */
export interface Marker {
  ms: number
  dots: Array<{ value: number; color: string; radius: number; ring?: string }>
}

export interface LayerOptions {
  width: number
  height: number
  dpr: number
  marker?: Marker | null
  /** Pixel range of an ongoing drag selection. */
  selection?: [number, number] | null
}

/**
 * Paints the layer above a graph: the marker under the pointer and the range being dragged. The graph below
 * stays as it is, so moving the pointer costs a line and a dot.
 */
export function drawLayer(ctx: CanvasRenderingContext2D, plot: Plot | null, o: LayerOptions): void {
  ctx.setTransform(o.dpr, 0, 0, o.dpr, 0, 0)
  ctx.clearRect(0, 0, o.width, o.height)
  if (!plot) return
  if (o.marker) {
    const x = ((o.marker.ms - plot.from) / (plot.to - plot.from)) * plot.width
    ctx.save()
    ctx.beginPath()
    ctx.rect(plot.left, plot.top, plot.width, plot.height)
    ctx.clip()
    ctx.translate(plot.left, plot.top)
    ctx.strokeStyle = plot.palette.hover
    ctx.lineWidth = 1
    ctx.beginPath()
    ctx.moveTo(x, 0)
    ctx.lineTo(x, plot.height)
    ctx.stroke()
    for (const d of o.marker.dots) {
      ctx.fillStyle = d.color
      ctx.beginPath()
      ctx.arc(x, plot.yOf(d.value), d.radius, 0, Math.PI * 2)
      ctx.fill()
      if (d.ring) {
        ctx.strokeStyle = d.ring
        ctx.lineWidth = 2
        ctx.stroke()
      }
    }
    ctx.restore()
  }
  if (o.selection) {
    const [a, b] = o.selection
    ctx.fillStyle = plot.palette.selection
    ctx.fillRect(Math.min(a, b), plot.top, Math.abs(b - a), plot.height)
  }
}

/** Text for a value on the vertical axis: "0.5", "20", "1000". */
export function formatValue(v: number): string {
  return v >= 10 ? String(Math.round(v)) : String(Number(v.toPrecision(3)))
}

export const MARGIN = { left: 52, right: 14, top: 10, bottom: 24 }
/** The margins of a compact graph: only room for the smoke band at the edges. */
const DEFAULT_MARGIN = MARGIN
export const COMPACT_MARGIN = { left: 2, right: 2, top: 4, bottom: 4 }

/** Intervals (ms) for the labels on the time axis. */
const TIME_STEPS_MS = [60e3, 5 * 60e3, 15 * 60e3, 30 * 60e3, 3600e3, 3 * 3600e3, 6 * 3600e3, 12 * 3600e3, 86400e3, 2 * 86400e3, 7 * 86400e3, 30 * 86400e3]

/** Label positions on the time axis: round clock times, about `target` labels over the range. */
export function timeTicks(from: number, to: number, target = 7): number[] {
  const span = to - from
  if (span <= 0) return []
  const want = span / target
  const step = TIME_STEPS_MS.find((s) => s >= want) ?? (TIME_STEPS_MS[TIME_STEPS_MS.length - 1] as number)
  const ticks: number[] = []
  if (step >= 86400e3) {
    // whole days: walk the calendar so that daylight saving time never moves a label off midnight
    const days = Math.round(step / 86400e3)
    const d = new Date(from)
    d.setHours(0, 0, 0, 0)
    if (d.getTime() < from) d.setDate(d.getDate() + 1)
    for (; d.getTime() <= to; d.setDate(d.getDate() + days)) ticks.push(d.getTime())
    return ticks
  }
  const offset = new Date(from).getTimezoneOffset() * 60e3
  for (let t = Math.ceil((from - offset) / step) * step + offset; t <= to; t += step) ticks.push(t)
  return ticks
}

export function formatTick(ms: number, span: number): string {
  const d = new Date(ms)
  const two = (n: number) => String(n).padStart(2, '0')
  if (span <= 2 * 86400e3) return `${two(d.getHours())}:${two(d.getMinutes())}`
  if (span <= 14 * 86400e3) return `${two(d.getDate())}.${two(d.getMonth() + 1)} ${two(d.getHours())}:00`
  return `${two(d.getDate())}.${two(d.getMonth() + 1)}.`
}

/** Paints the grid, the value labels on the left and the time labels below the plot. */
export function paintAxes(
  ctx: CanvasRenderingContext2D,
  pal: Palette,
  area: { from: number; to: number; plotW: number; plotH: number },
  ticks: number[],
  yOf: (v: number) => number,
): void {
  const { plotW, plotH } = area
  ctx.font = '11px system-ui, sans-serif'
  ctx.textBaseline = 'middle'
  ctx.textAlign = 'right'
  ctx.lineWidth = 1

  // horizontal grid and value labels
  for (const v of ticks) {
    const y = Math.round(MARGIN.top + yOf(v)) + 0.5
    ctx.strokeStyle = pal.grid
    ctx.beginPath()
    ctx.moveTo(MARGIN.left, y)
    ctx.lineTo(MARGIN.left + plotW, y)
    ctx.stroke()
    ctx.fillStyle = pal.text
    ctx.fillText(formatValue(v), MARGIN.left - 6, y)
  }
  ctx.textAlign = 'left'
  ctx.fillText('ms', 6, MARGIN.top + 2)

  // vertical grid and time labels
  ctx.textAlign = 'center'
  ctx.textBaseline = 'top'
  const span = area.to - area.from
  for (const t of timeTicks(area.from, area.to)) {
    const x = Math.round(MARGIN.left + ((t - area.from) / span) * plotW) + 0.5
    ctx.strokeStyle = pal.grid
    ctx.beginPath()
    ctx.moveTo(x, MARGIN.top)
    ctx.lineTo(x, MARGIN.top + plotH)
    ctx.stroke()
    ctx.fillStyle = pal.text
    ctx.fillText(formatTick(t, span), x, MARGIN.top + plotH + 6)
  }
}

/** Paints the graph and says where its plot lies; null when the canvas is too small for one. */
export function draw(ctx: CanvasRenderingContext2D, points: Point[], o: DrawOptions): Plot | null {
  const { palette: pal } = o
  ctx.setTransform(o.dpr, 0, 0, o.dpr, 0, 0)
  ctx.clearRect(0, 0, o.width, o.height)
  ctx.fillStyle = pal.background
  ctx.fillRect(0, 0, o.width, o.height)

  const MARGIN = o.compact ? COMPACT_MARGIN : DEFAULT_MARGIN
  const plotW = o.width - MARGIN.left - MARGIN.right
  const plotH = o.height - MARGIN.top - MARGIN.bottom
  if (plotW <= 10 || plotH <= 10) return null
  const log = o.logScale ? logAxis(points) : null
  const axis = log ? { ticks: log.ticks, max: log.max } : niceTicks(yMaxFor(points))
  const view = { width: plotW, height: plotH, from: o.from, to: o.to, yMax: axis.max, yMin: log?.min }
  const yOf = yScale(view)

  if (!o.compact) paintAxes(ctx, pal, { from: o.from, to: o.to, plotW, plotH }, axis.ticks, yOf)

  const span = o.to - o.from
  const geo = buildGeometry(points, view, o.stepMs)
  ctx.save()
  ctx.beginPath()
  ctx.rect(MARGIN.left, MARGIN.top, plotW, plotH)
  ctx.clip()
  ctx.translate(MARGIN.left, MARGIN.top)

  // outage columns
  ctx.fillStyle = pal.outage
  for (const out of geo.outages) ctx.fillRect(out.x0, 0, Math.max(1, out.x1 - out.x0), plotH)

  // rounds with some lost packets: a thin column in the color of the loss, as in the original SmokePing
  const stepPx = (plotW * o.stepMs) / span
  const markW = Math.min(6, Math.max(1.5, stepPx * 0.5))
  ctx.globalAlpha = stepPx >= 4 ? 0.3 : 0.12 // columns that lie close together would turn into a solid block
  for (const m of geo.lossMarks) {
    ctx.fillStyle = lossColor(m.loss, o.lossSteps)
    ctx.fillRect(m.x - markW / 2, 0, markW, plotH)
  }
  ctx.globalAlpha = 1

  // smoke: every band is a translucent shape, the overlap in the middle gives the dark core
  ctx.fillStyle = pal.smoke
  for (const run of o.showSmoke === false ? [] : geo.runs) {
    if (run.xs.length < 2) continue
    for (let k = 0; k < geo.bandCount; k++) {
      const up = run.upper[k] as number[]
      const low = run.lower[k] as number[]
      ctx.beginPath()
      ctx.moveTo(run.xs[0] as number, up[0] as number)
      for (let i = 1; i < run.xs.length; i++) ctx.lineTo(run.xs[i] as number, up[i] as number)
      for (let i = run.xs.length - 1; i >= 0; i--) ctx.lineTo(run.xs[i] as number, low[i] as number)
      ctx.closePath()
      ctx.fill()
    }
  }

  // median line, colored by the packet loss of each segment
  ctx.lineWidth = 1.8
  ctx.lineCap = 'round'
  ctx.lineJoin = 'round'
  for (const run of geo.runs) {
    if (run.xs.length === 1) {
      ctx.fillStyle = lossColor(run.loss[0] as number, o.lossSteps)
      ctx.beginPath()
      ctx.arc(run.xs[0] as number, run.median[0] as number, 2, 0, Math.PI * 2)
      ctx.fill()
      continue
    }
    for (let i = 1; i < run.xs.length; i++) {
      ctx.strokeStyle = lossColor(Math.max(run.loss[i - 1] as number, run.loss[i] as number), o.lossSteps)
      ctx.beginPath()
      ctx.moveTo(run.xs[i - 1] as number, run.median[i - 1] as number)
      ctx.lineTo(run.xs[i] as number, run.median[i] as number)
      ctx.stroke()
    }
  }

  // a dot per measurement when the rounds lie far enough apart to tell them apart
  if (stepPx >= 7) {
    for (const run of geo.runs) {
      run.xs.forEach((x, i) => {
        ctx.fillStyle = lossColor(run.loss[i] as number, o.lossSteps)
        ctx.beginPath()
        ctx.arc(x, run.median[i] as number, 2.3, 0, Math.PI * 2)
        ctx.fill()
      })
    }
  }
  ctx.restore()
  return { left: MARGIN.left, top: MARGIN.top, width: plotW, height: plotH, from: o.from, to: o.to, yOf, palette: pal }
}

/** Reads the colors from the CSS custom properties, so the graph follows light and dark mode. */
export function readPalette(el: HTMLElement): Palette {
  const css = getComputedStyle(el)
  const v = (name: string, fallback: string) => css.getPropertyValue(name).trim() || fallback
  return {
    background: v('--graph-bg', '#ffffff'),
    grid: v('--graph-grid', '#e5e7eb'),
    text: v('--graph-text', '#6b7280'),
    smoke: v('--graph-smoke', 'rgba(55,65,81,0.13)'),
    outage: v('--graph-outage', 'rgba(224,48,48,0.16)'),
    hover: v('--graph-hover', '#111827'),
    selection: v('--graph-selection', 'rgba(47,143,224,0.2)'),
  }
}
