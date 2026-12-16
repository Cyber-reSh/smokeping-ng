import { useEffect, useMemo, useState } from 'preact/hooks'
import { draw, readPalette } from '../graph/draw'
import { downloadCanvas, renderImage } from '../graph/export'
import { fmtLoss, fmtMs, imageFileName, legendRows, lossLegend, probeText, type Probe } from '../graph/legend'
import { computeStats, hitTest, toTable, type Point } from '../graph/math'
import { useGraphCanvas } from '../graph/useGraphCanvas'
import { t } from '../i18n'

interface Props {
  /** Name of the endpoint, for the saved image. */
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
  /** Tailwind height class of a compact graph; the canvas fills it. */
  height?: string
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

export function SmokeGraph({ title, rangeText, points, from, to, stepSeconds, lossSteps, probe, logScale, showSmoke, compact, loading, onZoom, onZoomBy, onPan, onReset, height }: Props) {
  const [hover, setHover] = useState(-1)
  const [table, setTable] = useState(false)
  const gc = useGraphCanvas({
    from, to, onZoom, onZoomBy, onPan, onReset,
    onHover: (px) => setHover(px === null ? -1 : hitTest(points, (ms) => gc.xOf(ms), px)),
  })
  const { wrap, canvas, size, theme, drag, xOf } = gc

  useEffect(() => {
    const c = canvas.current
    const ctx = c?.getContext('2d')
    if (!c || !ctx) return
    const dpr = window.devicePixelRatio || 1
    c.width = Math.round(size.w * dpr)
    c.height = Math.round(size.h * dpr)
    draw(ctx, points, {
      width: size.w, height: size.h, dpr, from, to, stepMs: stepSeconds * 1000, lossSteps,
      palette: readPalette(c), hoverIndex: hover, selection: drag ?? undefined, logScale, showSmoke, compact,
    })
  }, [points, from, to, stepSeconds, lossSteps, size, hover, drag, theme, logScale, showSmoke, compact])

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
      <div class={`graph-wrap compact relative w-full ${height ?? 'h-14'}`} ref={wrap}>
        {loading && points.length === 0 && <div class="absolute inset-0 animate-pulse rounded-md bg-muted motion-reduce:animate-none" aria-hidden="true" />}
        <canvas ref={canvas} role="img" aria-label={t('Overview of {title}', { title })} style={{ width: `${size.w}px`, height: `${size.h}px` }} />
        {points.length === 0 && !loading && <p class="absolute inset-0 grid place-items-center text-xs text-muted-foreground">{t('No measurements yet.')}</p>}
      </div>
    )
  }
  return (
    <section class="graph-card" aria-label={t('Smoke graph')}>
      <div class="graph-wrap" ref={wrap}>
        <canvas
          ref={canvas}
          role="img"
          tabIndex={0}
          aria-label={summary}
          aria-keyshortcuts="ArrowLeft ArrowRight + - 0"
          style={{ width: `${size.w}px`, height: `${size.h}px`, touchAction: 'pan-y' }}
          {...gc.handlers}
        />
        {points.length === 0 && <p class="graph-empty">{t('No measurements in this range yet. The first values appear after one measuring round.')}</p>}
        {hovered && hover >= 0 && (
          <div class="tooltip" style={{ left: `${Math.min(xOf(Date.parse(hovered.at)) + 12, size.w - 190)}px` }}>
            <strong>{fmtTime(hovered.at)}</strong>
            <span>{t('Median')}: {fmtMs(hovered.median)}</span>
            <span>{t('Range')}: {hovered.ranks.length ? `${fmtMs(hovered.ranks[0] ?? null)} – ${fmtMs(hovered.ranks[hovered.ranks.length - 1] ?? null)}` : '–'}</span>
            <span>{t('Loss')}: {fmtLoss(hovered.loss)}</span>
          </div>
        )}
      </div>
      <div class="legend">
        {rows.map((r) => (
          <dl class="legend-row" key={r.label}>
            <dt>{r.label}</dt>
            {r.items.map((i) => <dd key={i.name}><strong>{i.value}</strong> <span class="muted">{i.name}</span></dd>)}
          </dl>
        ))}
        <ul class="loss-key" aria-label={t('Colors of the median line by packet loss')}>
          {lossKey.map((l) => <li key={l.label}><span class="swatch" style={{ background: l.color }} aria-hidden="true" />{l.label}</li>)}
        </ul>
        {probe && <p class="muted small legend-probe">{t('Probe')}: {probeText(probe, t)}</p>}
      </div>
      <p class="graph-help">
        {onZoom ? t('Drag across the graph to zoom in. Ctrl and the mouse wheel zoom around the pointer; with the graph selected the arrow keys move it, plus and minus zoom, 0 resets.') + ' ' : ''}
        <button type="button" class="link" onClick={saveImage}>{t('Save as image')}</button>
        {' · '}
        <button type="button" class="link" aria-pressed={table} onClick={() => setTable(!table)}>
          {table ? t('Hide table') : t('Show values as table')}
        </button>
      </p>
      {tableRows && (
        <div class="table-scroll">
          <table class="data">
            <caption class="sr-only">{t('Measurements')}</caption>
            <thead><tr>{tableRows.headers.map((h) => <th scope="col" key={h}>{t(h)}</th>)}</tr></thead>
            <tbody>{tableRows.rows.map((r, i) => <tr key={i}>{r.map((c, j) => <td key={j}>{c}</td>)}</tr>)}</tbody>
          </table>
        </div>
      )}
    </section>
  )
}
