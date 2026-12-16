import { describe, expect, it } from 'vitest'
import type { Check, Target } from './api'
import { countBelow, describeRow, hostLabel, rowsOf, summarize, worst } from './status'

const check = (o: Partial<Check>): Check => ({ id: 1, targetId: 2, kind: 'icmp', stepSeconds: 0, enabled: true, label: 'Ping', ...o })

describe('the state of a host', () => {
  it('is the worst state of its active rows', () => {
    const checks = [
      check({ id: 1, status: { state: 'ok', loss: 0, medianMs: 12, rounds: 3 } }),
      check({ id: 2, kind: 'tcp', status: { state: 'down', loss: 100, rounds: 3 } }),
      check({ id: 3, kind: 'http', enabled: false, status: { state: 'off', rounds: 0 } }),
    ]
    expect(summarize(checks, 2).state).toBe('down')
    expect(summarize(checks, 2).main?.check.id).toBe(1)
  })
  it('counts a path that is down even when the server answers', () => {
    const c = check({ paths: [
      { pathId: 1, name: 'Server', checkId: 1, enabled: true, status: { state: 'ok', loss: 0, medianMs: 3, rounds: 3 } },
      { pathId: 2, name: 'Office', checkId: 11, enabled: true, status: { state: 'degraded', loss: 20, medianMs: 9, rounds: 3 } },
    ] })
    expect(rowsOf(c)).toHaveLength(2)
    expect(summarize([c], 2).state).toBe('degraded')
  })
  it('tells a check that cannot run from one without measurements', () => {
    expect(summarize([check({ lastError: 'no permission', status: { state: 'nodata', rounds: 0 } })], 2).state).toBe('error')
    expect(summarize([check({ status: { state: 'nodata', rounds: 0 } })], 2).state).toBe('nodata')
  })
  it('falls back to the error of an older server without states', () => {
    expect(summarize([check({ lastError: 'broken' })], 2).state).toBe('error')
    expect(summarize([check({})], 2).state).toBe('ok')
  })
  it('is off when every check is switched off, and no data without checks', () => {
    expect(summarize([check({ enabled: false })], 2).state).toBe('off')
    expect(summarize([], 2).state).toBe('nodata')
  })
  it('orders down above degraded above no data', () => {
    expect(worst(['ok', 'nodata', 'degraded'])).toBe('degraded')
    expect(worst(['off', 'down', 'error'])).toBe('down')
  })
})

describe('the words of a state', () => {
  it('names loss and median', () => {
    const c = check({ status: { state: 'degraded', loss: 12.5, medianMs: 34, rounds: 3 } })
    expect(describeRow('degraded', rowsOf(c)[0]!, 30)).toBe('Degraded: median 34 ms, 12.5 % loss')
    expect(hostLabel(summarize([c], 2), 30)).toBe('Degraded: median 34 ms, 12.5 % loss')
  })
  it('says when the first round arrives and since when nothing came', () => {
    const fresh = check({ status: { state: 'nodata', rounds: 0 } })
    expect(describeRow('nodata', rowsOf(fresh)[0]!, 60)).toBe('No measurements yet. The first round arrives within 60 s.')
    const stale = check({ status: { state: 'nodata', rounds: 0, at: '2026-12-16T10:00:00Z' } })
    expect(describeRow('nodata', rowsOf(stale)[0]!, 60)).toMatch(/^No new measurements since /)
  })
  it('says down without a median when nothing answered', () => {
    const c = check({ status: { state: 'down', loss: 100, rounds: 3 } })
    expect(describeRow('down', rowsOf(c)[0]!, 30)).toBe('Down: no answers')
  })
})

describe('counting the hosts below a folder', () => {
  it('walks into subfolders', () => {
    const targets: Target[] = [
      { id: 1, parentId: 0, kind: 'folder', name: 'A', address: '' },
      { id: 2, parentId: 1, kind: 'host', name: 'h1', address: '192.0.2.1' },
      { id: 3, parentId: 1, kind: 'folder', name: 'B', address: '' },
      { id: 4, parentId: 3, kind: 'host', name: 'h2', address: '192.0.2.2' },
    ]
    const checks = [
      check({ id: 1, targetId: 2, status: { state: 'ok', loss: 0, medianMs: 1, rounds: 3 } }),
      check({ id: 2, targetId: 4, status: { state: 'down', loss: 100, rounds: 3 } }),
    ]
    const counts = countBelow(targets, checks, 1)
    expect(counts.ok).toBe(1)
    expect(counts.down).toBe(1)
  })
})
