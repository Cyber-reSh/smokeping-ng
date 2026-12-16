import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/preact'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { App } from './App'

// jsdom has neither ResizeObserver nor matchMedia nor a canvas; the graph needs the first two to mount.
class FakeResizeObserver { observe() {} disconnect() {} unobserve() {} }

beforeEach(() => {
  vi.stubGlobal('ResizeObserver', FakeResizeObserver)
  vi.stubGlobal('matchMedia', () => ({ matches: false, addEventListener() {}, removeEventListener() {} }))
  history.pushState(null, '', '/targets/2')
})
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  history.pushState(null, '', '/')
})

/** Waits until the page has loaded its data, so that effects of the first render cannot overtake a click. */
const ready = () => screen.findByText(/ICMP echo pings every 30 s/)
const targets = [{ id: 2, parentId: 0, kind: 'host', name: 'router', address: '192.0.2.1' }]
const checks = [{ id: 7, targetId: 2, kind: 'icmp', stepSeconds: 0, enabled: true }]
const point = (sec: number, median: number | null, loss: number) => ({ at: new Date(Date.UTC(2026, 11, 14, 10, 0, sec)).toISOString(), sent: 20, loss, median, ranks: median === null ? null : [median - 1, median, median + 1] })

function serve() {
  const urls: string[] = []
  vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
    const url = String(input)
    urls.push(url)
    const map: Array<[RegExp, unknown]> = [
      [/\/api\/v1\/status$/, { setupRequired: false, version: '1', language: 'en' }],
      [/\/api\/v1\/session$/, { user: { id: 1, name: 'admin', role: 'admin' } }],
      [/\/api\/v1\/targets$/, { targets, checks }],
      [/\/api\/v1\/settings$/, { settings: [], problems: [] }],
      [/\/api\/v1\/health$/, { health: { checks: 1, maxParallel: 100, late: 0, skipping: 0, utilization: 0.1, problems: [] } }],
      [/\/api\/v1\/alerts/, { active: [], events: [] }],
      [/\/targets\/2\/traces/, { traces: [] }],
      [/\/api\/v1\/paths$/, { paths: [], groups: [] }],
      [/\/series\?/, { targetId: 2, checkId: 7, bucketSeconds: 0, from: '', to: '', lastError: '', probe: { kind: 'icmp', count: 20, stepSeconds: 30 }, points: [point(0, 10, 0), point(30, 30, 0.1), point(60, 20, 0)] }],
    ]
    const hit = map.find(([re]) => re.test(url))
    if (!hit) throw new TypeError(`unexpected request ${url}`)
    return new Response(JSON.stringify(hit[1]), { status: 200 })
  })
  return urls
}
const seriesCalls = (urls: string[]) => urls.filter((u) => u.includes('/series?'))
const rangeOf = (url: string) => {
  const q = new URL(url, 'http://x').searchParams
  return Date.parse(q.get('to') as string) - Date.parse(q.get('from') as string)
}

describe('graph legend', () => {
  it('shows the numbers, the loss colors and what the probe measures like the original legend', async () => {
    serve()
    render(<App />)
    await ready()
    expect(await screen.findByText('Median round trip time')).toBeTruthy()
    expect(screen.getByText('Packet loss', { selector: 'dt' })).toBeTruthy()
    expect(screen.getAllByText('20.0 ms')).toHaveLength(2) // the average of the medians and the latest median
    expect(screen.getByText('standard deviation')).toBeTruthy()
    expect(screen.getByText('no loss')).toBeTruthy()
    expect(screen.getByText(/20 ICMP echo pings every 30 s/)).toBeTruthy()
    expect(screen.getByRole('heading', { name: 'Last 3 hours' })).toBeTruthy()
  })
})

describe('the tabs of a host', () => {
  it('opens the tab named in the address and writes the chosen tab into it', async () => {
    serve()
    history.pushState(null, '', '/targets/2?tab=checks')
    render(<App />)
    const tabs = await screen.findByRole('tablist', { name: 'Sections of router' })
    expect(within(tabs).getByRole('tab', { name: /Checks/ }).getAttribute('aria-selected')).toBe('true')
    expect(await screen.findByRole('region', { name: 'Checks' })).toBeTruthy()
    expect(screen.queryByRole('img', { name: /Round trip time/ })).toBeNull()
    fireEvent.click(within(tabs).getByRole('tab', { name: 'Graph' }))
    await waitFor(() => expect(location.search).toBe(''))
    expect(await screen.findByRole('img', { name: /Round trip time/ })).toBeTruthy()
    fireEvent.click(within(tabs).getByRole('tab', { name: 'Traces' }))
    await waitFor(() => expect(location.search).toBe('?tab=traces'))
  })

  it('opens the traces for a link to one trace', async () => {
    serve()
    history.pushState(null, '', '/targets/2?trace=10')
    render(<App />)
    expect((await screen.findByRole('tab', { name: 'Traces' })).getAttribute('aria-selected')).toBe('true')
  })

  it('keeps the range of the graph when it changes the tab', async () => {
    serve()
    history.pushState(null, '', '/targets/2?range=30h')
    render(<App />)
    fireEvent.click(await screen.findByRole('tab', { name: /Checks/ }))
    await waitFor(() => expect(location.search).toBe('?range=30h&tab=checks'))
  })

  it('shows the graph of a check picked on the checks tab', async () => {
    serve()
    history.pushState(null, '', '/targets/2?tab=checks')
    render(<App />)
    fireEvent.click(await screen.findByRole('button', { name: /Show the graph of/ }))
    await waitFor(() => expect(location.search).toBe('?check=7'))
    expect(await screen.findByRole('img', { name: /Round trip time/ })).toBeTruthy()
  })
})

describe('graph tools write into the address', () => {
  it('opens a preset, keeps it in the link and loads that range', async () => {
    const urls = serve()
    render(<App />)
    await ready()
    fireEvent.click(await screen.findByRole('button', { name: '30 hours' }))
    await waitFor(() => expect(location.search).toBe('?range=30h'))
    expect(screen.getByRole('heading', { name: 'Last 30 hours' })).toBeTruthy()
    await waitFor(() => expect(Math.round(rangeOf(seriesCalls(urls).at(-1) as string) / 3600e3)).toBe(30))
  })

  it('reads the range, scale and smoke switch from a link', async () => {
    history.pushState(null, '', '/targets/2?from=2026-12-14T10:00:00.000Z&to=2026-12-14T11:00:00.000Z&scale=log&smoke=off')
    const urls = serve()
    render(<App />)
    await waitFor(() => expect(seriesCalls(urls).length).toBeGreaterThan(0))
    const call = new URL(seriesCalls(urls)[0] as string, 'http://x').searchParams
    expect(call.get('from')).toBe('2026-12-14T10:00:00.000Z')
    expect(call.get('to')).toBe('2026-12-14T11:00:00.000Z')
    expect((await screen.findByRole('switch', { name: 'Logarithmic scale' })).getAttribute('aria-checked')).toBe('true')
    expect(screen.getByRole('switch', { name: 'Smoke' }).getAttribute('aria-checked')).toBe('false')
    expect(screen.getByRole('button', { name: 'Back to live' })).toBeTruthy()
  })

  it('switches the scale and the smoke, and leaves the defaults out of the link', async () => {
    serve()
    render(<App />)
    await ready()
    fireEvent.click(await screen.findByRole('switch', { name: 'Logarithmic scale' }))
    await waitFor(() => expect(location.search).toBe('?scale=log'))
    fireEvent.click(screen.getByRole('switch', { name: 'Smoke' }))
    await waitFor(() => expect(location.search).toBe('?scale=log&smoke=off'))
    fireEvent.click(screen.getByRole('switch', { name: 'Logarithmic scale' }))
    fireEvent.click(screen.getByRole('switch', { name: 'Smoke' }))
    await waitFor(() => expect(location.search).toBe(''))
  })

  it('zooms in and out around the middle and moves back and forth', async () => {
    const urls = serve()
    render(<App />)
    await ready()
    fireEvent.click(await screen.findByRole('button', { name: 'Zoom in' }))
    await waitFor(() => expect(location.search).toContain('from='))
    await waitFor(() => expect(Math.round(rangeOf(seriesCalls(urls).at(-1) as string) / 60e3)).toBe(90)) // 3 hours halved
    const first = new URLSearchParams(location.search)
    fireEvent.click(screen.getByRole('button', { name: 'Earlier' }))
    await waitFor(() => expect(new URLSearchParams(location.search).get('to')).not.toBe(first.get('to')))
    const earlier = new URLSearchParams(location.search)
    expect(Date.parse(earlier.get('to') as string) - Date.parse(earlier.get('from') as string)).toBe(Date.parse(first.get('to') as string) - Date.parse(first.get('from') as string))
    fireEvent.click(screen.getByRole('button', { name: 'Later' }))
    await waitFor(() => expect(new URLSearchParams(location.search).get('to')).toBe(first.get('to')))
    fireEvent.click(screen.getByRole('button', { name: 'Back to live' }))
    await waitFor(() => expect(location.search).toBe(''))
  })

  it('moves with the arrow keys when the graph has the focus', async () => {
    serve()
    render(<App />)
    await ready()
    const graph = await screen.findByRole('img', { name: /Round trip time/ })
    fireEvent.keyDown(graph, { key: '+' })
    await waitFor(() => expect(location.search).toContain('from='))
    const before = new URLSearchParams(location.search).get('from')
    fireEvent.keyDown(graph, { key: 'ArrowLeft' })
    await waitFor(() => expect(new URLSearchParams(location.search).get('from')).not.toBe(before))
    fireEvent.keyDown(graph, { key: '0' })
    await waitFor(() => expect(location.search).toBe(''))
  })

  it('shows a custom range from two times and explains a wrong one', async () => {
    serve()
    render(<App />)
    await ready()
    fireEvent.click(await screen.findByRole('button', { name: 'Custom range' }))
    const form = await screen.findByRole('form', { name: 'Custom range' })
    const set = (name: string, value: string) => fireEvent.input(form.querySelector(`[name=${name}]`) as HTMLInputElement, { target: { value } })
    ;(form.querySelector('[name=from]') as HTMLInputElement).value = '2026-12-14T12:00'
    ;(form.querySelector('[name=to]') as HTMLInputElement).value = '2026-12-14T11:00'
    set('from', '2026-12-14T12:00')
    set('to', '2026-12-14T11:00')
    fireEvent.submit(form)
    expect(await screen.findByText(/start must lie before the end/)).toBeTruthy()
    ;(form.querySelector('[name=from]') as HTMLInputElement).value = '2020-01-01T00:00'
    ;(form.querySelector('[name=to]') as HTMLInputElement).value = '2026-12-14T11:00'
    fireEvent.submit(form)
    expect(await screen.findByText(/longest range is 360 days/)).toBeTruthy()
    ;(form.querySelector('[name=from]') as HTMLInputElement).value = '2026-12-14T10:00'
    ;(form.querySelector('[name=to]') as HTMLInputElement).value = '2026-12-14T11:00'
    fireEvent.submit(form)
    await waitFor(() => expect(location.search).toMatch(/^\?from=.*&to=/))
    expect(within(document.body).queryByRole('form', { name: 'Custom range' })).toBeNull()
  })

  it('copies the link that opens exactly this view', async () => {
    serve()
    const write = vi.fn().mockResolvedValue(undefined)
    vi.stubGlobal('navigator', { ...navigator, clipboard: { writeText: write } })
    history.pushState(null, '', '/targets/2?range=30h')
    render(<App />)
    await ready()
    fireEvent.click(await screen.findByRole('button', { name: 'Copy link' }))
    await waitFor(() => expect(write).toHaveBeenCalledWith(expect.stringContaining('/targets/2?range=30h')))
    expect(await screen.findByText(/link to this graph is copied/)).toBeTruthy()
  })
})
