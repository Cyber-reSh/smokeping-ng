import { useEffect, useMemo, useRef, useState } from 'preact/hooks'
import { draw, readPalette, type Plot } from '../graph/draw'
import { downloadCanvas, renderImage } from '../graph/export'
import { fmtLoss, fmtMs, imageFileName, legendRows, lossLegend, probeText, type Probe } from '../graph/legend'
import { computeStats, hitTest, toTable, type Point } from '../graph/math'
import { useGraphCanvas } from '../graph/useGraphCanvas'
import { t } from '../i18n'
import { Icon } from './Icon'

interface Props {
  /** Name of the host, for the saved image. */
  title: string
  /** The range in words, for the saved image. */
  rangeText: string
  points: Point[]
  from: number
  to: number
  stepSeconds: number
  lossSteps: Array<[number, string]>
  probe?: Probe
  logScale?: boolean
  showSmoke?: boolean
  /** A small graph for a card: no axes, legend, tools or pointer handling. */
  compact?: boolean
  /** What a compact graph says when it has no points. */
  empty?: string
  /** Tailwind height class of a compact graph; the canvas fills it. */
  height?: string
  /** The tools above the canvas, inside the frame of the graph. */
  toolbar?: preact.ComponentChildren
  /** The measurements are still on their way; the empty note waits until they arrived. */
  loading?: boolean
  /** Called when the user drags a range on the graph. */
  onZoom?: (from: number, to: number) => void
  /** Zoom in (factor below 1) or out (above 1) around a point of the graph: anchor 0 is the left edge, 1 the right edge. */
  onZoomBy?: (factor: number, anchor: number) => void
  /** Move the range by a share of its length; negative values go back in time. */
  onPan?: (share: number) => void
  /** Back to the standard range. */
  onReset?: () => void
}

const fmtTime = (iso: string) => new Date(iso).toLocaleString()

export function SmokeGraph({ title, rangeText, points, from, to, stepSeconds, lossSteps, probe, logScale, showSmoke, compact, loading, onZoom, onZoomBy, onPan, onReset, height, empty, toolbar }: Props) {
  const [hover, setHover] = useState(-1)
  const [table, setTable] = useState(false)
  const gc = useGraphCanvas({
    from, to, onZoom, onZoomBy, onPan, onReset,
    onHover: (px) => setHover(px === null ? -1 : hitTest(points, (ms) => gc.xOf(ms), px)),
  })
  const { wrap, canvas, layer, size, theme, drag, xOf } = gc
  const plot = useRef<Plot | null>(null)

  // The graph is painted when its data, range or size change. The pointer only moves the layer above it.
  useEffect(() => {
    const c = canvas.current
    const ctx = c?.getContext('2d')
    if (!c || !ctx) return
    plot.current = draw(ctx, points, {
      width: size.w, height: size.h, dpr: gc.fit(c), from, to, stepMs: stepSeconds * 1000, lossSteps,
      palette: readPalette(c), logScale, showSmoke, compact,
    })
  }, [points, from, to, stepSeconds, lossSteps, size, theme, logScale, showSmoke, compact])

  useEffect(() => {
    const p = hover >= 0 ? points[hover] : undefined
    const at = p ? Date.parse(p.at) : NaN
    const marked = p && p.median !== null && p.ranks.length > 0 && at >= from && at <= to
    gc.paintLayer(plot.current, marked && plot.current ? { ms: at, dots: [{ value: p.median as number, color: plot.current.palette.hover, radius: 3.5 }] } : null)
  }, [points, from, to, stepSeconds, lossSteps, size, theme, logScale, showSmoke, compact, hover, drag])

  const stats = useMemo(() => computeStats(points), [points])
  const rows = useMemo(() => legendRows(stats, t, probe?.kind), [stats, probe?.kind])
  const lossKey = useMemo(() => lossLegend(lossSteps, t), [lossSteps])
  const tableRows = useMemo(() => (table ? toTable(points, fmtTime) : null), [points, table])
  const hovered = hover >= 0 ? points[hover] : undefined

  const saveImage = () => {
    const c = canvas.current
    if (!c) return
    const image = renderImage(points, {
      from, to, stepMs: stepSeconds * 1000, lossSteps, palette: readPalette(c), logScale, showSmoke,
    }, { title, rangeText, rows, probe: probeText(probe, t), lossLegend: lossKey })
    downloadCanvas(image, imageFileName(title, from, to))
  }

  const summary = points.length
    ? t('Round trip time over the selected range: median {median}, lowest {min}, highest {max}, packet loss {loss}.', {
        median: fmtMs(stats.avg), min: fmtMs(stats.min), max: fmtMs(stats.max), loss: fmtLoss(stats.loss),
      })
    : t('No measurements in this range yet.')

  if (compact) {
    return (
      <div class={`relative w-full ${height ?? 'h-14'}`} ref={wrap}>
        {loading && points.length === 0 && <div class="absolute inset-0 animate-pulse rounded-md bg-muted motion-reduce:animate-none" aria-hidden="true" />}
        <canvas ref={canvas} class="block cursor-pointer rounded" role="img" aria-label={t('Overview of {title}', { title })} style={{ width: `${size.w}px`, height: `${size.h}px` }} />
        {points.length === 0 && !loading && <p class="absolute inset-0 grid place-items-center text-xs text-muted-foreground">{empty ?? t('No measurements yet.')}</p>}
      </div>
    )
  }
  return (
    <>
    <section class="overflow-hidden rounded-xl border bg-card shadow-xs" aria-label={t('Smoke graph')}>
      {toolbar}
      <div class="px-2 pt-3"><div class="relative h-(--graph-height)" ref={wrap}>
        <canvas
          ref={canvas}
          role="img"
          tabIndex={0}
          aria-label={summary}
          aria-keyshortcuts="ArrowLeft ArrowRight + - 0"
          class="block cursor-crosshair rounded focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
          style={{ width: `${size.w}px`, height: `${size.h}px`, touchAction: 'pan-y' }}
          {...gc.handlers}
        />
        <canvas ref={layer} aria-hidden="true" class="pointer-events-none absolute left-0 top-0" style={{ width: `${size.w}px`, height: `${size.h}px` }} />
        {points.length === 0 && <p class="pointer-events-none absolute inset-0 grid place-items-center p-4 text-center text-muted-foreground">{t('No measurements in this range yet. The first values appear after one measuring round.')}</p>}
        {hovered && hover >= 0 && (
          <div class="pointer-events-none absolute top-4 z-10 flex w-48 flex-col rounded-lg border bg-popover px-3 py-2 text-xs shadow-lg num" style={{ left: `${Math.min(xOf(Date.parse(hovered.at)) + 12, size.w - 190)}px` }}>
            <strong class="mb-0.5 font-medium">{fmtTime(hovered.at)}</strong>
            <span>{t('Median')}: {fmtMs(hovered.median)}</span>
            <span>{t('Range')}: {hovered.ranks.length ? `${fmtMs(hovered.ranks[0] ?? null)} – ${fmtMs(hovered.ranks[hovered.ranks.length - 1] ?? null)}` : '–'}</span>
            <span>{t('Loss')}: {fmtLoss(hovered.loss)}</span>
          </div>
        )}
      </div></div>
      <div class="border-t">
        {rows.map((r) => (
          <dl class="grid grid-cols-2 border-b last:border-b-0 sm:grid-cols-3 lg:grid-cols-[13rem_repeat(5,minmax(0,1fr))]" key={r.label}>
            <dt class="col-span-full px-4 pt-3 text-xs font-medium text-muted-foreground lg:col-span-1 lg:py-3">{r.label}</dt>
            {r.items.map((i) => (
              <dd key={i.name} class="m-0 px-4 py-2.5 lg:border-l">
                <strong class="block font-semibold num">{i.value}</strong>
                <span class="text-xs text-muted-foreground">{i.name}</span>
              </dd>
            ))}
          </dl>
        ))}
      </div>
    </section>
    <div class="mt-3 flex flex-wrap items-start gap-x-6 gap-y-2 text-xs text-muted-foreground">
      <ul class="flex flex-wrap gap-x-4 gap-y-1" aria-label={t('Colors of the median line by packet loss')}>
        {lossKey.map((l) => <li key={l.label} class="flex items-center gap-1.5"><span class="size-2.5 rounded-full" style={{ background: l.color }} aria-hidden="true" />{l.label}</li>)}
      </ul>
      {probe && <p>{t('Probe')}: {probeText(probe, t)}</p>}
      <p class="ml-auto flex flex-wrap items-center gap-x-3">
        {onZoom && <span class="hidden md:inline">{t('Drag across the graph to zoom in. Ctrl and the mouse wheel zoom around the pointer; with the graph selected the arrow keys move it, plus and minus zoom, 0 resets.')}</span>}
        <button type="button" class="touch-area inline-flex items-center gap-1 font-medium text-foreground hover:underline" onClick={saveImage}><Icon name="download" class="size-3.5" />{t('Save as image')}</button>
        <button type="button" class="touch-area font-medium text-foreground hover:underline" aria-pressed={table} onClick={() => setTable(!table)}>
          {table ? t('Hide table') : t('Show values as table')}
        </button>
      </p>
    </div>
    {tableRows && (
      <div class="relative mt-3 max-h-96 overflow-auto rounded-xl border">
        <table class="w-full text-left text-[13px] num">
          <caption class="sr-only">{t('Measurements')}</caption>
          <thead class="sticky top-0 bg-muted text-xs text-muted-foreground"><tr>{tableRows.headers.map((h) => <th scope="col" class="px-3 py-2 font-medium" key={h}>{t(h)}</th>)}</tr></thead>
          <tbody>{tableRows.rows.map((r, i) => <tr key={i} class="border-t">{r.map((c, j) => <td key={j} class="px-3 py-1.5">{c}</td>)}</tr>)}</tbody>
        </table>
      </div>
    )}
    </>
  )
}
