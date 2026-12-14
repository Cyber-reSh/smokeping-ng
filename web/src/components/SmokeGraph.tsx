import { useEffect, useMemo, useRef, useState } from 'preact/hooks'
import { draw, MARGIN, readPalette } from '../graph/draw'
import { computeStats, hitTest, toTable, type Point } from '../graph/math'
import { t } from '../i18n'

interface Props {
  points: Point[]
  from: number
  to: number
  stepSeconds: number
  lossSteps: Array<[number, string]>
  /** Called when the user drags a range on the graph. */
  onZoom?: (from: number, to: number) => void
}

const fmtMs = (v: number | null) => (v === null ? '–' : `${v.toFixed(v < 10 ? 2 : 1)} ms`)
const fmtLoss = (v: number | null) => (v === null ? '–' : `${(v * 100).toFixed(v > 0 && v < 0.1 ? 1 : 0)} %`)
const fmtTime = (iso: string) => new Date(iso).toLocaleString()

export function SmokeGraph({ points, from, to, stepSeconds, lossSteps, onZoom }: Props) {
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

  useEffect(() => {
    const c = canvas.current
    const ctx = c?.getContext('2d')
    if (!c || !ctx) return
    const dpr = window.devicePixelRatio || 1
    c.width = Math.round(size.w * dpr)
    c.height = Math.round(size.h * dpr)
    draw(ctx, points, {
      width: size.w, height: size.h, dpr, from, to, stepMs: stepSeconds * 1000, lossSteps,
      palette: readPalette(c), hoverIndex: hover, selection: drag ?? undefined,
    })
  }, [points, from, to, stepSeconds, lossSteps, size, hover, drag, theme])

  const stats = useMemo(() => computeStats(points), [points])
  const rows = useMemo(() => (table ? toTable(points, fmtTime) : null), [points, table])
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

  const summary = points.length
    ? t('Round trip time over the selected range: median {median}, lowest {min}, highest {max}, packet loss {loss}.', {
        median: fmtMs(stats.avg), min: fmtMs(stats.min), max: fmtMs(stats.max), loss: fmtLoss(stats.loss),
      })
    : t('No measurements in this range yet.')

  return (
    <section class="graph-card" aria-label={t('Smoke graph')}>
      <dl class="stats">
        <div><dt>{t('Now')}</dt><dd>{fmtMs(stats.current)}</dd></div>
        <div><dt>{t('Average median')}</dt><dd>{fmtMs(stats.avg)}</dd></div>
        <div><dt>{t('Lowest')}</dt><dd>{fmtMs(stats.min)}</dd></div>
        <div><dt>{t('Highest')}</dt><dd>{fmtMs(stats.max)}</dd></div>
        <div><dt>{t('Packet loss')}</dt><dd>{fmtLoss(stats.loss)}</dd></div>
      </dl>
      <div class="graph-wrap" ref={wrap}>
        <canvas
          ref={canvas}
          role="img"
          aria-label={summary}
          style={{ width: `${size.w}px`, height: `${size.h}px`, touchAction: 'pan-y' }}
          onPointerMove={onMove}
          onPointerLeave={() => !drag && setHover(-1)}
          onPointerDown={onDown}
          onPointerUp={onUp}
          onPointerCancel={() => setDrag(null)}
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
      <p class="graph-help">
        {onZoom ? t('Drag across the graph to zoom in.') + ' ' : ''}
        <button type="button" class="link" aria-pressed={table} onClick={() => setTable(!table)}>
          {table ? t('Hide table') : t('Show values as table')}
        </button>
      </p>
      {rows && (
        <div class="table-scroll">
          <table class="data">
            <caption class="sr-only">{t('Measurements')}</caption>
            <thead><tr>{rows.headers.map((h) => <th scope="col" key={h}>{t(h)}</th>)}</tr></thead>
            <tbody>{rows.rows.map((r, i) => <tr key={i}>{r.map((c, j) => <td key={j}>{c}</td>)}</tr>)}</tbody>
          </table>
        </div>
      )}
    </section>
  )
}
