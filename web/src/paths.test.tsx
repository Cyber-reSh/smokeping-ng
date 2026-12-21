import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/preact'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { App } from './App'
import { CARD_GRAPH_POINTS } from './defaults'
import { answer, pick, ping, prepare, serve, type Call } from './test-api'

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status })

const server = { id: 1, name: 'Server', kind: 'server', sourceAddress: '', usage: 2 }
const uplink = { id: 2, name: 'Uplink B', kind: 'server', sourceAddress: '192.0.2.7', usage: 1 }
const office = { id: 3, name: 'Office', kind: 'server', sourceAddress: '', usage: 0 }
const group = { id: 5, name: 'Uplinks', members: [2] }

/** A ping check that measures over Server and Uplink B; the row of Uplink B has the number 21. */
const multi = {
  ...ping,
  selection: { paths: [1, 2], groups: [] },
  paths: [
    { pathId: 1, name: 'Server', checkId: 7, enabled: true },
    { pathId: 2, name: 'Uplink B', checkId: 21, enabled: true, note: 'The network is unreachable.' },
  ],
}

function servePaths(checks: Array<Record<string, unknown>>, answer?: (c: Call) => Response | undefined) {
  return serve({
    checks,
    respond: (c) => {
      const own = answer?.(c)
      if (own) return own
      if (c.method === 'GET' && /\/api\/v1\/paths$/.test(c.url)) return json({ paths: [server, uplink, office], groups: [group] })
      if (c.method === 'POST' && /\/api\/v1\/paths$/.test(c.url)) return json({ path: { id: 4, kind: 'server', usage: 0, ...c.body } }, 201)
      if (c.method === 'POST' && /\/api\/v1\/paths\/test$/.test(c.url)) return json({ result: { address: '1.1.1.1', sent: 3, rtts: [1, 2, 3], lossPercent: 0, note: '' } })
      if (c.method === 'DELETE' && /\/api\/v1\/paths\/\d+/.test(c.url)) return new Response(null, { status: 204 })
      if (c.method === 'PATCH' && /\/api\/v1\/path-groups\/\d+$/.test(c.url)) return json({ group: { ...group, ...c.body } })
      if (c.method === 'POST' && /\/api\/v1\/path-groups$/.test(c.url)) return json({ group: { id: 6, ...c.body } }, 201)
      return undefined
    },
  })
}

beforeEach(() => prepare('/targets/2?tab=checks'))
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  history.pushState(null, '', '/')
})

describe('the paths page', () => {
  it('adds a path with its source address', async () => {
    prepare('/agents')
    const calls = servePaths([ping])
    render(<App />)
    fireEvent.click(await screen.findByRole('button', { name: 'Add uplink' }))
    const form = await screen.findByRole('form', { name: 'Add uplink' })
    fireEvent.input(within(form).getByLabelText('Name'), { target: { value: 'Uplink C' } })
    fireEvent.input(within(form).getByLabelText('Source address'), { target: { value: '192.0.2.8' } })
    fireEvent.click(within(form).getByRole('button', { name: 'Add uplink' }))
    await waitFor(() => expect(calls.some((c) => c.method === 'POST' && c.url.endsWith('/api/v1/paths'))).toBe(true))
    expect(calls.find((c) => c.method === 'POST' && c.url.endsWith('/api/v1/paths'))?.body).toEqual({ name: 'Uplink C', sourceAddress: '192.0.2.8' })
  })

  it('tests a path and says what came back', async () => {
    prepare('/agents')
    const calls = servePaths([ping])
    render(<App />)
    fireEvent.click(await screen.findByRole('button', { name: 'Add uplink' }))
    const form = await screen.findByRole('form', { name: 'Add uplink' })
    fireEvent.input(within(form).getByLabelText('Source address'), { target: { value: '192.0.2.8' } })
    fireEvent.click(within(form).getByRole('button', { name: 'Test path' }))
    expect((await within(form).findByRole('status')).textContent).toContain('From 192.0.2.8 to 1.1.1.1: 3 of 3 answered')
    expect(calls.find((c) => c.url.endsWith('/paths/test'))?.body).toEqual({ sourceAddress: '192.0.2.8' })
  })

  it('asks before deleting a path that measures checks and sends confirm', async () => {
    prepare('/agents')
    const calls = servePaths([ping])
    render(<App />)
    await screen.findByRole('listitem', { name: 'Uplink B' })
    await pick('More actions for Uplink B', 'Delete')
    expect((await screen.findByRole('dialog', { name: 'Delete the path "Uplink B"?' })).textContent).toContain('It measures 1 checks')
    await answer(true)
    await waitFor(() => expect(calls.some((c) => c.method === 'DELETE' && c.url.endsWith('/paths/2?confirm=true'))).toBe(true))
    expect(within(await screen.findByRole('listitem', { name: 'Server' })).queryByRole('button', { name: /More actions/ })).toBeNull()
  })

  it('shows the members of a group as ticks and saves a change', async () => {
    prepare('/agents')
    const calls = servePaths([ping])
    render(<App />)
    const g = await screen.findByRole('group', { name: 'Uplinks' })
    const b = within(g).getByRole('checkbox', { name: 'Uplink B' }) as HTMLInputElement
    expect(b.checked).toBe(true)
    fireEvent.click(within(g).getByRole('checkbox', { name: 'Office' }))
    await waitFor(() => expect(calls.some((c) => c.method === 'PATCH' && c.url.endsWith('/path-groups/5'))).toBe(true))
    expect(calls.find((c) => c.method === 'PATCH' && c.url.endsWith('/path-groups/5'))?.body).toEqual({ members: [2, 3] })
  })
})

describe('paths of a check', () => {
  it('sends the chosen paths with the check', async () => {
    const calls = servePaths([ping])
    render(<App />)
    fireEvent.click(await screen.findByRole('button', { name: 'Edit' }))
    const picker = await screen.findByRole('group', { name: 'Paths' })
    expect((within(picker).getByRole('checkbox', { name: /^Server/ }) as HTMLInputElement).checked).toBe(true)
    fireEvent.click(within(picker).getByRole('checkbox', { name: 'Use the paths of the host' }))
    expect((within(picker).getByRole('checkbox', { name: /^Uplink B/ }) as HTMLInputElement).disabled).toBe(false)
    fireEvent.click(within(picker).getByRole('checkbox', { name: /^Uplink B/ }))
    fireEvent.click(within(picker).getByRole('checkbox', { name: /^Group Uplinks/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Save check' }))
    await waitFor(() => expect(calls.some((c) => c.method === 'PATCH' && c.url.endsWith('/checks/7'))).toBe(true))
    expect(calls.find((c) => c.method === 'PATCH' && c.url.endsWith('/checks/7'))?.body.selection).toEqual({ paths: [1, 2], groups: [5] })
  })

  it('refuses a check without any path', async () => {
    const calls = servePaths([ping])
    render(<App />)
    fireEvent.click(await screen.findByRole('button', { name: 'Edit' }))
    const picker = await screen.findByRole('group', { name: 'Paths' })
    fireEvent.click(within(picker).getByRole('checkbox', { name: 'Use the paths of the host' }))
    fireEvent.click(within(picker).getByRole('checkbox', { name: /^Server/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Save check' }))
    expect(await screen.findByText(/Tick at least one path/)).toBeTruthy()
    expect(calls.some((c) => c.method === 'PATCH' && c.url.endsWith('/checks/7'))).toBe(false)
  })

  it('shows a state line for every path on the card', async () => {
    servePaths([multi])
    render(<App />)
    const card = await screen.findByRole('article', { name: 'Ping' })
    const lines = within(card).getAllByRole('listitem').map((li) => within(li as HTMLElement).getAllByText(/./).map((e) => e.textContent).join(' | '))
    expect(lines).toEqual(['Server | Answers | Running', 'Uplink B | Cannot measure | The network is unreachable.'])
  })

  it('draws every path in one graph and opens one path from its row', async () => {
    prepare('/targets/2')
    const calls = servePaths([multi])
    render(<App />)
    await waitFor(() => {
      const wanted = calls.filter((c) => /\/targets\/2\/series\?/.test(c.url) && !c.url.includes(`max_points=${CARD_GRAPH_POINTS}&`))
      expect(wanted.some((c) => c.url.includes('check=7'))).toBe(true)
      expect(wanted.some((c) => c.url.includes('check=21'))).toBe(true)
    })
    // the graph has no path menu any more: the rows of the table choose the paths
    expect(screen.queryByLabelText('Path')).toBeNull()
    expect(await screen.findByRole('checkbox', { name: 'Show Uplink B in the graph' })).toBeTruthy()
    expect(screen.getByRole('link', { name: 'Uplink B' }).getAttribute('href')).toBe('/targets/2?check=7&path=21')
    expect(screen.getByRole('link', { name: 'Open Uplink B on its own' }).getAttribute('href')).toBe('/targets/2?check=7&path=21')
    expect(screen.getByText(/The lines show the median round trip time of every path\./)).toBeTruthy()
    // the smoke switch is there, and switching a path off leaves one line with its smoke
    expect(screen.getByRole('switch', { name: 'Smoke' })).toBeTruthy()
    fireEvent.click(screen.getByRole('checkbox', { name: 'Show Uplink B in the graph' }))
    expect(await screen.findByText(/The grey smoke around the line shows how widely the rounds of this path scatter\./)).toBeTruthy()
    fireEvent.click(screen.getByRole('link', { name: 'Open Uplink B on its own' }))
    await waitFor(() => expect(new URLSearchParams(location.search).get('path')).toBe('21'))
    expect(screen.queryByRole('checkbox', { name: 'Show Uplink B in the graph' })).toBeNull()
    fireEvent.click(await screen.findByRole('link', { name: 'All paths' }))
    await waitFor(() => expect(new URLSearchParams(location.search).get('path')).toBeNull())
    expect(await screen.findByRole('checkbox', { name: 'Show Uplink B in the graph' })).toBeTruthy()
  })
})
