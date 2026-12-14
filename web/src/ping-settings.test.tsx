import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/preact'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { App } from './App'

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

const host = [{ id: 2, parentId: 0, kind: 'host', name: 'router', address: '192.0.2.1' }]
const globalSettings = [
  { key: 'check.step_seconds', value: '30' },
  { key: 'probe.icmp.count', value: '20' },
  { key: 'probe.icmp.packet_size', value: '56' },
  { key: 'probe.icmp.ip_version', value: 'auto' },
  { key: 'probe.icmp.source_address', value: '' },
]

/** Serves the API; `check` is what the list says about the check, `patch` answers the save. */
function serve(check: Record<string, unknown>, patch?: () => Response, probe: Record<string, unknown> = {}) {
  const patches: unknown[] = []
  vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
    const url = String(input)
    if (init?.method === 'PATCH' && /\/checks\/7$/.test(url)) {
      patches.push(JSON.parse(String(init.body)))
      return patch ? patch() : new Response(JSON.stringify({ check }), { status: 200 })
    }
    const map: Array<[RegExp, unknown]> = [
      [/\/api\/v1\/status$/, { setupRequired: false, version: '1', language: 'en' }],
      [/\/api\/v1\/session$/, { user: { id: 1, name: 'admin', role: 'admin' } }],
      [/\/api\/v1\/targets$/, { targets: host, checks: [check] }],
      [/\/api\/v1\/settings$/, { settings: globalSettings, problems: [] }],
      [/\/api\/v1\/health$/, { health: { checks: 1, maxParallel: 100, late: 0, skipping: 0, utilization: 0.1, problems: [] } }],
      [/\/api\/v1\/alerts/, { active: [], events: [] }],
      [/\/series\?/, { targetId: 2, checkId: 7, bucketSeconds: 0, from: '', to: '', lastError: '', points: [], probe: { kind: 'icmp', count: 20, stepSeconds: 30, ...probe } }],
    ]
    const hit = map.find(([re]) => re.test(url))
    if (!hit) throw new TypeError(`unexpected request ${url}`)
    return new Response(JSON.stringify(hit[1]), { status: 200 })
  })
  return patches
}

const plain = { id: 7, targetId: 2, kind: 'icmp', stepSeconds: 0, enabled: true }
const open = async () => {
  render(<App />)
  return (await screen.findByText(/Ping settings/)) as HTMLElement
}

describe('ping settings of a check', () => {
  it('starts empty and names the global setting each field follows', async () => {
    serve(plain)
    await open()
    expect((screen.getByLabelText(/Pings per round/) as HTMLInputElement).value).toBe('')
    expect(await screen.findByText('empty: 20')).toBeTruthy()
    expect(screen.getByText('empty: 56')).toBeTruthy()
    expect(screen.getByText('empty: 30 s')).toBeTruthy()
    expect(screen.getByText('empty: auto')).toBeTruthy()
    expect(screen.getByText('empty: let the system choose')).toBeTruthy()
    expect(screen.queryByText(/customized/)).toBeNull()
  })

  it('shows the own values of a customized check', async () => {
    serve({ ...plain, stepSeconds: 60, settings: { count: 10, packetSize: 1200, ipVersion: '6', sourceAddress: '2001:db8::5' } })
    await open()
    expect(screen.getByText(/customized/)).toBeTruthy()
    expect((screen.getByLabelText(/Pings per round/) as HTMLInputElement).value).toBe('10')
    expect((screen.getByLabelText(/Packet size/) as HTMLInputElement).value).toBe('1200')
    expect((screen.getByLabelText(/IP version/) as HTMLSelectElement).value).toBe('6')
    expect((screen.getByLabelText(/Source address/) as HTMLInputElement).value).toBe('2001:db8::5')
    expect((screen.getByLabelText(/Step in seconds/) as HTMLInputElement).value).toBe('60')
  })

  it('saves only what was filled in', async () => {
    const patches = serve(plain)
    await open()
    fireEvent.input(screen.getByLabelText(/Packet size/), { target: { value: '900' } })
    fireEvent.change(screen.getByLabelText(/IP version/), { target: { value: '4' } })
    fireEvent.input(screen.getByLabelText(/Source address/), { target: { value: ' 192.0.2.10 ' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save ping settings' }))
    expect(await screen.findByText(/The next round measures with these settings/)).toBeTruthy()
    expect(patches).toEqual([{ stepSeconds: 0, settings: { packetSize: 900, ipVersion: '4', sourceAddress: '192.0.2.10' } }])
  })

  it('follows the global settings again with one click', async () => {
    const patches = serve({ ...plain, stepSeconds: 60, settings: { count: 10 } })
    await open()
    fireEvent.click(screen.getByRole('button', { name: 'Follow the global settings' }))
    await waitFor(() => expect(patches).toEqual([{ stepSeconds: 0, settings: {} }]))
  })

  it('shows the reason when the server refuses a value and keeps the input', async () => {
    serve(plain, () => new Response(JSON.stringify({ error: { code: 'invalid_setting', message: 'The number of pings must be between 3 and 100, got 2.', hint: 'Choose a value in that range. The default is 20.' } }), { status: 422 }))
    await open()
    const count = screen.getByLabelText(/Pings per round/) as HTMLInputElement
    fireEvent.input(count, { target: { value: '2' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save ping settings' }))
    expect(await screen.findByText(/The number of pings must be between 3 and 100, got 2/)).toBeTruthy()
    expect(count.value).toBe('2')
  })

  it('names what the graph measures: size, IP version and source address', async () => {
    serve(plain, undefined, { packetSize: 900, ipVersion: '6', sourceAddress: '2001:db8::5' })
    await open()
    expect(await screen.findByText(/20 ICMP echo pings every 30 s, 900 bytes each, IPv6 only, from 2001:db8::5/)).toBeTruthy()
  })
})
