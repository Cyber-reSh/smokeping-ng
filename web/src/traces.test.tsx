import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/preact'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { App } from './App'
import { Traces } from './components/Traces'

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  history.pushState(null, '', '/')
})

const hops = [
  { ttl: 1, address: '10.0.0.1', name: 'gw.example', sent: 3, received: 3, lossPercent: 0, minMs: 1.1, avgMs: 1.2, maxMs: 1.4, notable: false, note: '' },
  { ttl: 2, address: '', name: '', sent: 3, received: 0, lossPercent: 100, minMs: 0, avgMs: 0, maxMs: 0, notable: false, note: 'Many routers answer test packets with low priority. This loss does not continue further down the path.' },
  { ttl: 3, address: '192.0.2.10', name: '', sent: 3, received: 3, lossPercent: 0, minMs: 90, avgMs: 91, maxMs: 92, notable: true, note: 'Latency jumps by 90 ms here.' },
]
const record = (id: number, source: 'alarm' | 'manual', extra: Record<string, unknown> = {}) => ({
  id, targetId: 2, alertEventId: source === 'alarm' ? 9 : 0, at: '2026-12-15T12:00:00Z', source, address: '192.0.2.10',
  status: 'done', error: '', reached: true, hops, ...extra,
})

const json = (status: number, body: unknown) => () => new Response(JSON.stringify(body), { status })

function serve(extra: Record<string, () => Response> = {}) {
  const calls: string[] = []
  const map: Record<string, () => Response> = {
    'GET /api/v1/targets/2/traces': json(200, { traces: [record(11, 'alarm'), record(10, 'manual', { reached: false })] }),
    'GET /api/v1/traces/11': json(200, { trace: record(11, 'alarm') }),
    'GET /api/v1/traces/10': json(200, { trace: record(10, 'manual', { reached: false }) }),
    ...extra,
  }
  vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
    const key = `${init?.method ?? 'GET'} ${String(input)}`
    calls.push(key)
    const handler = map[key]
    if (!handler) throw new TypeError(`unexpected request ${key}`)
    return handler()
  })
  return calls
}

describe('traces of a host', () => {
  it('lists the saved traces with their trigger and result', async () => {
    serve()
    render(<Traces targetId={2} />)
    const list = await screen.findByRole('list', { name: 'Recent traces' })
    const items = within(list).getAllByRole('listitem')
    expect(items).toHaveLength(2)
    expect(items[0]!.textContent).toContain('Alarm')
    expect(items[0]!.textContent).toContain('reached')
    expect(items[1]!.textContent).toContain('Manual')
    expect(items[1]!.textContent).toContain('did not reach')
  })

  it('opens the hop table of a trace and marks the hops that matter', async () => {
    serve()
    render(<Traces targetId={2} />)
    fireEvent.click(await screen.findByRole('button', { name: /Alarm/ }))
    const table = await screen.findByRole('table', { name: 'Hops of the trace' })
    const rows = within(table).getAllByRole('row').slice(1)
    expect(rows).toHaveLength(3)
    expect(rows[0]!.textContent).toContain('gw.example (10.0.0.1)')
    expect(rows[1]!.textContent).toContain('no answer')
    expect(rows[1]!.textContent).toContain('100 %')
    expect(rows[1]!.classList.contains('hop-notable')).toBe(false)
    expect(rows[1]!.textContent).toContain('This loss does not continue further down the path.')
    expect(rows[2]!.classList.contains('hop-notable')).toBe(true)
    expect(rows[2]!.textContent).toContain('Latency jumps by 90 ms here.')
    expect(rows[2]!.textContent).toContain('91.0')
  })

  it('measures now, shows the waiting text and puts the new trace on top', async () => {
    let finish: () => void = () => {}
    const gate = new Promise<void>((r) => { finish = r })
    let created = false
    const calls = serve({
      'POST /api/v1/targets/2/traces': () => { created = true; return new Response() },
    })
    vi.mocked(globalThis.fetch).mockImplementation(async (input, init) => {
      const key = `${init?.method ?? 'GET'} ${String(input)}`
      calls.push(key)
      if (key === 'POST /api/v1/targets/2/traces') {
        await gate
        created = true
        return new Response(JSON.stringify({ trace: record(12, 'manual') }), { status: 201 })
      }
      if (key === 'GET /api/v1/targets/2/traces') {
        const list = created ? [record(12, 'manual'), record(11, 'alarm')] : [record(11, 'alarm')]
        return new Response(JSON.stringify({ traces: list }), { status: 200 })
      }
      throw new TypeError(`unexpected request ${key}`)
    })
    render(<Traces targetId={2} />)
    const button = await screen.findByRole('button', { name: 'Trace the path now' })
    fireEvent.click(button)
    const waiting = await screen.findByRole('button', { name: 'Measuring the path…' })
    expect((waiting as HTMLButtonElement).disabled).toBe(true)
    finish()
    await screen.findByRole('button', { name: 'Trace the path now' })
    await screen.findByRole('table', { name: 'Hops of the trace' })
    // The list is loaded again after the measurement; the new trace comes first.
    await waitFor(() => {
      const items = within(screen.getByRole('list', { name: 'Recent traces' })).getAllByRole('listitem')
      expect(items).toHaveLength(2)
      expect(items[0]!.textContent).toContain('Manual')
    })
  })

  it('explains a missing right with the hint of the server', async () => {
    serve({
      'POST /api/v1/targets/2/traces': json(503, { error: { code: 'trace_no_permission', message: 'The system does not allow Smokeping-ng to measure the path.', hint: 'In Docker add cap_add: [NET_RAW] to the container.' } }),
    })
    render(<Traces targetId={2} />)
    fireEvent.click(await screen.findByRole('button', { name: 'Trace the path now' }))
    const alert = await screen.findByRole('alert')
    expect(alert.textContent).toContain('does not allow Smokeping-ng to measure the path')
    expect(alert.textContent).toContain('cap_add: [NET_RAW]')
    expect(screen.getByRole('button', { name: 'Trace the path now' })).toBeTruthy()
  })

  it('opens the trace named in the address', async () => {
    history.pushState(null, '', '/targets/2?trace=10')
    serve()
    render(<Traces targetId={2} />)
    const table = await screen.findByRole('table', { name: 'Hops of the trace' })
    expect(within(table).getAllByRole('row')).toHaveLength(4)
    expect(screen.getByText(/did not reach/, { selector: '.trace-result' })).toBeTruthy()
  })

  it('says so when a trace failed', async () => {
    serve({
      'GET /api/v1/targets/2/traces': json(200, { traces: [record(13, 'alarm', { status: 'failed', error: 'The trace did not finish in the time that the settings allow.', reached: false, hops: [] })] }),
    })
    render(<Traces targetId={2} />)
    expect(await screen.findByText(/failed/)).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: /Alarm/ }))
    expect(await screen.findByText(/did not finish in the time that the settings allow/)).toBeTruthy()
  })

  it('shows a hint instead of a list while no trace exists', async () => {
    serve({ 'GET /api/v1/targets/2/traces': json(200, { traces: null }) })
    render(<Traces targetId={2} />)
    expect(await screen.findByText(/No path has been measured for this host yet/)).toBeTruthy()
  })
})

describe('alarm history', () => {
  beforeEach(() => history.pushState(null, '', '/alerts'))

  it('offers Show path only for alarms that started a trace', async () => {
    const event = (id: number, traceId: number) => ({ id, at: '2026-12-14T12:00:00Z', kind: 'raised', ruleId: 5, ruleName: 'Loss', targetId: 2, targetName: 'Core / Router', value: 50, message: `Alarm ${id}`, traceId })
    const map: Record<string, () => Response> = {
      'GET /api/v1/status': json(200, { setupRequired: false, version: '1', language: 'en' }),
      'GET /api/v1/session': json(200, { user: { id: 1, name: 'admin', role: 'admin' } }),
      'GET /api/v1/targets': json(200, { targets: [{ id: 2, parentId: 0, kind: 'host', name: 'Router', address: '10.0.0.1' }], checks: [] }),
      'GET /api/v1/settings': json(200, { settings: [], problems: [] }),
      'GET /api/v1/health': json(200, { health: { checks: 1, maxParallel: 100, late: 0, skipping: 0, utilization: 0.1, problems: [] } }),
      'GET /api/v1/alerts?limit=1': json(200, { active: [], events: [] }),
      'GET /api/v1/alerts': json(200, { active: [], events: [event(1, 11), event(2, 0)] }),
      'GET /api/v1/alert-rules': json(200, { rules: [], defaults: { raiseRounds: 3, clearRounds: 3, maxRounds: 100 } }),
      'GET /api/v1/notification-channels': json(200, { channels: [], services: [] }),
    }
    vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
      const key = `${init?.method ?? 'GET'} ${String(input)}`
      const handler = map[key]
      if (!handler) throw new TypeError(`unexpected request ${key}`)
      return handler()
    })
    render(<App />)
    const links = await screen.findAllByRole('link', { name: 'Show path' })
    expect(links).toHaveLength(1)
    expect(links[0]!.getAttribute('href')).toBe('/targets/2?trace=11')
  })
})
