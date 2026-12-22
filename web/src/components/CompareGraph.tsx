import { useEffect, useMemo, useRef, useState } from 'preact/hooks'
import { smokeOf, snapTime, valuesAt, type CompareSeries } from '../graph/compare'
import { MARGIN, readPalette, type Plot } from '../graph/draw'
import { drawCompare } from '../graph/drawCompare'
import { downloadCanvas, renderCompareImage } from '../graph/export'
import { fmtLoss, fmtMs, imageFileName } from '../graph/legend'
import { computeStats } from '../graph/math'
import { useGraphCanvas } from '../graph/useGraphCanvas'
import { t } from '../i18n'
import { buttonClass, cn } from '../ui/Button'
import { Icon } from './Icon'
import { linkClick } from '../router'
import { targetPath } from '../state'

interface Props {
  series: CompareSeries[]
  from: number
  to: number
  logScale?: boolean
  rangeText: string
  onToggle: (id: number) => void
  /** Removes a line from the comparison; without it the legend has no remove column. */
  onRemove?: (id: number) => void
  /** The lines are paths of one check: the legend and the help text speak of paths, and every row links to the path alone. */
  paths?: boolean
  /** Draws the smoke around the line as soon as only one line is switched on. */
  smoke?: boolean
  onZoom?: (from: number, to: number) => void
  onZoomBy?: (factor: number, anchor: number) => void
  onPan?: (share: number) => void
  onReset?: () => void
  /** The tools above the canvas, inside the frame of the graph. */
  toolbar?: preact.ComponentChildren
}

const fmtTime = (ms: number) => new Date(ms).toLocaleString()

/** Several hosts in one graph: a median line per host, a legend table with numbers and switches per host. */
export function CompareGraph({ series, from, to, logScale, rangeText, onToggle, onRemove, paths, smoke, onZoom, onZoomBy, onPan, onReset, toolbar }: Props) {
  const [hoverMs, setHoverMs] = useState<number | null>(null)
  const gc = useGraphCanvas({
    from, to, onZoom, onZoomBy, onPan, onReset,
    onHover: (px) => {
      if (px === null) return setHoverMs(null)
      const ms = from + ((px - MARGIN.left) / gc.plotW) * (to - from)
      setHoverMs(snapTime(series, ms))
    },
  })
  const { wrap, canvas, layer, size, theme, drag, xOf } = gc
  const plot = useRef<Plot | null>(null)

  // The graph is painted when its data, range or size change. The pointer only moves the layer above it.
  useEffect(() => {
    const c = canvas.current
    const ctx = c?.getContext('2d')
    if (!c || !ctx) return
    plot.current = drawCompare(ctx, series, { width: size.w, height: size.h, dpr: gc.fit(c), from, to, palette: readPalette(c), logScale, smoke })
  }, [series, from, to, size, theme, logScale, smoke])

  useEffect(() => {
    const p = plot.current
    if (hoverMs === null || !p) return gc.paintLayer(p, null)
    const shown = series.filter((s) => s.visible)
    const dots = valuesAt(shown, hoverMs).flatMap((v, i) => {
      const median = v.point?.median
      return median === null || median === undefined ? [] : [{ value: median, color: (shown[i] as CompareSeries).color, radius: 4, ring: p.palette.background }]
    })
    gc.paintLayer(p, { ms: hoverMs, dots })
  }, [series, from, to, size, theme, logScale, smoke, hoverMs, drag])

  const stats = useMemo(() => series.map((s) => computeStats(s.points)), [series])
  const visible = series.filter((s) => s.visible)
  const hovered = hoverMs === null ? [] : valuesAt(visible, hoverMs)
  const alone = smokeOf(series, smoke) !== undefined
  const nothing = visible.every((s) => s.points.length === 0)

  const summary = visible.length
    ? t('Comparison of {count} hosts over the selected range: {names}.', { count: visible.length, names: visible.map((s) => s.name).join(', ') })
    : t('No host is shown. Switch a host on in the table below.')

  const saveImage = () => {
    const c = canvas.current
    if (!c) return
    const lines = visible.map((s) => {
      const st = stats[series.indexOf(s)]
      return {
        color: s.color,
        text: `${s.name}:  ${t('average')} ${fmtMs(st?.avg ?? null)}   ·   ${t('highest')} ${fmtMs(st?.medianMax ?? null)}   ·   ${t('lowest')} ${fmtMs(st?.medianMin ?? null)}   ·   ${t('now')} ${fmtMs(st?.current ?? null)}   ·   ${t('Packet loss')} ${fmtLoss(st?.loss ?? null)}`,
      }
    })
    const image = renderCompareImage(series, { from, to, palette: readPalette(c), logScale, smoke }, { title: t('Comparison'), rangeText, lines })
    downloadCanvas(image, imageFileName('comparison', from, to))
  }

  const num = 'px-3 py-2 text-right num'
  return (
    <>
    <section class="overflow-hidden rounded-xl border bg-card shadow-xs" aria-label={t('Comparison graph')}>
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
        {nothing && <p class="pointer-events-none absolute inset-0 grid place-items-center p-4 text-center text-muted-foreground">{t('No measurements in this range yet. The first values appear after one measuring round.')}</p>}
        {hoverMs !== null && hovered.length > 0 && (
          <div class="pointer-events-none absolute top-4 z-10 flex w-60 flex-col gap-0.5 rounded-lg border bg-popover px-3 py-2 text-xs shadow-lg num" style={{ left: `${Math.min(xOf(hoverMs) + 12, size.w - 250)}px` }}>
            <strong class="mb-0.5 font-medium">{fmtTime(hoverMs)}</strong>
            {hovered.map((v, i) => {
              const s = visible[i] as CompareSeries
              return (
                <span key={s.id} class="flex items-center gap-2">
                  <i class="size-2.5 shrink-0 rounded-full" style={{ background: s.color }} aria-hidden="true" />
                  <span class="min-w-0 flex-1 truncate">{s.name}</span>
                  <span>{v.point ? (v.point.median === null ? t('no answer') : fmtMs(v.point.median)) : '–'}{v.point && v.point.loss > 0 && v.point.median !== null ? ` · ${fmtLoss(v.point.loss)}` : ''}</span>
                </span>
              )
            })}
          </div>
        )}
      </div></div>
      <div class="relative overflow-x-auto border-t">
        <table class="w-full text-[13px]">
          <caption class="sr-only">{t('Hosts in this comparison')}</caption>
          <thead class="bg-muted/60 text-xs text-muted-foreground">
            <tr>
              <th scope="col" class="px-4 py-2 text-left font-medium">{paths ? t('Measured from') : t('Host')}</th>
              <th scope="col" class="px-3 py-2 text-right font-medium">{t('average')}</th>
              <th scope="col" class="px-3 py-2 text-right font-medium">{t('highest')}</th>
              <th scope="col" class="px-3 py-2 text-right font-medium">{t('lowest')}</th>
              <th scope="col" class="px-3 py-2 text-right font-medium">{t('now')}</th>
              <th scope="col" class="px-3 py-2 text-right font-medium">{t('Packet loss')}</th>
              {paths && <th scope="col" class="px-3 py-2 text-right font-medium"><span class="sr-only">{t('Details')}</span></th>}
              {onRemove && <th scope="col" class="w-10"><span class="sr-only">{t('Remove')}</span></th>}
            </tr>
          </thead>
          <tbody>
            {series.map((s, i) => {
              const st = stats[i]
              return (
                <tr key={s.id} class={cn('border-t', !s.visible && 'opacity-50')}>
                  <th scope="row" class="px-4 py-2 text-left font-normal">
                    <label class="inline-flex items-center gap-2.5">
                      <input type="checkbox" class="size-4 accent-[var(--brand)]" checked={s.visible} onChange={() => onToggle(s.id)} aria-label={t('Show {name} in the graph', { name: s.name })} />
                      <i class="h-1 w-4 rounded-full" style={{ background: s.color }} aria-hidden="true" />
                      <a class="font-medium hover:underline" href={s.href ?? targetPath({ id: s.id })} onClick={linkClick}>{s.name}</a>
                    </label>
                  </th>
                  <td class={num}>{fmtMs(st?.avg ?? null)}</td>
                  <td class={num}>{fmtMs(st?.medianMax ?? null)}</td>
                  <td class={num}>{fmtMs(st?.medianMin ?? null)}</td>
                  <td class={num}>{fmtMs(st?.current ?? null)}</td>
                  <td class={num}>{fmtLoss(st?.loss ?? null)}</td>
                  {paths && s.href && (
                    <td class="px-3 py-2 text-right">
                      <a class="inline-flex items-center gap-0.5 whitespace-nowrap text-muted-foreground hover:text-foreground hover:underline" href={s.href} onClick={linkClick} aria-label={t('Open {name} on its own', { name: s.name })}>{t('Details')}<Icon name="right" class="size-3.5" /></a>
                    </td>
                  )}
                  {onRemove && <td class="px-2 py-1 text-right"><button type="button" class={buttonClass('ghost', 'icon-sm')} onClick={() => onRemove(s.id)} aria-label={t('Remove {name} from the comparison', { name: s.name })} title={t('Remove')}><Icon name="close" /></button></td>}
                </tr>
              )
            })}
          </tbody>
        </table>
      </div>
    </section>
    <p class="mt-3 flex flex-wrap items-start gap-x-3 gap-y-1 text-xs text-muted-foreground">
      <span class="max-w-prose">
        {paths
          ? (alone ? t('The grey smoke around the line shows how widely the rounds of this place scatter. Switch another place on in the table to compare again.') : t('The lines show the median round trip time of every place. A short mark in the lowest lane of the graph is a round with lost packets, a hollow ring on a line the same.') + ' ' + t('Switch all places but one off in the table to see its smoke.'))
          : t('The lines show the median round trip time of every host. A short mark in the lowest lane of the graph is a round with lost packets, a hollow ring on a line the same.')}
        {onZoom ? ' ' + t('Drag across the graph to zoom in. Ctrl and the mouse wheel zoom around the pointer; with the graph selected the arrow keys move it, plus and minus zoom, 0 resets.') : ''}
      </span>
      <button type="button" class="touch-area ml-auto inline-flex items-center gap-1 font-medium text-foreground hover:underline" onClick={saveImage}><Icon name="download" class="size-3.5" />{t('Save as image')}</button>
    </p>
    </>
  )
}
