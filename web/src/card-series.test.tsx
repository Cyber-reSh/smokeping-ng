import { act, cleanup, render, waitFor } from '@testing-library/preact'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { HostTiles } from './components/Overview'
import { CARD_SERIES_PER_REQUEST } from './defaults'
import { AppContext, type AppState } from './state'
import { FakeResizeObserver } from './test-api'

const host = (id: number) => ({ id, parentId: 0, kind: 'host', name: `Host ${id}`, address: `192.0.2.${id}` })
const ping = (id: number, targetId: number) => ({ id, targetId, kind: 'icmp', stepSeconds: 0, enabled: true, label: 'Ping', status: { state: 'ok', loss: 0, medianMs: 9, rounds: 3 } })

/** Answers the request for several series and remembers which checks each request named. */
function serve(): number[][] {
  const asked: number[][] = []
  vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
    const url = new URL(String(input), 'http://x')
    if (url.pathname !== '/api/v1/series') throw new TypeError(`unexpected request ${url.pathname}`)
    const ids = url.searchParams.get('checks')!.split(',').map(Number)
    asked.push(ids)
    const at = new Date(Date.now() - 60e3).toISOString()
    return new Response(JSON.stringify({
      from: url.searchParams.get('from'), to: url.searchParams.get('to'),
      series: ids.map((id) => ({ checkId: id, targetId: id - 100, bucketSeconds: 0, points: [{ at, median: 5, loss: 0, ranks: [4, 5, 6] }] })),
    }), { status: 200 })
  })
  return asked
}

/** An IntersectionObserver a test moves elements in and out of the screen with. */
class FakeScreen {
  static all: FakeScreen[] = []
  private seen = new Set<Element>()
  constructor(private report: (entries: Array<{ target: Element; isIntersecting: boolean }>) => void) { FakeScreen.all.push(this) }
  observe(el: Element) { this.seen.add(el) }
  disconnect() { this.seen.clear() }
  /** Tells the page that the element came onto the screen or left it. */
  show(el: Element, on: boolean) { if (this.seen.has(el)) this.report([{ target: el, isIntersecting: on }]) }
  static move(el: Element, on: boolean) { for (const o of FakeScreen.all) o.show(el, on) }
}

function tiles(hosts: ReturnType<typeof host>[], checks: unknown[]) {
  const app = { targets: hosts, checks, alarms: [], lossSteps: [[0, '#2fbf4a']], stepSeconds: 30, overviewHours: 3 } as unknown as AppState
  return <AppContext.Provider value={app}><HostTiles hosts={hosts as never} label="Hosts" hours={3} /></AppContext.Provider>
}
const card = (name: string) => [...document.querySelectorAll('li')].find((li) => li.textContent?.includes(name))!

beforeEach(() => {
  vi.stubGlobal('ResizeObserver', FakeResizeObserver)
  vi.stubGlobal('matchMedia', () => ({ matches: false, addEventListener() {}, removeEventListener() {} }))
  FakeScreen.all = []
})
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

describe('the small graphs of the cards', () => {
  it('come in one request for all cards on the screen', async () => {
    const asked = serve()
    const hosts = [host(1), host(2), host(3)]
    render(tiles(hosts, hosts.map((h) => ping(100 + h.id, h.id))))
    await waitFor(() => expect(asked).toHaveLength(1))
    expect(asked[0]!.slice().sort()).toEqual([101, 102, 103])
    // Nothing follows on its own.
    await new Promise((r) => setTimeout(r, 60))
    expect(asked).toHaveLength(1)
  })

  it('are split when more cards ask than one request may name', async () => {
    const asked = serve()
    const hosts = Array.from({ length: CARD_SERIES_PER_REQUEST + 3 }, (_, i) => host(i + 1))
    render(tiles(hosts, hosts.map((h) => ping(100 + h.id, h.id))))
    await waitFor(() => expect(asked).toHaveLength(2))
    expect(asked.map((a) => a.length).sort((a, b) => b - a)).toEqual([CARD_SERIES_PER_REQUEST, 3])
    expect(new Set(asked.flat()).size).toBe(hosts.length)
  })

  it('load only for the cards near the screen, and a refresh of the list reloads only those', async () => {
    vi.stubGlobal('IntersectionObserver', FakeScreen)
    const asked = serve()
    const hosts = [host(1), host(2), host(3)]
    const checks = () => hosts.map((h) => ping(100 + h.id, h.id))
    const view = render(tiles(hosts, checks()))
    await new Promise((r) => setTimeout(r, 60))
    expect(asked).toHaveLength(0)

    act(() => { FakeScreen.move(card('Host 1'), true); FakeScreen.move(card('Host 2'), true) })
    await waitFor(() => expect(asked).toHaveLength(1))
    expect(asked[0]!.slice().sort()).toEqual([101, 102])

    // Host 2 leaves the screen; the list of checks is reloaded.
    act(() => FakeScreen.move(card('Host 2'), false))
    view.rerender(tiles(hosts, checks()))
    await waitFor(() => expect(asked).toHaveLength(2))
    expect(asked[1]).toEqual([101])

    // Host 2 comes back: its graph is older than the list and is loaded again. Host 1 is up to date.
    act(() => FakeScreen.move(card('Host 2'), true))
    await waitFor(() => expect(asked).toHaveLength(3))
    expect(asked[2]).toEqual([102])

    // Leaving and coming back without a new list loads nothing.
    act(() => FakeScreen.move(card('Host 2'), false))
    act(() => FakeScreen.move(card('Host 2'), true))
    await new Promise((r) => setTimeout(r, 60))
    expect(asked).toHaveLength(3)
  })

  it('keep the graph a card already shows when a later request fails', async () => {
    const asked = serve()
    const hosts = [host(1)]
    const view = render(tiles(hosts, [ping(101, 1)]))
    await waitFor(() => expect(asked).toHaveLength(1))
    await waitFor(() => expect(document.querySelector('li')!.textContent).not.toContain('No measurements yet.'))
    vi.spyOn(globalThis, 'fetch').mockRejectedValue(new TypeError('network'))
    view.rerender(tiles(hosts, [ping(101, 1)]))
    await new Promise((r) => setTimeout(r, 60))
    expect(document.querySelector('li')!.textContent).not.toContain('No measurements yet.')
  })
})
