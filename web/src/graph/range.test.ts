import { describe, expect, it } from 'vitest'
import { describeRange, panSpan, readView, viewQuery, zoomSpan } from './range'

const H = 3600e3
const now = Date.UTC(2026, 11, 14, 12)

describe('zoomSpan', () => {
  it('zooms out around the middle and keeps the center', () => {
    const s = zoomSpan({ from: now - 2 * H, to: now }, 2, 0.5, 60e3, 1000 * H)
    expect(s.to - s.from).toBe(4 * H)
    expect(s.from + (s.to - s.from) / 2).toBe(now - H)
  })
  it('keeps the point under the pointer fixed when zooming in', () => {
    const start = { from: 0, to: 1000 }
    const s = zoomSpan(start, 0.5, 0.25, 10, 5000)
    expect(s.from + (s.to - s.from) * 0.25).toBeCloseTo(250)
    expect(s.to - s.from).toBe(500)
  })
  it('stops at the shortest and the longest range', () => {
    expect(zoomSpan({ from: 0, to: 1000 }, 0.001, 0.5, 100, 5000).to - 0).toBeGreaterThan(0)
    const small = zoomSpan({ from: 0, to: 1000 }, 0.001, 0.5, 100, 5000)
    expect(small.to - small.from).toBe(100)
    const big = zoomSpan({ from: 0, to: 1000 }, 100, 0.5, 100, 5000)
    expect(big.to - big.from).toBe(5000)
  })
})

describe('panSpan', () => {
  it('moves by a share of the length', () => {
    expect(panSpan({ from: 0, to: 1000 }, -0.5, 5000)).toEqual({ from: -500, to: 500 })
    expect(panSpan({ from: 0, to: 1000 }, 0.25, 5000)).toEqual({ from: 250, to: 1250 })
  })
  it('never moves the end past now', () => {
    expect(panSpan({ from: 4000, to: 5000 }, 1, 5000)).toEqual({ from: 4000, to: 5000 })
    expect(panSpan({ from: 3000, to: 4000 }, 5, 5000)).toEqual({ from: 4000, to: 5000 })
  })
})

describe('readView and viewQuery', () => {
  const presets = ['3h', '30h']
  it('reads a preset, a fixed range and falls back for anything else', () => {
    expect(readView(new URLSearchParams('range=30h'), presets, '3h')).toEqual({ preset: '30h' })
    expect(readView(new URLSearchParams('range=nope'), presets, '3h')).toEqual({ preset: '3h' })
    expect(readView(new URLSearchParams(''), presets, '3h')).toEqual({ preset: '3h' })
    expect(readView(new URLSearchParams('from=2026-12-14T10:00:00Z&to=2026-12-14T11:00:00Z'), presets, '3h')).toEqual({ from: Date.UTC(2026, 11, 14, 10), to: Date.UTC(2026, 11, 14, 11) })
    expect(readView(new URLSearchParams(`from=${now - H}&to=${now}`), presets, '3h')).toEqual({ from: now - H, to: now })
  })
  it('ignores a range whose start lies behind its end or that cannot be read', () => {
    expect(readView(new URLSearchParams('from=2026-12-14T11:00:00Z&to=2026-12-14T10:00:00Z'), presets, '3h')).toEqual({ preset: '3h' })
    expect(readView(new URLSearchParams('from=yesterday&to=today'), presets, '3h')).toEqual({ preset: '3h' })
  })
  it('writes defaults as an empty query and everything else into the link', () => {
    expect(viewQuery({ preset: '3h' }, '3h', { log: false, smoke: true })).toBe('')
    expect(viewQuery({ preset: '30h' }, '3h', { log: true, smoke: false })).toBe('?range=30h&scale=log&smoke=off')
    const q = viewQuery({ from: Date.UTC(2026, 11, 14, 10), to: Date.UTC(2026, 11, 14, 11) }, '3h', { log: false, smoke: true })
    expect(q).toBe('?from=2026-12-14T10%3A00%3A00.000Z&to=2026-12-14T11%3A00%3A00.000Z')
    expect(readView(new URLSearchParams(q), presets, '3h')).toEqual({ from: Date.UTC(2026, 11, 14, 10), to: Date.UTC(2026, 11, 14, 11) })
  })
})

describe('describeRange', () => {
  it('names a preset and shows both ends of a fixed range', () => {
    expect(describeRange({ preset: '3h' }, (id) => `Last ${id}`, String)).toBe('Last 3h')
    expect(describeRange({ from: 1, to: 2 }, () => '', (ms) => `T${ms}`)).toBe('T1 – T2')
  })
})

describe('viewQuery with parameters of the page', () => {
  it('puts them first and keeps the defaults out', () => {
    expect(viewQuery({ preset: '3h' }, '3h', { log: false, smoke: true, extra: { hosts: '4,7' } })).toBe('?hosts=4,7')
    expect(viewQuery({ preset: '30h' }, '3h', { log: true, smoke: true, extra: { hosts: '4' } })).toBe('?hosts=4&range=30h&scale=log')
  })
})
