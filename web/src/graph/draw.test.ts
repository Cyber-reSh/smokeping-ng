import { describe, expect, it } from 'vitest'
import { formatTick, formatValue, timeTicks } from './draw'

describe('timeTicks', () => {
  it('returns round clock times inside the range', () => {
    const from = new Date(2026, 11, 13, 10, 7).getTime()
    const to = from + 3 * 3600e3
    const ticks = timeTicks(from, to)
    expect(ticks.length).toBeGreaterThanOrEqual(4)
    expect(ticks.length).toBeLessThanOrEqual(12)
    for (const t of ticks) {
      expect(t).toBeGreaterThanOrEqual(from)
      expect(t).toBeLessThanOrEqual(to)
      expect(new Date(t).getMinutes() % 15).toBe(0)
    }
  })
  it('is empty for an empty range', () => {
    expect(timeTicks(5, 5)).toEqual([])
  })
  it('uses days for a long range', () => {
    const from = new Date(2026, 0, 1).getTime()
    const ticks = timeTicks(from, from + 360 * 86400e3)
    for (const t of ticks) expect(new Date(t).getHours()).toBe(0)
  })
})

describe('formatTick', () => {
  it('shows the time for short ranges and the date for long ones', () => {
    const t = new Date(2026, 11, 13, 9, 5).getTime()
    expect(formatTick(t, 3 * 3600e3)).toBe('09:05')
    expect(formatTick(t, 10 * 86400e3)).toBe('13.12 09:00')
    expect(formatTick(t, 360 * 86400e3)).toBe('13.12.')
  })
})

describe('formatValue', () => {
  it('shows whole numbers from 10 up and keeps the decimals below', () => {
    expect(formatValue(1000)).toBe('1000')
    expect(formatValue(12.6)).toBe('13')
    expect(formatValue(0.5)).toBe('0.5')
    expect(formatValue(2)).toBe('2')
    expect(formatValue(0.1)).toBe('0.1')
  })
})
