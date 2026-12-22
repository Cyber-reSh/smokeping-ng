import { cleanup, fireEvent, render } from '@testing-library/preact'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { CompareGraph } from './components/CompareGraph'
import { SmokeGraph } from './components/SmokeGraph'
import { FakeResizeObserver } from './test-api'

/** A drawing context that counts what is drawn on its canvas. */
function recordCanvases(): Map<HTMLCanvasElement, string[]> {
  const drawn = new Map<HTMLCanvasElement, string[]>()
  vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockImplementation(function (this: HTMLCanvasElement) {
    let calls = drawn.get(this)
    if (!calls) drawn.set(this, (calls = []))
    const list = calls
    return new Proxy({}, {
      get: (_, name) => (...args: unknown[]) => { list.push(`${String(name)}(${args.map((a) => (typeof a === 'number' ? Math.round(a) : '')).join(',')})`) },
      set: () => true,
    }) as never
  })
  return drawn
}

const now = Date.UTC(2026, 11, 22, 12)
const points = Array.from({ length: 30 }, (_, i) => ({ at: new Date(now - (30 - i) * 60e3).toISOString(), median: 10 + i, loss: 0, sent: 3, ranks: [9 + i, 10 + i, 11 + i] }))
const range = { from: now - 31 * 60e3, to: now }

beforeEach(() => {
  vi.stubGlobal('ResizeObserver', FakeResizeObserver)
  vi.stubGlobal('matchMedia', () => ({ matches: false, addEventListener() {}, removeEventListener() {} }))
})
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

/** Moves the pointer over the graph and says what was drawn on the graph itself and on the layer above it. */
function hover(drawn: Map<HTMLCanvasElement, string[]>) {
  const graph = document.querySelector('canvas[role=img]') as HTMLCanvasElement
  const layer = document.querySelector('canvas[aria-hidden=true]') as HTMLCanvasElement
  expect(layer).toBeTruthy()
  const before = drawn.get(graph)!.length
  expect(before).toBeGreaterThan(20)
  drawn.get(layer)?.splice(0)
  fireEvent.pointerMove(graph, { clientX: 100 })
  fireEvent.pointerMove(graph, { clientX: 120 })
  return { onGraph: drawn.get(graph)!.length - before, onLayer: drawn.get(layer) ?? [] }
}

describe('the pointer over a graph', () => {
  it('draws only the marker of the smoke graph anew', () => {
    const drawn = recordCanvases()
    render(<SmokeGraph title="router" rangeText="" points={points} {...range} stepSeconds={60} lossSteps={[[0, '#2fbf4a']]} onZoom={() => undefined} />)
    const { onGraph, onLayer } = hover(drawn)
    expect(onGraph).toBe(0)
    expect(onLayer.some((c) => c.startsWith('arc('))).toBe(true)
    // The marker is a line and a dot; the smoke and the axes are not part of it.
    expect(onLayer.length).toBeLessThan(40)
    expect(document.body.textContent).toContain('Median')
  })

  it('draws only the marker of the comparison anew', () => {
    const drawn = recordCanvases()
    const series = [
      { id: 1, name: 'A', color: '#111', points, stepMs: 60e3, visible: true },
      { id: 2, name: 'B', color: '#222', points: points.map((p) => ({ ...p, median: p.median + 5 })), stepMs: 60e3, visible: true },
    ]
    render(<CompareGraph series={series} {...range} rangeText="" onToggle={() => undefined} onRemove={() => undefined} onZoom={() => undefined} />)
    const { onGraph, onLayer } = hover(drawn)
    expect(onGraph).toBe(0)
    // One dot per host.
    expect(onLayer.filter((c) => c.startsWith('arc(')).length % 2).toBe(0)
    expect(onLayer.some((c) => c.startsWith('arc('))).toBe(true)
  })

  it('takes the marker away when the pointer leaves', () => {
    const drawn = recordCanvases()
    render(<SmokeGraph title="router" rangeText="" points={points} {...range} stepSeconds={60} lossSteps={[[0, '#2fbf4a']]} onZoom={() => undefined} />)
    hover(drawn)
    const layer = document.querySelector('canvas[aria-hidden=true]') as HTMLCanvasElement
    drawn.get(layer)!.splice(0)
    fireEvent.pointerLeave(document.querySelector('canvas[role=img]')!)
    expect(drawn.get(layer)!.some((c) => c.startsWith('clearRect('))).toBe(true)
    expect(drawn.get(layer)!.some((c) => c.startsWith('arc('))).toBe(false)
  })

  it('shows the dragged range on the layer above the graph', () => {
    const drawn = recordCanvases()
    render(<SmokeGraph title="router" rangeText="" points={points} {...range} stepSeconds={60} lossSteps={[[0, '#2fbf4a']]} onZoom={() => undefined} />)
    const graph = document.querySelector('canvas[role=img]') as HTMLCanvasElement
    graph.setPointerCapture = () => undefined
    const layer = document.querySelector('canvas[aria-hidden=true]') as HTMLCanvasElement
    const before = drawn.get(graph)!.length
    fireEvent.pointerDown(graph, { clientX: 70, pointerId: 1 })
    fireEvent.pointerMove(graph, { clientX: 110 })
    expect(drawn.get(graph)!.length).toBe(before)
    expect(drawn.get(layer)!.some((c) => c.startsWith('fillRect(70,'))).toBe(true)
  })
})
