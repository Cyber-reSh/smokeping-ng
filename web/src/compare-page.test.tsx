import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/preact'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { App } from './App'

class FakeResizeObserver { observe() {} disconnect() {} unobserve() {} }

beforeEach(() => {
  vi.stubGlobal('ResizeObserver', FakeResizeObserver)
  vi.stubGlobal('matchMedia', () => ({ matches: false, addEventListener() {}, removeEventListener() {} }))
})
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  history.pushState(null, '', '/')
})

const targets = [
  { id: 1, parentId: 0, kind: 'folder', name: 'Offices', address: '' },
  { id: 2, parentId: 1, kind: 'host', name: 'router', address: '192.0.2.1' },
  { id: 3, parentId: 1, kind: 'host', name: 'switch', address: '192.0.2.2' },
  { id: 4, parentId: 0, kind: 'host', name: 'cloud', address: '192.0.2.3' },
]
const checks = [2, 3, 4].map((id) => ({ id: id * 10, targetId: id, kind: 'icmp', stepSeconds: 0, enabled: true }))
const point = (sec: number, median: number | null, loss = 0) => ({ at: new Date(Date.UTC(2026, 11, 14, 10, 0, sec)).toISOString(), sent: 20, loss, median, ranks: median === null ? null : [median - 1, median, median + 1] })

/** Answers the API; `failing` lists host ids whose series request fails. */
function serve(failing: number[] = []) {
  const urls: string[] = []
  vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
    const url = String(input)
    urls.push(url)
    const series = /\/targets\/(\d+)\/series\?/.exec(url)
    if (series) {
      const id = Number(series[1])
      if (failing.includes(id)) return new Response(JSON.stringify({ error: { code: 'unavailable', message: 'The measurements are not available.', hint: 'Try again later.' } }), { status: 503 })
      return new Response(JSON.stringify({ targetId: id, bucketSeconds: 0, points: [point(0, id * 10), point(30, id * 10 + 5, 0.1)], probe: { kind: 'icmp', count: 20, stepSeconds: 30 } }), { status: 200 })
    }
    const map: Array<[RegExp, unknown]> = [
      [/\/api\/v1\/status$/, { setupRequired: false, version: '1', language: 'en' }],
      [/\/api\/v1\/session$/, { user: { id: 1, name: 'admin', role: 'admin' } }],
      [/\/api\/v1\/targets$/, { targets, checks }],
      [/\/api\/v1\/settings$/, { settings: [], problems: [] }],
      [/\/api\/v1\/health$/, { health: { checks: 3, maxParallel: 100, late: 0, skipping: 0, utilization: 0.1, problems: [] } }],
      [/\/api\/v1\/alerts/, { active: [], events: [] }],
    ]
    const hit = map.find(([re]) => re.test(url))
    if (!hit) throw new TypeError(`unexpected request ${url}`)
    return new Response(JSON.stringify(hit[1]), { status: 200 })
  })
  return urls
}
const seriesIds = (urls: string[]) => [...new Set(urls.map((u) => /\/targets\/(\d+)\/series/.exec(u)?.[1]).filter(Boolean).map(Number))].sort()
const open = (path: string) => history.pushState(null, '', path)

describe('compare page', () => {
  it('asks to pick hosts when the link names none, and keeps the picker open', async () => {
    serve()
    open('/compare')
    render(<App />)
    expect(await screen.findByText('Pick the hosts to compare')).toBeTruthy()
    expect(await screen.findByRole('checkbox', { name: 'Offices / router' })).toBeTruthy()
  })

  it('keeps the list of hosts open while hosts are ticked one after another', async () => {
    serve()
    open('/compare')
    render(<App />)
    fireEvent.click(await screen.findByRole('checkbox', { name: 'Offices / router' }))
    await waitFor(() => expect(location.search).toContain('hosts=2'))
    expect((document.querySelector('details.compare-picker') as HTMLDetailsElement).open).toBe(true)
  })

  it('shows the hosts of the link in their colors with numbers per host', async () => {
    const urls = serve()
    open('/compare?hosts=2,4')
    render(<App />)
    const table = await screen.findByRole('table', { name: 'Hosts in this comparison' })
    await waitFor(() => expect(seriesIds(urls)).toEqual([2, 4]))
    expect(within(table).getByRole('link', { name: 'router' })).toBeTruthy()
    expect(within(table).getByRole('link', { name: 'cloud' })).toBeTruthy()
    expect(within(table).queryByRole('link', { name: 'switch' })).toBeNull()
    await waitFor(() => expect(within(table).getByText('22.5 ms')).toBeTruthy()) // average of the medians 20 and 25 of host 2
  })

  it('adds and removes hosts through the address', async () => {
    serve()
    open('/compare?hosts=2')
    render(<App />)
    fireEvent.click(await screen.findByText('Choose hosts'))
    fireEvent.click(await screen.findByRole('checkbox', { name: 'cloud' }))
    await waitFor(() => expect(location.search).toBe('?hosts=2,4'))
    fireEvent.click(await screen.findByRole('button', { name: 'Remove router from the comparison' }))
    await waitFor(() => expect(location.search).toBe('?hosts=4'))
  })

  it('keeps the hosts when the range changes', async () => {
    serve()
    open('/compare?hosts=2,3')
    render(<App />)
    fireEvent.click(await screen.findByRole('button', { name: '30 hours' }))
    await waitFor(() => expect(location.search).toBe('?hosts=2,3&range=30h'))
    fireEvent.click(screen.getByRole('switch', { name: 'Logarithmic scale' }))
    await waitFor(() => expect(location.search).toBe('?hosts=2,3&range=30h&scale=log'))
  })

  it('switches a host off in the graph without dropping it from the link', async () => {
    serve()
    open('/compare?hosts=2,3')
    render(<App />)
    const box = await screen.findByRole('checkbox', { name: 'Show router in the graph' })
    fireEvent.click(box)
    await waitFor(() => expect((screen.getByRole('checkbox', { name: 'Show router in the graph' }) as HTMLInputElement).checked).toBe(false))
    expect(location.search).toBe('?hosts=2,3')
  })

  it('names the host whose measurements could not be loaded and still shows the others', async () => {
    serve([3])
    open('/compare?hosts=2,3')
    render(<App />)
    expect(await screen.findByText(/The measurements of switch could not be loaded: The measurements are not available\. Try again later\./)).toBeTruthy()
    expect(screen.getByRole('link', { name: 'router' })).toBeTruthy()
  })

  it('leaves out hosts that do not exist and says so', async () => {
    const urls = serve()
    open('/compare?hosts=2,99,abc,2')
    render(<App />)
    expect(await screen.findByText(/1 host\(s\) of this link do not exist any more/)).toBeTruthy()
    await waitFor(() => expect(seriesIds(urls)).toEqual([2]))
  })

  it('stops at the maximum number of hosts', async () => {
    serve()
    open('/compare?hosts=2,3,4')
    render(<App />)
    fireEvent.click(await screen.findByText('Choose hosts'))
    expect(await screen.findByText('(3 of 8)')).toBeTruthy()
  })
})

describe('ways into the comparison', () => {
  it('starts from a host page with that host', async () => {
    serve()
    open('/targets/2')
    render(<App />)
    const link = await screen.findByRole('link', { name: 'Compare with other hosts' })
    expect(link.getAttribute('href')).toBe('/compare?hosts=2')
  })

  it('starts from a folder with all hosts inside', async () => {
    serve()
    open('/targets/1')
    render(<App />)
    const link = await screen.findByRole('link', { name: 'Compare the hosts in this folder' })
    expect(link.getAttribute('href')).toBe('/compare?hosts=2,3')
  })

  it('has a link in the top bar', async () => {
    serve()
    open('/')
    render(<App />)
    fireEvent.click(await screen.findByRole('link', { name: 'Compare' }))
    await waitFor(() => expect(location.pathname).toBe('/compare'))
  })
})
