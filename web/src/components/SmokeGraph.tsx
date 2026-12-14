import { useEffect, useMemo, useRef, useState } from 'preact/hooks'
import { PAN_KEY_SHARE, ZOOM_FACTOR, ZOOM_WHEEL_FACTOR } from '../defaults'
import { draw, MARGIN, readPalette } from '../graph/draw'
import { downloadCanvas, renderImage } from '../graph/export'
import { fmtLoss, fmtMs, imageFileName, legendRows, lossLegend, probeText, type Probe } from '../graph/legend'
import { computeStats, hitTest, toTable, type Point } from '../graph/math'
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

export function SmokeGraph({ title, rangeText, points, from, to, stepSeconds, lossSteps, probe, logScale, showSmoke, onZoom, onZoomBy, onPan, onReset }: Props) {
  const wrap = useRef<HTMLDivElement>(null)
  const canvas = useRef<HTMLCanvasElement>(null)
  const [size, setSize] = useState({ w: 800, h: 300 })
  const [hover, setHover] = useState(-1)
  const [drag, setDrag] = useState<[number, number] | null>(null)
  const [table, setTable] = useState(false)
  const [theme, setTheme] = useState(0)

  useEffect(() => {
    const el = wrap.current
    if (!el) return
    const ro = new ResizeObserver(() => setSize({ w: Math.max(260, el.clientWidth), h: el.clientHeight || 300 }))
    ro.observe(el)
    setSize({ w: Math.max(260, el.clientWidth), h: el.clientHeight || 300 })
    // repaint when the light or dark mode changes
    const mq = window.matchMedia('(prefers-color-scheme: dark)')
    const onTheme = () => setTheme((n) => n + 1)
    mq.addEventListener('change', onTheme)
    const mo = new MutationObserver(onTheme)
    mo.observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] })
    return () => {
      ro.disconnect()
      mq.removeEventListener('change', onTheme)
      mo.disconnect()
    }
  }, [])

  const plotW = size.w - MARGIN.left - MARGIN.right
  const xOf = (ms: number) => MARGIN.left + ((ms - from) / (to - from)) * plotW
  const anchorOf = (px: number) => Math.min(1, Math.max(0, (px - MARGIN.left) / plotW))

  useEffect(() => {
    const c = canvas.current
    const ctx = c?.getContext('2d')
    if (!c || !ctx) return
    const dpr = window.devicePixelRatio || 1
    c.width = Math.round(size.w * dpr)
    c.height = Math.round(size.h * dpr)
    draw(ctx, points, {
      width: size.w, height: size.h, dpr, from, to, stepMs: stepSeconds * 1000, lossSteps,
      palette: readPalette(c), hoverIndex: hover, selection: drag ?? undefined, logScale, showSmoke,
    })
  }, [points, from, to, stepSeconds, lossSteps, size, hover, drag, theme, logScale, showSmoke])

  // Ctrl or Cmd with the mouse wheel zooms around the pointer; the wheel alone keeps scrolling the page.
  const wheelHandler = useRef<(e: WheelEvent) => void>(() => undefined)
  wheelHandler.current = (e: WheelEvent) => {
    if (!onZoomBy || !(e.ctrlKey || e.metaKey)) return
    e.preventDefault()
    const left = canvas.current?.getBoundingClientRect().left ?? 0
    onZoomBy(e.deltaY < 0 ? 1 / ZOOM_WHEEL_FACTOR : ZOOM_WHEEL_FACTOR, anchorOf(e.clientX - left))
  }
  useEffect(() => {
    const c = canvas.current
    if (!c) return
    const listener = (e: WheelEvent) => wheelHandler.current(e)
    c.addEventListener('wheel', listener, { passive: false })
    return () => c.removeEventListener('wheel', listener)
  }, [])

  const stats = useMemo(() => computeStats(points), [points])
  const rows = useMemo(() => legendRows(stats, t), [stats])
  const lossKey = useMemo(() => lossLegend(lossSteps, t), [lossSteps])
  const tableRows = useMemo(() => (table ? toTable(points, fmtTime) : null), [points, table])
  const hovered = hover >= 0 ? points[hover] : undefined

  const pixel = (e: PointerEvent) => (e.clientX - (canvas.current?.getBoundingClientRect().left ?? 0))
  const onMove = (e: PointerEvent) => {
    const px = pixel(e)
    if (drag) setDrag([drag[0], px])
    else setHover(px >= MARGIN.left && px <= MARGIN.left + plotW ? hitTest(points, xOf, px) : -1)
  }
  const onDown = (e: PointerEvent) => {
    if (!onZoom) return
    ;(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId)
    setDrag([pixel(e), pixel(e)])
  }
  const onUp = () => {
    if (drag && onZoom && Math.abs(drag[1] - drag[0]) > 8) {
      const toMs = (px: number) => from + ((Math.min(Math.max(px, MARGIN.left), MARGIN.left + plotW) - MARGIN.left) / plotW) * (to - from)
      const a = toMs(drag[0])
      const b = toMs(drag[1])
      onZoom(Math.min(a, b), Math.max(a, b))
    }
    setDrag(null)
  }
  const onKey = (e: KeyboardEvent) => {
    const act = (fn?: () => void) => { if (fn) { e.preventDefault(); fn() } }
    if (e.key === 'ArrowLeft') act(onPan && (() => onPan(-PAN_KEY_SHARE)))
    else if (e.key === 'ArrowRight') act(onPan && (() => onPan(PAN_KEY_SHARE)))
    else if (e.key === '+' || e.key === '=') act(onZoomBy && (() => onZoomBy(1 / ZOOM_FACTOR, 0.5)))
    else if (e.key === '-') act(onZoomBy && (() => onZoomBy(ZOOM_FACTOR, 0.5)))
    else if (e.key === '0' || e.key === 'Home') act(onReset)
  }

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
          onPointerMove={onMove}
          onPointerLeave={() => !drag && setHover(-1)}
          onPointerDown={onDown}
          onPointerUp={onUp}
          onPointerCancel={() => setDrag(null)}
          onDblClick={onReset}
          onKeyDown={onKey}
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
