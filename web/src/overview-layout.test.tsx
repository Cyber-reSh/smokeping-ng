import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/preact'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { App } from './App'
import { OVERVIEW_COMPACT_BELOW_PX, OVERVIEW_VIEW_KEY } from './defaults'
import { FakeResizeObserver } from './test-api'

const targets = [
  { id: 1, parentId: 0, kind: 'folder', name: 'Internet', address: '' },
  { id: 10, parentId: 1, kind: 'host', name: 'Silent', address: '192.0.2.1' },
  { id: 11, parentId: 1, kind: 'host', name: 'Lossy', address: '192.0.2.2' },
  { id: 12, parentId: 1, kind: 'host', name: 'Nearly clean', address: '192.0.2.3' },
  { id: 13, parentId: 0, kind: 'host', name: 'Clean', address: '192.0.2.4' },
]
const ping = (id: number, targetId: number, status: Record<string, unknown>) => ({ id, targetId, kind: 'icmp', stepSeconds: 0, enabled: true, label: 'Ping', status })
const checks = [
  ping(20, 10, { state: 'down', loss: 100, rounds: 3 }),
  ping(21, 11, { state: 'degraded', loss: 15, medianMs: 40, rounds: 3 }),
  ping(22, 12, { state: 'ok', loss: 0.5, medianMs: 3, rounds: 3 }),
  ping(23, 13, { state: 'ok', loss: 0, medianMs: 1, rounds: 3 }),
]

/** Opens the page on a screen of the given width and returns the addresses the interface asked for. */
function open(path: string, width: number): string[] {
  const asked: string[] = []
  vi.stubGlobal('ResizeObserver', FakeResizeObserver)
  vi.stubGlobal('matchMedia', (query: string) => {
    const max = /max-width:\s*(\d+)px/.exec(query)
    return { matches: max ? width <= Number(max[1]) : false, addEventListener() {}, removeEventListener() {} }
  })
  vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
    const url = String(input)
    asked.push(url)
    const json = (body: unknown) => new Response(JSON.stringify(body), { status: 200 })
    if (/\/api\/v1\/status$/.test(url)) return json({ setupRequired: false, version: '1', language: 'en' })
    if (/\/api\/v1\/session$/.test(url)) return json({ user: { id: 1, name: 'admin', role: 'admin' } })
    if (/\/api\/v1\/targets$/.test(url)) return json({ targets, checks })
    if (/\/api\/v1\/settings$/.test(url)) return json({ settings: [], problems: [] })
    if (/\/api\/v1\/health$/.test(url)) return json({ health: { problems: [] } })
    if (/\/api\/v1\/alerts/.test(url)) return json({ active: [], events: [] })
    if (/\/api\/v1\/series\?/.test(url)) {
      const ids = new URL(url, 'http://x').searchParams.get('checks')!.split(',').map(Number)
      return json({ from: '', to: '', series: ids.map((checkId) => ({ checkId, targetId: 0, bucketSeconds: 0, points: [] })) })
    }
    return json({})
  })
  history.pushState(null, '', path)
  render(<App />)
  return asked
}
const seriesAsked = (asked: string[]) => asked.filter((u) => /\/api\/v1\/series\?/.test(u)).flatMap((u) => new URL(u, 'http://x').searchParams.get('checks')!.split(',').map(Number)).sort()
const rowsOf = (list: HTMLElement) => within(list).getAllByRole('listitem')

beforeEach(() => localStorage.clear())
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  history.pushState(null, '', '/')
})

describe('colours on the start page', () => {
  it('writes a small loss of a host that answers without a state colour', async () => {
    open('/', 1440)
    const loss = await screen.findByText('0.5 % loss')
    expect(loss.className).toContain('text-muted-foreground')
    expect(loss.className).not.toContain('text-warn')
    // A degraded host keeps its colour.
    expect(screen.getByText('15 % loss').className).toContain('text-warn')
  })
})

describe('the line under the name of a folder', () => {
  it('colours every count by its own state', async () => {
    open('/targets/1', 1440)
    const down = await screen.findByText('1 down')
    expect(down.className).toContain('text-bad')
    expect(screen.getByText('1 degraded').className).toContain('text-warn')
  })
})

describe('hosts that answer on the start page', () => {
  it('are cards with a graph on a wide screen', async () => {
    const asked = open('/', 1440)
    const list = await screen.findByRole('list', { name: 'Answer cleanly' })
    expect(rowsOf(list).map((r) => r.dataset.view)).toEqual(['graph', 'graph'])
    await waitFor(() => expect(seriesAsked(asked)).toEqual([20, 21, 22, 23]))
    expect(screen.getByRole('button', { name: 'Graphs' }).getAttribute('aria-pressed')).toBe('true')
  })

  it('are short rows without a graph on a narrow screen, while problems keep their graph', async () => {
    const asked = open('/', OVERVIEW_COMPACT_BELOW_PX - 1)
    const list = await screen.findByRole('list', { name: 'Answer cleanly' })
    expect(rowsOf(list).map((r) => r.dataset.view)).toEqual(['compact', 'compact'])
    expect(list.textContent).toContain('Nearly clean')
    expect(list.textContent).toContain('3 ms')
    expect(rowsOf(screen.getByRole('list', { name: 'Problems now' })).map((r) => r.dataset.view)).toEqual(['graph', 'graph'])
    await waitFor(() => expect(seriesAsked(asked)).toEqual([20, 21]))
  })

  it('follow the chosen view and remember it', async () => {
    open('/', OVERVIEW_COMPACT_BELOW_PX - 1)
    await screen.findByRole('list', { name: 'Answer cleanly' })
    fireEvent.click(within(screen.getByRole('group', { name: 'View of the hosts without a problem' })).getByRole('button', { name: 'Graphs' }))
    expect(rowsOf(screen.getByRole('list', { name: 'Answer cleanly' })).map((r) => r.dataset.view)).toEqual(['graph', 'graph'])
    expect(localStorage.getItem(OVERVIEW_VIEW_KEY)).toBe('graphs')
    cleanup()
    open('/', OVERVIEW_COMPACT_BELOW_PX - 1)
    const list = await screen.findByRole('list', { name: 'Answer cleanly' })
    expect(rowsOf(list).map((r) => r.dataset.view)).toEqual(['graph', 'graph'])
  })
})
