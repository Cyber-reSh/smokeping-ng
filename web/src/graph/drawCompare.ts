// Canvas drawing of the comparison: one median line per host in its own color on shared axes.
import { compareAxis, smokeOf, valuesAt, type CompareSeries } from './compare'
import { MARGIN, paintAxes, type Palette } from './draw'
import { buildGeometry, yScale } from './math'

export interface CompareDrawOptions {
  width: number
  height: number
  dpr: number
  from: number
  to: number
  palette: Palette
  logScale?: boolean
  /** Time (ms) of the round under the pointer, or null. */
  hoverMs: number | null
  /** Pixel range of an ongoing drag selection. */
  selection?: [number, number]
  /** Draws the smoke around the line when only one line is shown. */
  smoke?: boolean
}

/** Height in pixels of the lane at the bottom of the plot in which every host marks its rounds with lost packets. */
const LANE = 3

export function drawCompare(ctx: CanvasRenderingContext2D, series: CompareSeries[], o: CompareDrawOptions): void {
  const pal = o.palette
  ctx.setTransform(o.dpr, 0, 0, o.dpr, 0, 0)
  ctx.clearRect(0, 0, o.width, o.height)
  ctx.fillStyle = pal.background
  ctx.fillRect(0, 0, o.width, o.height)

  const plotW = o.width - MARGIN.left - MARGIN.right
  const plotH = o.height - MARGIN.top - MARGIN.bottom
  if (plotW <= 10 || plotH <= 10) return
  const axis = compareAxis(series, !!o.logScale, o.smoke)
  const withSmoke = smokeOf(series, o.smoke)
  const view = { width: plotW, height: plotH, from: o.from, to: o.to, yMax: axis.max, yMin: axis.min }
  const yOf = yScale(view)
  paintAxes(ctx, pal, { from: o.from, to: o.to, plotW, plotH }, axis.ticks, yOf)

  const span = o.to - o.from
  ctx.save()
  ctx.beginPath()
  ctx.rect(MARGIN.left, MARGIN.top, plotW, plotH)
  ctx.clip()
  ctx.translate(MARGIN.left, MARGIN.top)
  ctx.lineCap = 'round'
  ctx.lineJoin = 'round'

  series.filter((s) => s.visible).forEach((s, lane) => {
    const geo = buildGeometry(s.points, view, s.stepMs)
    const stepPx = (plotW * s.stepMs) / span

    // rounds without any answer: a faint column in the host's color
    ctx.fillStyle = s.color
    ctx.globalAlpha = 0.12
    for (const out of geo.outages) ctx.fillRect(out.x0, 0, Math.max(1, out.x1 - out.x0), plotH)

    // rounds with lost packets: a mark in the host's lane at the bottom, stronger the more was lost
    const markW = Math.min(6, Math.max(1.5, stepPx * 0.5))
    for (const m of geo.lossMarks) {
      ctx.globalAlpha = 0.35 + 0.65 * Math.min(1, m.loss * 4)
      ctx.fillRect(m.x - markW / 2, plotH - LANE * (lane + 1), markW, LANE - 0.5)
    }
    ctx.globalAlpha = 1

    // smoke of the only line shown: every band is a translucent shape, the overlap gives the dark core
    if (s === withSmoke) {
      ctx.fillStyle = pal.smoke
      for (const run of geo.runs) {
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
    }

    ctx.strokeStyle = s.color
    ctx.lineWidth = 1.8
    for (const run of geo.runs) {
      if (run.xs.length === 1) {
        ctx.fillStyle = s.color
        ctx.beginPath()
        ctx.arc(run.xs[0] as number, run.median[0] as number, 2.2, 0, Math.PI * 2)
        ctx.fill()
        continue
      }
      ctx.beginPath()
      ctx.moveTo(run.xs[0] as number, run.median[0] as number)
      for (let i = 1; i < run.xs.length; i++) ctx.lineTo(run.xs[i] as number, run.median[i] as number)
      ctx.stroke()
      // a ring on the line wherever packets were lost, when the rounds lie far enough apart to tell them apart
      if (stepPx >= 7) {
        ctx.lineWidth = 1.5
        run.xs.forEach((x, i) => {
          const lost = (run.loss[i] as number) > 0
          ctx.beginPath()
          ctx.arc(x, run.median[i] as number, lost ? 3.4 : 2, 0, Math.PI * 2)
          if (lost) {
            ctx.fillStyle = pal.background
            ctx.fill()
            ctx.stroke()
          } else {
            ctx.fillStyle = s.color
            ctx.fill()
          }
        })
        ctx.lineWidth = 1.8
      }
    }
  })

  if (o.hoverMs !== null) {
    const x = ((o.hoverMs - o.from) / span) * plotW
    ctx.strokeStyle = pal.hover
    ctx.lineWidth = 1
    ctx.beginPath()
    ctx.moveTo(x, 0)
    ctx.lineTo(x, plotH)
    ctx.stroke()
    const visible = series.filter((s) => s.visible)
    valuesAt(visible, o.hoverMs).forEach((v, i) => {
      const median = v.point?.median
      if (median === null || median === undefined) return
      ctx.fillStyle = (visible[i] as CompareSeries).color
      ctx.strokeStyle = pal.background
      ctx.lineWidth = 2
      ctx.beginPath()
      ctx.arc(x, yOf(median), 4, 0, Math.PI * 2)
      ctx.fill()
      ctx.stroke()
    })
  }
  ctx.restore()

  if (o.selection) {
    const [a, b] = o.selection
    ctx.fillStyle = pal.selection
    ctx.fillRect(Math.min(a, b), MARGIN.top, Math.abs(b - a), plotH)
  }
}
