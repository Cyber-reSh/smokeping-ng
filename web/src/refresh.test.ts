import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { refreshEvery } from './refresh'

let hidden = false
beforeEach(() => {
  vi.useFakeTimers()
  hidden = false
  Object.defineProperty(document, 'hidden', { configurable: true, get: () => hidden })
})
afterEach(() => vi.useRealTimers())

const turn = (value: boolean) => {
  hidden = value
  document.dispatchEvent(new Event('visibilitychange'))
}

test('a visible page refreshes at every interval', () => {
  const run = vi.fn()
  const stop = refreshEvery(30, run)
  vi.advanceTimersByTime(90_000)
  expect(run).toHaveBeenCalledTimes(3)
  stop()
  vi.advanceTimersByTime(90_000)
  expect(run).toHaveBeenCalledTimes(3)
})

test('a hidden page rests and catches up once when it is shown again', () => {
  const run = vi.fn()
  const stop = refreshEvery(30, run)
  turn(true)
  vi.advanceTimersByTime(300_000)
  expect(run).not.toHaveBeenCalled()
  turn(false)
  expect(run).toHaveBeenCalledTimes(1)
  stop()
  turn(true)
  vi.advanceTimersByTime(60_000)
  turn(false)
  expect(run).toHaveBeenCalledTimes(1)
})

test('a short look at another tab asks for nothing extra', () => {
  const run = vi.fn()
  const stop = refreshEvery(30, run)
  turn(true)
  vi.advanceTimersByTime(5_000)
  turn(false)
  expect(run).not.toHaveBeenCalled()
  stop()
})

test('0 seconds switch refreshing off', () => {
  const run = vi.fn()
  refreshEvery(0, run)
  vi.advanceTimersByTime(90_000)
  expect(run).not.toHaveBeenCalled()
})
