// Renders a graph with its title and legend into one image, for saving or embedding elsewhere.
import type { CompareSeries } from './compare'
import { draw, type DrawOptions } from './draw'
import { drawCompare, type CompareDrawOptions } from './drawCompare'
import type { LegendRow } from './legend'
import type { Point } from './math'

export interface ImageMeta {
  title: string
  rangeText: string
  rows: LegendRow[]
  probe: string
  lossLegend: Array<{ color: string; label: string }>
}

const WIDTH = 960
const GRAPH_HEIGHT = 320
const TITLE_HEIGHT = 44
const LINE_HEIGHT = 19
const SCALE = 2

/** Draws the title, the graph and the legend lines onto a new canvas. */
export function renderImage(points: Point[], o: Omit<DrawOptions, 'width' | 'height' | 'dpr' | 'hoverIndex' | 'selection'>, meta: ImageMeta): HTMLCanvasElement {
  const graph = document.createElement('canvas')
  graph.width = WIDTH * SCALE
  graph.height = GRAPH_HEIGHT * SCALE
  const gctx = graph.getContext('2d')
  const lines = meta.rows.length + (meta.probe ? 1 : 0) + 1
  const height = TITLE_HEIGHT + GRAPH_HEIGHT + 10 + lines * LINE_HEIGHT + 10
  const out = document.createElement('canvas')
  out.width = WIDTH * SCALE
  out.height = height * SCALE
  const ctx = out.getContext('2d')
  if (!gctx || !ctx) return out

  draw(gctx, points, { ...o, width: WIDTH, height: GRAPH_HEIGHT, dpr: SCALE, hoverIndex: -1 })

  ctx.setTransform(SCALE, 0, 0, SCALE, 0, 0)
  ctx.fillStyle = o.palette.background
  ctx.fillRect(0, 0, WIDTH, height)
  ctx.fillStyle = o.palette.text
  ctx.textBaseline = 'alphabetic'
  ctx.font = '600 16px system-ui, sans-serif'
  ctx.textAlign = 'center'
  ctx.fillText(meta.title, WIDTH / 2, 22)
  ctx.font = '12px system-ui, sans-serif'
  ctx.fillText(meta.rangeText, WIDTH / 2, 38)
  ctx.drawImage(graph, 0, TITLE_HEIGHT, WIDTH, GRAPH_HEIGHT)

  ctx.textAlign = 'left'
  let y = TITLE_HEIGHT + GRAPH_HEIGHT + 10 + 13
  ctx.font = '12px system-ui, sans-serif'
  for (const row of meta.rows) {
    ctx.fillText(`${row.label}:  ${row.items.map((i) => `${i.value} ${i.name}`).join('   ·   ')}`, 12, y)
    y += LINE_HEIGHT
  }
  if (meta.probe) {
    ctx.fillText(meta.probe, 12, y)
    y += LINE_HEIGHT
  }
  let x = 12
  for (const l of meta.lossLegend) {
    ctx.fillStyle = l.color
    ctx.fillRect(x, y - 10, 12, 12)
    ctx.fillStyle = o.palette.text
    ctx.fillText(l.label, x + 17, y)
    x += 17 + ctx.measureText(l.label).width + 18
  }
  return out
}

export interface CompareImageMeta {
  title: string
  rangeText: string
  /** One line per host, for example "router: average 12 ms · highest 40 ms". */
  lines: Array<{ color: string; text: string }>
}

/** Draws the title, the comparison graph and one legend line per host onto a new canvas. */
export function renderCompareImage(series: CompareSeries[], o: Omit<CompareDrawOptions, 'width' | 'height' | 'dpr' | 'hoverMs' | 'selection'>, meta: CompareImageMeta): HTMLCanvasElement {
  const graph = document.createElement('canvas')
  graph.width = WIDTH * SCALE
  graph.height = GRAPH_HEIGHT * SCALE
  const gctx = graph.getContext('2d')
  const height = TITLE_HEIGHT + GRAPH_HEIGHT + 10 + meta.lines.length * LINE_HEIGHT + 10
  const out = document.createElement('canvas')
  out.width = WIDTH * SCALE
  out.height = height * SCALE
  const ctx = out.getContext('2d')
  if (!gctx || !ctx) return out

  drawCompare(gctx, series, { ...o, width: WIDTH, height: GRAPH_HEIGHT, dpr: SCALE, hoverMs: null })

  ctx.setTransform(SCALE, 0, 0, SCALE, 0, 0)
  ctx.fillStyle = o.palette.background
  ctx.fillRect(0, 0, WIDTH, height)
  ctx.fillStyle = o.palette.text
  ctx.textBaseline = 'alphabetic'
  ctx.font = '600 16px system-ui, sans-serif'
  ctx.textAlign = 'center'
  ctx.fillText(meta.title, WIDTH / 2, 22)
  ctx.font = '12px system-ui, sans-serif'
  ctx.fillText(meta.rangeText, WIDTH / 2, 38)
  ctx.drawImage(graph, 0, TITLE_HEIGHT, WIDTH, GRAPH_HEIGHT)

  ctx.textAlign = 'left'
  let y = TITLE_HEIGHT + GRAPH_HEIGHT + 10 + 13
  for (const l of meta.lines) {
    ctx.fillStyle = l.color
    ctx.fillRect(12, y - 10, 14, 4)
    ctx.fillStyle = o.palette.text
    ctx.fillText(l.text, 34, y)
    y += LINE_HEIGHT
  }
  return out
}

/** Offers the canvas as a download. */
export function downloadCanvas(c: HTMLCanvasElement, fileName: string): void {
  c.toBlob((blob) => {
    if (!blob) return
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = fileName
    document.body.appendChild(a)
    a.click()
    a.remove()
    setTimeout(() => URL.revokeObjectURL(url), 1000)
  }, 'image/png')
}
