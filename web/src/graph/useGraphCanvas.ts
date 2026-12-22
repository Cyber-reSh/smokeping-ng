// What every graph canvas needs: its size, the repaint on a theme change, dragging a range, the keyboard and
// Ctrl+wheel zoom. The pages decide what the pointer position means (which point or time is under it).
import { useEffect, useRef, useState } from 'preact/hooks'
import { PAN_KEY_SHARE, ZOOM_FACTOR, ZOOM_WHEEL_FACTOR } from '../defaults'
import { drawLayer, MARGIN, type Marker, type Plot } from './draw'

export interface CanvasOptions {
  from: number
  to: number
  /** Called with the pixel x under the pointer inside the plot, or null when the pointer is elsewhere. */
  onHover?: (px: number | null) => void
  onZoom?: (from: number, to: number) => void
  /** Zoom in (factor below 1) or out (above 1) around a point of the graph: anchor 0 is the left edge, 1 the right edge. */
  onZoomBy?: (factor: number, anchor: number) => void
  /** Move the range by a share of its length; negative values go back in time. */
  onPan?: (share: number) => void
  onReset?: () => void
}

// Narrow enough for the small graph on a card, wide enough for the axis labels.
const MIN_WIDTH = 160

export function useGraphCanvas(o: CanvasOptions) {
  const wrap = useRef<HTMLDivElement>(null)
  const canvas = useRef<HTMLCanvasElement>(null)
  // The layer above the graph: the marker under the pointer and the range being dragged.
  const layer = useRef<HTMLCanvasElement>(null)
  const [size, setSize] = useState({ w: 800, h: 300 })
  const [drag, setDrag] = useState<[number, number] | null>(null)
  const [theme, setTheme] = useState(0)

  useEffect(() => {
    const el = wrap.current
    if (!el) return
    const ro = new ResizeObserver(() => setSize({ w: Math.max(MIN_WIDTH, el.clientWidth), h: el.clientHeight || 300 }))
    ro.observe(el)
    setSize({ w: Math.max(MIN_WIDTH, el.clientWidth), h: el.clientHeight || 300 })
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
  const xOf = (ms: number) => MARGIN.left + ((ms - o.from) / (o.to - o.from)) * plotW
  const anchorOf = (px: number) => Math.min(1, Math.max(0, (px - MARGIN.left) / plotW))
  const pixel = (e: PointerEvent) => e.clientX - (canvas.current?.getBoundingClientRect().left ?? 0)

  // Ctrl or Cmd with the mouse wheel zooms around the pointer; the wheel alone keeps scrolling the page.
  const wheelHandler = useRef<(e: WheelEvent) => void>(() => undefined)
  wheelHandler.current = (e: WheelEvent) => {
    if (!o.onZoomBy || !(e.ctrlKey || e.metaKey)) return
    e.preventDefault()
    const left = canvas.current?.getBoundingClientRect().left ?? 0
    o.onZoomBy(e.deltaY < 0 ? 1 / ZOOM_WHEEL_FACTOR : ZOOM_WHEEL_FACTOR, anchorOf(e.clientX - left))
  }
  useEffect(() => {
    const c = canvas.current
    if (!c) return
    const listener = (e: WheelEvent) => wheelHandler.current(e)
    c.addEventListener('wheel', listener, { passive: false })
    return () => c.removeEventListener('wheel', listener)
  }, [])

  const handlers = {
    onPointerMove: (e: PointerEvent) => {
      const px = pixel(e)
      if (drag) setDrag([drag[0], px])
      else o.onHover?.(px >= MARGIN.left && px <= MARGIN.left + plotW ? px : null)
    },
    onPointerLeave: () => { if (!drag) o.onHover?.(null) },
    onPointerDown: (e: PointerEvent) => {
      if (!o.onZoom) return
      ;(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId)
      setDrag([pixel(e), pixel(e)])
    },
    onPointerUp: () => {
      if (drag && o.onZoom && Math.abs(drag[1] - drag[0]) > 8) {
        const toMs = (px: number) => o.from + ((Math.min(Math.max(px, MARGIN.left), MARGIN.left + plotW) - MARGIN.left) / plotW) * (o.to - o.from)
        const a = toMs(drag[0])
        const b = toMs(drag[1])
        o.onZoom(Math.min(a, b), Math.max(a, b))
      }
      setDrag(null)
    },
    onPointerCancel: () => setDrag(null),
    onDblClick: () => o.onReset?.(),
    onKeyDown: (e: KeyboardEvent) => {
      const act = (fn?: () => void) => { if (fn) { e.preventDefault(); fn() } }
      if (e.key === 'ArrowLeft') act(o.onPan && (() => o.onPan?.(-PAN_KEY_SHARE)))
      else if (e.key === 'ArrowRight') act(o.onPan && (() => o.onPan?.(PAN_KEY_SHARE)))
      else if (e.key === '+' || e.key === '=') act(o.onZoomBy && (() => o.onZoomBy?.(1 / ZOOM_FACTOR, 0.5)))
      else if (e.key === '-') act(o.onZoomBy && (() => o.onZoomBy?.(ZOOM_FACTOR, 0.5)))
      else if (e.key === '0' || e.key === 'Home') act(o.onReset)
    },
  }
  /** Gives the canvas the size of the graph in device pixels; a canvas that already has it keeps its picture. */
  const fit = (c: HTMLCanvasElement): number => {
    const dpr = window.devicePixelRatio || 1
    const w = Math.round(size.w * dpr), h = Math.round(size.h * dpr)
    if (c.width !== w) c.width = w
    if (c.height !== h) c.height = h
    return dpr
  }
  /** Paints the marker and the dragged range above the graph that `plot` describes. */
  const paintLayer = (plot: Plot | null, marker: Marker | null) => {
    const c = layer.current
    const ctx = c?.getContext('2d')
    if (!c || !ctx) return
    drawLayer(ctx, plot, { width: size.w, height: size.h, dpr: fit(c), marker, selection: drag })
  }
  return { wrap, canvas, layer, size, theme, drag, plotW, xOf, handlers, fit, paintLayer }
}
