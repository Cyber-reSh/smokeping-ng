import { describe, expect, it } from 'vitest'
import {
  bandCountFor,
  buildBands,
  buildGeometry,
  computeStats,
  hitTest,
  lossColor,
  niceTicks,
  parseLossSteps,
  quantile,
  toTable,
  yMaxFor,
  type Point,
} from './math'

const ranks20 = Array.from({ length: 20 }, (_, i) => i + 1) // 1..20
const t0 = Date.UTC(2026, 11, 13, 10, 0, 0)
const at = (sec: number) => new Date(t0 + sec * 1000).toISOString()
const pt = (sec: number, ranks: number[], loss = 0, sent = 20): Point => ({
  at: at(sec),
  sent,
  loss,
  median: ranks.length ? quantile(ranks, 0.5) : null,
  ranks,
})

describe('buildBands', () => {
  it('makes 10 bands from 20 ranks', () => {
    expect(buildBands(ranks20)).toHaveLength(10)
  })
  it('lets band 0 reach from the smallest to the largest value', () => {
    const b = buildBands(ranks20)
    expect(b[0]).toMatchObject({ from: 1, to: 20, level: 0 })
    expect(b[9]).toMatchObject({ from: 10, to: 11, level: 9 })
  })
  it('makes one band from 3 ranks', () => {
    expect(buildBands([5, 6, 7])).toEqual([{ from: 5, to: 7, level: 0 }])
  })
  it('makes no band from one or no rank', () => {
    expect(buildBands([5])).toEqual([])
    expect(buildBands([])).toEqual([])
  })
})

describe('quantile', () => {
  it('interpolates between ranks', () => {
    expect(quantile([0, 10], 0.5)).toBe(5)
    expect(quantile([1, 2, 3], 1)).toBe(3)
    expect(quantile([4], 0.3)).toBe(4)
  })
})

describe('lossColor', () => {
  const steps = parseLossSteps('0:#00ff00,0.05:#0000ff,0.4:#ff00ff,1:#ff0000')
  it('gives green for no loss and red for total loss', () => {
    expect(lossColor(0, steps)).toBe('#00ff00')
    expect(lossColor(1, steps)).toBe('#ff0000')
  })
  it('does not interpolate but takes the next higher step', () => {
    expect(lossColor(0.01, steps)).toBe('#0000ff')
    expect(lossColor(0.05, steps)).toBe('#0000ff')
    expect(lossColor(0.051, steps)).toBe('#ff00ff')
  })
  it('falls back to the last step for odd values', () => {
    expect(lossColor(7, steps)).toBe('#ff0000')
    expect(lossColor(NaN, steps)).toBe('#ff0000')
  })
  it('parses the setting and ignores broken items', () => {
    expect(parseLossSteps('0:#111111, x, 1:#222222')).toEqual([
      [0, '#111111'],
      [1, '#222222'],
    ])
  })
})

describe('niceTicks', () => {
  it('rounds the maximum up to a tick', () => {
    const t = niceTicks(47)
    expect(t.ticks[0]).toBe(0)
    expect(t.max).toBeGreaterThanOrEqual(47)
    expect(t.ticks.at(-1)).toBe(t.max)
    expect(t.ticks.length).toBeGreaterThanOrEqual(3)
    expect(t.ticks.length).toBeLessThanOrEqual(8)
  })
  it('copes with zero and tiny values', () => {
    expect(niceTicks(0).max).toBeGreaterThan(0)
    expect(niceTicks(0.03).max).toBeGreaterThanOrEqual(0.03)
  })
})

describe('yMaxFor', () => {
  it('covers the largest rank with headroom', () => {
    const y = yMaxFor([pt(0, ranks20), pt(30, [1, 2, 90])])
    expect(y).toBeGreaterThan(90)
  })
  it('has a sane default for an empty series or all-lost points', () => {
    expect(yMaxFor([])).toBeGreaterThan(0)
    expect(yMaxFor([pt(0, [], 1)])).toBeGreaterThan(0)
  })
})

describe('buildGeometry', () => {
  const view = { width: 600, height: 200, from: t0, to: t0 + 600_000, yMax: 100 }

  it('splits runs where the median is missing', () => {
    const pts = [pt(0, ranks20), pt(30, ranks20), pt(60, [], 1), pt(90, ranks20), pt(120, ranks20)]
    const g = buildGeometry(pts, view, 30_000)
    expect(g.runs).toHaveLength(2)
    expect(g.runs[0]!.xs).toHaveLength(2)
    expect(g.runs[1]!.xs).toHaveLength(2)
  })

  it('marks fully lost rounds as outage columns around their time', () => {
    const g = buildGeometry([pt(0, ranks20), pt(300, [], 1)], view, 30_000)
    expect(g.outages).toHaveLength(1)
    const o = g.outages[0]!
    expect(o.x1).toBeGreaterThan(o.x0)
    expect(o.x0).toBeLessThan((300 / 600) * view.width)
    expect(o.x1).toBeGreaterThan((300 / 600) * view.width)
  })

  it('splits runs at data gaps longer than one and a half steps', () => {
    const pts = [pt(0, ranks20), pt(30, ranks20), pt(200, ranks20), pt(230, ranks20)]
    expect(buildGeometry(pts, view, 30_000).runs).toHaveLength(2)
    expect(buildGeometry(pts, view, 200_000).runs).toHaveLength(1)
  })

  it('creates nested bands with the outer band spanning the full range', () => {
    const g = buildGeometry([pt(0, ranks20), pt(30, ranks20)], view, 30_000)
    expect(g.bandCount).toBe(10)
    const run = g.runs[0]!
    // pixel y grows downwards: upper value => smaller y
    expect(run.upper[0]![0]).toBeCloseTo(200 - (20 / 100) * 200)
    expect(run.lower[0]![0]).toBeCloseTo(200 - (1 / 100) * 200)
    for (let k = 1; k < g.bandCount; k++) {
      expect(run.upper[k]![0]!).toBeGreaterThanOrEqual(run.upper[k - 1]![0]!)
      expect(run.lower[k]![0]!).toBeLessThanOrEqual(run.lower[k - 1]![0]!)
    }
  })

  it('keeps the band count of the series when a point has fewer answers', () => {
    const g = buildGeometry([pt(0, ranks20), pt(30, [5, 6, 7, 8], 0.8)], view, 30_000)
    expect(g.bandCount).toBe(10)
    const run = g.runs[0]!
    expect(run.upper[0]![1]).toBeCloseTo(200 - (8 / 100) * 200)
    expect(run.lower[0]![1]).toBeCloseTo(200 - (5 / 100) * 200)
  })

  it('carries the loss and the median line per point', () => {
    const g = buildGeometry([pt(0, ranks20, 0.25)], view, 30_000)
    expect(g.runs[0]!.loss).toEqual([0.25])
    expect(g.runs[0]!.median[0]).toBeCloseTo(200 - (10.5 / 100) * 200)
  })

  it('ignores points outside the time range', () => {
    const g = buildGeometry([pt(-3000, ranks20), pt(30, ranks20), pt(9000, ranks20)], view, 30_000)
    expect(g.runs.flatMap((r) => r.xs)).toHaveLength(1)
  })

  it('returns an empty geometry for no points', () => {
    const g = buildGeometry([], view, 30_000)
    expect(g.runs).toEqual([])
    expect(g.outages).toEqual([])
    expect(g.bandCount).toBe(0)
  })
})

describe('bandCountFor', () => {
  it('uses the longest rank list', () => {
    expect(bandCountFor([pt(0, [1, 2, 3]), pt(1, ranks20)])).toBe(10)
    expect(bandCountFor([])).toBe(0)
  })
})

describe('hitTest', () => {
  const pts = [pt(0, ranks20), pt(30, ranks20), pt(60, ranks20)]
  const xOf = (ms: number) => ((ms - t0) / 60_000) * 600
  it('finds the nearest point', () => {
    expect(hitTest(pts, xOf, 12)).toBe(0)
    expect(hitTest(pts, xOf, 290)).toBe(1)
    expect(hitTest(pts, xOf, 590)).toBe(2)
  })
  it('returns -1 for no points', () => {
    expect(hitTest([], xOf, 5)).toBe(-1)
  })
})

describe('computeStats', () => {
  it('summarizes median, extremes and weighted loss', () => {
    const s = computeStats([pt(0, [10, 20, 30], 0, 10), pt(30, [20, 30, 40], 0.5, 10), pt(60, [], 1, 10)])
    expect(s.current).toBe(30)
    expect(s.avg).toBeCloseTo(25)
    expect(s.min).toBe(10)
    expect(s.max).toBe(40)
    expect(s.loss).toBeCloseTo((0 + 5 + 10) / 30)
  })
  it('reports nulls for an empty series', () => {
    expect(computeStats([])).toEqual({ current: null, avg: null, min: null, max: null, loss: null })
  })
})

describe('toTable', () => {
  it('has a header and one row per point with readable cells', () => {
    const t = toTable([pt(0, [10, 20, 30], 0.1), pt(30, [], 1)], (iso) => `T:${iso.slice(11, 19)}`)
    expect(t.headers).toEqual(['Time', 'Median (ms)', 'Min (ms)', 'Max (ms)', 'Loss'])
    expect(t.rows).toHaveLength(2)
    expect(t.rows[0]).toEqual(['T:10:00:00', '20.00', '10.00', '30.00', '10%'])
    expect(t.rows[1]).toEqual(['T:10:00:30', '–', '–', '–', '100%'])
  })
})
