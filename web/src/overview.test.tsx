import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/preact'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { App } from './App'
import { FakeResizeObserver, pick } from './test-api'

// A small network: two folders, hosts that answer, lose packets, stay silent or have no rounds yet.
const targets = [
  { id: 1, parentId: 0, kind: 'folder', name: 'Internet', address: '' },
  { id: 2, parentId: 0, kind: 'folder', name: 'Office', address: '' },
  { id: 10, parentId: 1, kind: 'host', name: 'Quiet net', address: '192.0.2.1' },
  { id: 11, parentId: 1, kind: 'host', name: 'Lossy', address: '192.0.2.2' },
  { id: 12, parentId: 1, kind: 'host', name: 'Fine', address: '192.0.2.3' },
  { id: 13, parentId: 2, kind: 'host', name: 'New', address: '192.0.2.4' },
]
const ping = (id: number, targetId: number, status: Record<string, unknown>) => ({ id, targetId, kind: 'icmp', stepSeconds: 0, enabled: true, label: 'Ping', status })
const healthy = [
  ping(20, 10, { state: 'ok', loss: 0, medianMs: 9, rounds: 3 }),
  ping(21, 11, { state: 'ok', loss: 0, medianMs: 14, rounds: 3 }),
  ping(22, 12, { state: 'ok', loss: 0, medianMs: 3, rounds: 3 }),
  ping(23, 13, { state: 'ok', loss: 0, medianMs: 1, rounds: 3 }),
]
const troubled = [
  ping(20, 10, { state: 'down', loss: 100, rounds: 3 }),
  ping(21, 11, { state: 'degraded', loss: 15, medianMs: 40, rounds: 3 }),
  ping(22, 12, { state: 'ok', loss: 0, medianMs: 3, rounds: 3 }),
  ping(23, 13, { state: 'nodata', rounds: 0 }),
]

interface Call { method: string; url: string; body: any }
function serve(checks: unknown[], settings: unknown[] = []): Call[] {
  const calls: Call[] = []
  vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
    const url = String(input)
    const method = init?.method ?? 'GET'
    calls.push({ method, url, body: init?.body ? JSON.parse(String(init.body)) : undefined })
    const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status })
    if (method === 'PATCH' && /\/targets\/\d+$/.test(url)) return json({ target: targets[2] })
    if (method === 'PUT' && /\/settings\//.test(url)) {
      const key = decodeURIComponent(url.split('/settings/')[1]!)
      const value = JSON.parse(String(init?.body)).value
      if (key === 'status.recent_rounds' && value === '0') return json({ error: { code: 'invalid_setting', message: 'status.recent_rounds must be at least 1.', hint: 'Enter a number from 1 to 60.' } }, 400)
      return json({ ...(settings as any[]).find((s) => s.key === key), value, saved: true })
    }
    if (/\/api\/v1\/status$/.test(url)) return json({ setupRequired: false, version: '1', language: 'en' })
    if (/\/api\/v1\/session$/.test(url)) return json({ user: { id: 1, name: 'admin', role: 'admin' } })
    if (/\/api\/v1\/targets$/.test(url)) return json({ targets, checks })
    if (/\/api\/v1\/settings$/.test(url)) return json({ settings, problems: [] })
    if (/\/api\/v1\/health$/.test(url)) return json({ health: { checks: 4, maxParallel: 100, late: 0, skipping: 0, utilization: 0.1, problems: [] } })
    if (/\/api\/v1\/alerts/.test(url)) return json({ active: [], events: [] })
    if (/\/series\?/.test(url)) return json({ targetId: 10, checkId: 20, bucketSeconds: 0, from: '', to: '', lastError: '', points: [], probe: { kind: 'icmp', count: 20, stepSeconds: 30 } })
    throw new TypeError(`unexpected request ${method} ${url}`)
  })
  return calls
}

beforeEach(() => {
  vi.stubGlobal('ResizeObserver', FakeResizeObserver)
  vi.stubGlobal('matchMedia', () => ({ matches: false, addEventListener() {}, removeEventListener() {} }))
  HTMLDialogElement.prototype.showModal = function () { this.setAttribute('open', '') }
})
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  history.pushState(null, '', '/')
})

describe('the start page', () => {
  it('lists the hosts with problems first, the worst on top', async () => {
    serve(troubled)
    history.pushState(null, '', '/')
    render(<App />)
    const list = await screen.findByRole('list', { name: 'Problems now' })
    const lines = within(list).getAllByRole('listitem').map((li) => li.textContent ?? '')
    expect(lines).toHaveLength(2)
    expect(lines[0]).toContain('Quiet net')
    expect(within(list.querySelectorAll('li')[0] as HTMLElement).getByText('Down')).toBeTruthy()
    expect(lines[0]).toContain('no answers')
    expect(lines[1]).toContain('Lossy')
    expect(lines[1]).toContain('15 % loss')
  })
  it('says so when every host answers', async () => {
    serve(healthy)
    render(<App />)
    expect(await screen.findByText('Every host answers within the limits.')).toBeTruthy()
  })
  it('shows each folder with the count of its hosts in trouble', async () => {
    serve(troubled)
    render(<App />)
    const folders = await screen.findByRole('region', { name: 'Folders' })
    const folder = within(folders).getByRole('link', { name: /Internet/ })
    expect(folder.textContent).toContain('3 hosts')
    expect(folder.textContent).toContain('1 down')
    expect(folder.textContent).toContain('1 degraded')
  })
})

describe('the filter and range of the start page', () => {
  it('counts the hosts per state and shows only the chosen state', async () => {
    serve(troubled)
    render(<App />)
    const chips = await screen.findByRole('group', { name: 'Show hosts by state' })
    const down = within(chips).getByRole('button', { name: /Down/ })
    expect(down.textContent).toContain('1')
    expect(within(chips).getByRole('button', { name: /All/ }).getAttribute('aria-pressed')).toBe('true')
    fireEvent.click(down)
    await waitFor(() => expect(location.search).toBe('?state=down'))
    const list = await screen.findByRole('list', { name: 'Down' })
    expect(within(list).getAllByRole('listitem').map((li) => li.textContent)).toEqual([expect.stringContaining('Quiet net')])
    expect(within(screen.getByRole('main')).queryByText('Fine')).toBeNull()
  })

  it('asks for the series of the chosen range', async () => {
    const calls = serve(troubled)
    render(<App />)
    await screen.findByRole('list', { name: 'Problems now' })
    fireEvent.click(screen.getByRole('button', { name: '30 hours' }))
    await waitFor(() => expect(location.search).toBe('?range=30h'))
    await waitFor(() => {
      const last = calls.filter((c) => c.url.includes('/series?')).at(-1)!
      const q = new URL(last.url, 'http://x').searchParams
      expect(Date.parse(q.get('to')!) - Date.parse(q.get('from')!)).toBeCloseTo(30 * 3600e3, -4)
    })
  })
})

describe('the list on the left', () => {
  it('marks a silent host as down and one without rounds as without data', async () => {
    serve(troubled)
    render(<App />)
    const tree = await screen.findByRole('navigation', { name: 'Monitored endpoints' })
    expect(within(tree).getByRole('link', { name: /Quiet net/ }).querySelector('[data-state="down"]')).toBeTruthy()
    expect(within(tree).getByRole('link', { name: /New/ }).querySelector('[data-state="nodata"]')).toBeTruthy()
    expect(within(tree).getByRole('link', { name: /Fine/ }).querySelector('[data-state="ok"]')).toBeTruthy()
  })
})

describe('a folder', () => {
  it('shows its hosts as lines with their state, the worst first', async () => {
    serve(troubled)
    history.pushState(null, '', '/targets/1')
    render(<App />)
    const list = await screen.findByRole('list', { name: 'Hosts in Internet' })
    const names = within(list).getAllByRole('listitem').map((li) => li.querySelector('a p')?.textContent)
    expect(names).toEqual(['Quiet net', 'Lossy', 'Fine'])
  })
  it('moves a host into a folder picked from a list', async () => {
    const calls = serve(troubled)
    history.pushState(null, '', '/targets/10')
    render(<App />)
    await pick('More actions for Quiet net', 'Move')
    const dialog = await screen.findByRole('dialog', { name: 'Move Quiet net' })
    fireEvent.change(within(dialog).getByLabelText('Folder'), { target: { value: '2' } })
    fireEvent.submit(within(dialog).getByRole('button', { name: 'Move' }).closest('form') as HTMLFormElement)
    await waitFor(() => expect(calls.some((c) => c.method === 'PATCH' && c.url.endsWith('/targets/10') && c.body.parentId === 2)).toBe(true))
  })
})

describe('the settings', () => {
  const settings = [
    { key: 'status.recent_rounds', value: '3', default: '3', help: 'Number of newest rounds that decide the state.', type: 'number', min: 1, max: 60, saved: false },
    { key: 'status.degraded_loss_percent', value: '5', default: '5', help: 'Packet loss from which an endpoint counts as degraded.', type: 'number', min: 1, max: 100, saved: false },
    { key: 'probe.icmp.timeout_ms', value: '1000', default: '1000', help: 'Milliseconds to wait for an answer.', type: 'number', unit: 'ms', saved: false },
    { key: 'probe.icmp.ip_version', value: 'auto', default: 'auto', help: 'Which IP version pings use.', type: 'text', options: ['auto', '4', '6'], saved: false },
    { key: 'server.listen', value: ':8080', default: ':8080', help: 'Address and port.', type: 'text', restart: true, saved: false },
  ]
  it('names each setting in words and finds it by search', async () => {
    serve(healthy, settings)
    history.pushState(null, '', '/settings')
    render(<App />)
    expect(await screen.findByLabelText('Timeout')).toBeTruthy()
    expect(screen.getByLabelText('Degraded loss')).toBeTruthy()
    expect(screen.getByLabelText('IP version')).toBeTruthy()
    fireEvent.input(screen.getByRole('searchbox', { name: 'Find a setting' }), { target: { value: 'timeout' } })
    await waitFor(() => expect(screen.queryByLabelText('Degraded loss')).toBeNull())
    expect(screen.getByLabelText('Timeout')).toBeTruthy()
  })
  it('saves every change with one button and keeps the one that failed with its reason', async () => {
    const calls = serve(healthy, settings)
    history.pushState(null, '', '/settings')
    render(<App />)
    fireEvent.input(await screen.findByLabelText('Recent rounds'), { target: { value: '0' } })
    fireEvent.input(screen.getByLabelText('Degraded loss'), { target: { value: '10' } })
    expect(screen.getByText('2 unsaved changes')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Save changes' }))
    expect(await screen.findByText('status.recent_rounds must be at least 1.')).toBeTruthy()
    expect(calls.filter((c) => c.method === 'PUT')).toHaveLength(2)
    expect(screen.getByText('1 unsaved change')).toBeTruthy()
    expect(screen.getByText('1 saved, 1 not saved. The fields with a message say why.')).toBeTruthy()
    expect((screen.getByLabelText('Recent rounds') as HTMLInputElement).value).toBe('0')
  })
})

describe('the setup', () => {
  it('names the password rule before anyone types', async () => {
    vi.spyOn(globalThis, 'fetch').mockImplementation(async () => new Response(JSON.stringify({ setupRequired: true, version: '1', language: 'en', passwordMinLength: 14 })))
    render(<App />)
    expect(await screen.findByText(/At least 14 characters/)).toBeTruthy()
    expect(screen.getByLabelText('Password').getAttribute('minlength')).toBe('14')
  })
})
