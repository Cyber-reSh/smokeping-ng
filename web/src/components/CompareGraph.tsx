import { useEffect, useMemo, useState } from 'preact/hooks'
import { snapTime, valuesAt, type CompareSeries } from '../graph/compare'
import { MARGIN, readPalette } from '../graph/draw'
import { drawCompare } from '../graph/drawCompare'
import { downloadCanvas, renderCompareImage } from '../graph/export'
import { fmtLoss, fmtMs, imageFileName } from '../graph/legend'
import { computeStats } from '../graph/math'
import { useGraphCanvas } from '../graph/useGraphCanvas'
import { t } from '../i18n'
import { linkClick } from '../router'

interface Props {
  series: CompareSeries[]
  from: number
  to: number
  logScale?: boolean
  rangeText: string
  onToggle: (id: number) => void
  /** Removes a line from the comparison; without it the legend has no remove column. */
  onRemove?: (id: number) => void
  /** The lines are paths of one check: the legend and the help text speak of paths. */
  paths?: boolean
  onZoom?: (from: number, to: number) => void
  onZoomBy?: (factor: number, anchor: number) => void
  onPan?: (share: number) => void
  onReset?: () => void
}

const fmtTime = (ms: number) => new Date(ms).toLocaleString()

/** Several hosts in one graph: a median line per host, a legend table with numbers and switches per host. */
export function CompareGraph({ series, from, to, logScale, rangeText, onToggle, onRemove, paths, onZoom, onZoomBy, onPan, onReset }: Props) {
  const [hoverMs, setHoverMs] = useState<number | null>(null)
  const gc = useGraphCanvas({
    from, to, onZoom, onZoomBy, onPan, onReset,
    onHover: (px) => {
      if (px === null) return setHoverMs(null)
      const ms = from + ((px - MARGIN.left) / gc.plotW) * (to - from)
      setHoverMs(snapTime(series, ms))
    },
  })
  const { wrap, canvas, size, theme, drag, xOf } = gc

  useEffect(() => {
    const c = canvas.current
    const ctx = c?.getContext('2d')
    if (!c || !ctx) return
    const dpr = window.devicePixelRatio || 1
    c.width = Math.round(size.w * dpr)
    c.height = Math.round(size.h * dpr)
    drawCompare(ctx, series, { width: size.w, height: size.h, dpr, from, to, palette: readPalette(c), logScale, hoverMs, selection: drag ?? undefined })
  }, [series, from, to, size, hoverMs, drag, theme, logScale])

  const stats = useMemo(() => series.map((s) => computeStats(s.points)), [series])
  const visible = series.filter((s) => s.visible)
  const hovered = hoverMs === null ? [] : valuesAt(visible, hoverMs)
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
    const image = renderCompareImage(series, { from, to, palette: readPalette(c), logScale }, { title: t('Comparison'), rangeText, lines })
    downloadCanvas(image, imageFileName('comparison', from, to))
  }

  return (
    <section class="graph-card" aria-label={t('Comparison graph')}>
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
        {nothing && <p class="graph-empty">{t('No measurements in this range yet. The first values appear after one measuring round.')}</p>}
        {hoverMs !== null && hovered.length > 0 && (
          <div class="tooltip tooltip-wide" style={{ left: `${Math.min(xOf(hoverMs) + 12, size.w - 230)}px` }}>
            <strong>{fmtTime(hoverMs)}</strong>
            {hovered.map((v, i) => {
              const s = visible[i] as CompareSeries
              return (
                <span key={s.id} class="tip-row">
                  <i class="swatch" style={{ background: s.color }} aria-hidden="true" />
                  <span class="tip-name">{s.name}</span>
                  <span>{v.point ? (v.point.median === null ? t('no answer') : fmtMs(v.point.median)) : '–'}{v.point && v.point.loss > 0 && v.point.median !== null ? ` · ${fmtLoss(v.point.loss)}` : ''}</span>
                </span>
              )
            })}
          </div>
        )}
      </div>
      <div class="table-scroll">
        <table class="data compare-table">
          <caption class="sr-only">{t('Hosts in this comparison')}</caption>
          <thead>
            <tr>
              <th scope="col">{paths ? t('Path') : t('Host')}</th>
              <th scope="col">{t('average')}</th>
              <th scope="col">{t('highest')}</th>
              <th scope="col">{t('lowest')}</th>
              <th scope="col">{t('now')}</th>
              <th scope="col">{t('Packet loss')}</th>
              {onRemove && <th scope="col"><span class="sr-only">{t('Remove')}</span></th>}
            </tr>
          </thead>
          <tbody>
            {series.map((s, i) => {
              const st = stats[i]
              return (
                <tr key={s.id} class={s.visible ? '' : 'is-off'}>
                  <th scope="row">
                    <label class="compare-host">
                      <input type="checkbox" checked={s.visible} onChange={() => onToggle(s.id)} aria-label={t('Show {name} in the graph', { name: s.name })} />
                      <i class="swatch swatch-line" style={{ background: s.color }} aria-hidden="true" />
                      <a href={s.href ?? `/targets/${s.id}`} onClick={linkClick}>{s.name}</a>
                    </label>
                  </th>
                  <td>{fmtMs(st?.avg ?? null)}</td>
                  <td>{fmtMs(st?.medianMax ?? null)}</td>
                  <td>{fmtMs(st?.medianMin ?? null)}</td>
                  <td>{fmtMs(st?.current ?? null)}</td>
                  <td>{fmtLoss(st?.loss ?? null)}</td>
                  {onRemove && <td><button type="button" class="link" onClick={() => onRemove(s.id)} aria-label={t('Remove {name} from the comparison', { name: s.name })}>{t('Remove')}</button></td>}
                </tr>
              )
            })}
          </tbody>
        </table>
      </div>
      <p class="graph-help">
        {paths
          ? t('The lines show the median round trip time of every path. A short mark in the lowest lane of the graph is a round with lost packets, a hollow ring on a line the same.')
          : t('The lines show the median round trip time of every host. A short mark in the lowest lane of the graph is a round with lost packets, a hollow ring on a line the same.')}{' '}
        {onZoom ? t('Drag across the graph to zoom in. Ctrl and the mouse wheel zoom around the pointer; with the graph selected the arrow keys move it, plus and minus zoom, 0 resets.') + ' ' : ''}
        <button type="button" class="link" onClick={saveImage}>{t('Save as image')}</button>
      </p>
    </section>
  )
}
