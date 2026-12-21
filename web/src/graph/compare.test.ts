import { describe, expect, it } from 'vitest'
import { colorAt, compareAxis, hostsBelow, parseHosts, smokeOf, snapTime, valuesAt, type CompareSeries } from './compare'
import type { Point } from './math'

const at = (sec: number) => new Date(Date.UTC(2026, 11, 14, 10, 0, sec)).toISOString()
const pt = (sec: number, median: number | null, loss = 0): Point => ({ at: at(sec), sent: 20, loss, median, ranks: median === null ? [] : [median - 1, median, median + 1] })
const series = (id: number, points: Point[], visible = true): CompareSeries => ({ id, name: `h${id}`, color: '#000', points, stepMs: 30_000, visible })

describe('parseHosts', () => {
  it('reads a list, drops junk and duplicates, and stops at the maximum', () => {
    expect(parseHosts('k7m2p9xq4t, 7,X,7,0,-2,1.5,b3n8r2s6wa', 10)).toEqual(['k7m2p9xq4t', '7', 'b3n8r2s6wa'])
    expect(parseHosts('1,2,3,4,5', 3)).toEqual(['1', '2', '3'])
    expect(parseHosts(null, 3)).toEqual([])
    expect(parseHosts('', 3)).toEqual([])
  })
})

describe('colorAt', () => {
  it('walks through the palette and starts again at the end', () => {
    expect(colorAt(0, ['a', 'b'])).toBe('a')
    expect(colorAt(3, ['a', 'b'])).toBe('b')
    expect(colorAt(1, [])).toBe('#888888')
  })
})

describe('compareAxis', () => {
  const a = series(1, [pt(0, 10), pt(30, 20)])
  const b = series(2, [pt(0, 200), pt(30, 150)])
  it('fits all visible hosts', () => {
    expect(compareAxis([a, b], false).max).toBeGreaterThanOrEqual(200)
  })
  it('ignores hidden hosts', () => {
    expect(compareAxis([a, { ...b, visible: false }], false).max).toBeLessThan(100)
  })
  it('follows the medians and not the smoke', () => {
    const wide = series(3, [{ ...pt(0, 20), ranks: [1, 20, 900] }])
    expect(compareAxis([wide], false).max).toBeLessThan(100)
  })
  it('reaches the top of the smoke of the only line that is shown with smoke', () => {
    const wide = series(3, [{ ...pt(0, 20), ranks: [1, 20, 900] }])
    expect(compareAxis([wide], false, true).max).toBeGreaterThanOrEqual(900)
    expect(compareAxis([wide, a], false, true).max).toBeLessThan(100)
  })
  it('gives a logarithmic axis its lower end', () => {
    const axis = compareAxis([a, b], true)
    expect(axis.min).toBe(10)
    expect(axis.max).toBeGreaterThanOrEqual(200)
  })
})

describe('smokeOf', () => {
  const a = series(1, [pt(0, 10)])
  const b = series(2, [pt(0, 20)])
  it('names the only visible line when the smoke is on', () => {
    expect(smokeOf([a, { ...b, visible: false }], true)).toBe(a)
    expect(smokeOf([a, b], true)).toBeUndefined()
    expect(smokeOf([a, { ...b, visible: false }], false)).toBeUndefined()
    expect(smokeOf([{ ...a, visible: false }], true)).toBeUndefined()
  })
})

describe('snapTime and valuesAt', () => {
  const a = series(1, [pt(0, 10), pt(30, 20), pt(60, 30)])
  const b = series(2, [pt(15, 5), pt(45, 6)])
  it('snaps to the nearest round of any visible host', () => {
    expect(snapTime([a, b], Date.parse(at(14)))).toBe(Date.parse(at(15)))
    expect(snapTime([a, { ...b, visible: false }], Date.parse(at(14)))).toBe(Date.parse(at(0)))
    expect(snapTime([], 0)).toBeNull()
  })
  it('finds the value of every host and leaves a gap empty', () => {
    const got = valuesAt([a, b], Date.parse(at(30)))
    expect(got[0]?.point?.median).toBe(20)
    expect(got[1]?.point?.median).toBe(5) // the round at 15 s is the nearest one for host 2, within 1.5 steps
    const far = valuesAt([a, b], Date.parse(at(600)))
    expect(far.map((x) => x.point)).toEqual([null, null])
  })
})

describe('hostsBelow', () => {
  const targets = [
    { id: 1, parentId: 0, kind: 'folder' },
    { id: 2, parentId: 1, kind: 'host' },
    { id: 3, parentId: 1, kind: 'folder' },
    { id: 4, parentId: 3, kind: 'host' },
    { id: 5, parentId: 0, kind: 'host' },
  ]
  it('collects the hosts of a folder at every depth and leaves others out', () => {
    expect(hostsBelow(targets, 1)).toEqual([2, 4])
    expect(hostsBelow(targets, 3)).toEqual([4])
    expect(hostsBelow(targets, 0)).toEqual([2, 4, 5])
  })
})
