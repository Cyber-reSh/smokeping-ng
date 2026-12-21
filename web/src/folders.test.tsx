import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/preact'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { App } from './App'
import { answer, ping, prepare, serve, type Call } from './test-api'

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status })

const folder = { id: 3, parentId: 0, kind: 'folder', name: 'Customers', address: '' }
const shop = { id: 2, parentId: 3, kind: 'host', name: 'router', address: '192.0.2.1' }
const paths = [
  { id: 1, name: 'Server', kind: 'server', sourceAddress: '', usage: 2 },
  { id: 2, name: 'Uplink B', kind: 'server', sourceAddress: '192.0.2.7', usage: 0 },
]

/** The ping on the folder Customers (30) and its row on the host router (31). */
const template = { ...ping, id: 30, targetId: 3, paths: [], effectiveSelection: { paths: [1], groups: [] } }
const row = {
  ...ping, id: 31, sourceId: 30, effectiveSelection: { paths: [1], groups: [] },
  inheritedFrom: { checkId: 30, targetId: 3, name: 'Customers' },
  paths: [{ pathId: 1, name: 'Server', checkId: 31, enabled: true }],
}

function serveFolders(checks: Array<Record<string, unknown>>, answer?: (c: Call) => Response | undefined) {
  return serve({
    checks,
    respond: (c) => {
      const own = answer?.(c)
      if (own) return own
      if (c.method === 'GET' && /\/api\/v1\/targets$/.test(c.url)) return json({ targets: [folder, shop], checks })
      if (c.method === 'GET' && /\/api\/v1\/paths$/.test(c.url)) return json({ paths, groups: [] })
      if (c.method === 'POST' && /\/targets\/3\/checks$/.test(c.url)) return json({ check: { ...template, ...c.body } }, 201)
      if (c.method === 'PATCH' && /\/targets\/\d+$/.test(c.url)) return json({ target: { ...shop, ...c.body } })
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

describe('checks on folders', () => {
  it('adds a check to a folder without a test button', async () => {
    prepare('/targets/3')
    const calls = serveFolders([])
    render(<App />)
    const section = await screen.findByRole('region', { name: 'Checks for every host in this folder' })
    fireEvent.click(within(section).getByRole('button', { name: 'Add check' }))
    expect(within(section).queryByRole('button', { name: 'Test now' })).toBeNull()
    expect(within(section).getByText('Test it on a host of the folder.')).toBeTruthy()
    fireEvent.click(within(section).getByRole('button', { name: 'Save check' }))
    await waitFor(() => expect(calls.some((c) => c.method === 'POST' && c.url.endsWith('/targets/3/checks'))).toBe(true))
  })

  it('shows a folder check without a graph and names the hosts it reaches', async () => {
    prepare('/targets/3')
    serveFolders([template, row])
    render(<App />)
    const card = await screen.findByRole('article', { name: 'Ping' })
    expect(within(card).getByText('Measures on every host in this folder: 1.')).toBeTruthy()
    expect(within(card).queryByRole('button', { name: 'Clone' })).toBeNull()
  })

  it('links an inherited card to its folder and only lets it switch', async () => {
    const calls = serveFolders([template, row])
    render(<App />)
    const card = await screen.findByRole('article', { name: 'Ping' })
    expect(within(card).getByRole('link', { name: 'From folder Customers' }).getAttribute('href')).toBe('/targets/3')
    expect(within(card).queryByRole('button', { name: 'Edit' })).toBeNull()
    expect(within(card).queryByRole('button', { name: 'Delete' })).toBeNull()
    fireEvent.click(within(card).getByRole('switch', { name: 'Active on this host' }))
    await waitFor(() => expect(calls.some((c) => c.method === 'PATCH' && c.url.endsWith('/checks/31'))).toBe(true))
    expect(calls.find((c) => c.method === 'PATCH' && c.url.endsWith('/checks/31'))?.body).toEqual({ enabled: false })
  })

  it('says why an inherited check is off', async () => {
    const own = { ...ping, paths: [{ pathId: 1, name: 'Server', checkId: 7, enabled: true }] }
    serveFolders([own, { ...row, enabled: false }, { ...row, id: 32, sourceId: 33, label: 'TCP 22', kind: 'tcp', enabled: false, optOut: true }, { ...row, id: 34, sourceId: 35, label: 'TCP 80', kind: 'tcp', enabled: false }])
    render(<App />)
    const cards = await screen.findAllByRole('article', { name: 'Ping' })
    expect(within(cards[1]!).getByText('Off: this host has its own Ping.')).toBeTruthy()
    expect(within(await screen.findByRole('article', { name: 'TCP 22' })).getByText('Switched off on this host')).toBeTruthy()
    expect(within(screen.getByRole('article', { name: 'TCP 80' })).getByText('Switched off at the folder')).toBeTruthy()
  })

  it('offers to delete a card whose folder no longer hands it down', async () => {
    const calls = serveFolders([{ ...row, enabled: false, inheritedEnded: true }])
    render(<App />)
    const card = await screen.findByRole('article', { name: 'Ping' })
    expect(within(card).getByText(/No longer inherited from the folder\. Its measurements stay until you delete it\./)).toBeTruthy()
    expect(within(card).getByText('Measures no more')).toBeTruthy()
    fireEvent.click(within(card).getByRole('button', { name: 'Delete' }))
    await answer(true)
    await waitFor(() => expect(calls.some((c) => c.method === 'DELETE' && c.url.endsWith('/checks/31'))).toBe(true))
  })

  it('lets a check follow the places of its host and sends null', async () => {
    const own = { ...ping, effectiveSelection: { paths: [1], groups: [] }, paths: [{ pathId: 1, name: 'Server', checkId: 7, enabled: true }] }
    const calls = serveFolders([own])
    render(<App />)
    fireEvent.click(await screen.findByRole('button', { name: 'Edit' }))
    const picker = await screen.findByRole('group', { name: 'Measured from' })
    expect((within(picker).getByRole('checkbox', { name: 'Use the places of the host' }) as HTMLInputElement).checked).toBe(true)
    const server = within(picker).getByRole('checkbox', { name: /^Server/ }) as HTMLInputElement
    expect(server.checked && server.disabled).toBe(true)
    fireEvent.click(screen.getByRole('button', { name: 'Save check' }))
    await waitFor(() => expect(calls.some((c) => c.method === 'PATCH' && c.url.endsWith('/checks/7'))).toBe(true))
    expect(calls.find((c) => c.method === 'PATCH' && c.url.endsWith('/checks/7'))?.body.selection).toBeNull()
  })

  it('saves the places of a host', async () => {
    const calls = serveFolders([ping])
    prepare('/targets/2?tab=paths')
    render(<App />)
    const picker = await screen.findByRole('group', { name: 'Where this host is measured from' })
    fireEvent.click(within(picker).getByRole('checkbox', { name: 'Use the places of the folder above' }))
    fireEvent.click(within(picker).getByRole('checkbox', { name: /^Uplink B/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Save places' }))
    await waitFor(() => expect(calls.some((c) => c.method === 'PATCH' && c.url.endsWith('/targets/2'))).toBe(true))
    expect(calls.find((c) => c.method === 'PATCH' && c.url.endsWith('/targets/2'))?.body).toEqual({ selection: { paths: [1, 2], groups: [] } })
  })
})
