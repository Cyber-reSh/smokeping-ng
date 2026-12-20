import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/preact'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { App } from './App'
import { answer, pick, prepare, serve } from './test-api'

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status })

const targets = [
  { id: 1, parentId: 0, kind: 'folder', name: 'Customers', address: '', position: 0 },
  { id: 2, parentId: 1, kind: 'folder', name: 'Nordwind', address: '', position: 0 },
  { id: 3, parentId: 2, kind: 'host', name: 'Warehouse', address: '192.0.2.11', position: 0 },
  { id: 4, parentId: 2, kind: 'host', name: 'Backup line', address: '192.0.2.12', position: 1 },
  { id: 5, parentId: 0, kind: 'host', name: 'Gateway', address: '192.0.2.1', position: 1 },
]
const down = { state: 'down', loss: 100, rounds: 5 }
const checks = [
  { id: 7, targetId: 3, kind: 'icmp', stepSeconds: 0, enabled: true, label: 'Ping', status: down },
  { id: 8, targetId: 4, kind: 'icmp', stepSeconds: 0, enabled: false, label: 'Ping' },
]

function serveFolders() {
  return serve({
    checks,
    respond: (c) => {
      if (c.method === 'GET' && /\/api\/v1\/targets$/.test(c.url)) return json({ targets, checks })
      if (c.method === 'DELETE' && /\/targets\/\d+$/.test(c.url)) return new Response(null, { status: 204 })
      if (/\/traces/.test(c.url)) return json({ traces: [] })
      return undefined
    },
  })
}

const tree = () => within(screen.getByRole('navigation', { name: 'Monitored endpoints' }))
const names = () => tree().getAllByRole('link').map((a) => a.textContent)
const filter = async (text: string) => fireEvent.input(await screen.findByRole('searchbox', { name: 'Filter hosts and folders' }), { target: { value: text } })

beforeEach(() => {
  prepare('/')
  HTMLDialogElement.prototype.showModal = function () { this.setAttribute('open', '') }
})
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  localStorage.clear()
  history.pushState(null, '', '/')
})

describe('telling folders and hosts apart', () => {
  it('marks folders in the tree, with their worst state, and hosts with their own state', async () => {
    serveFolders()
    render(<App />)
    await screen.findByRole('navigation', { name: 'Monitored endpoints' })
    expect(tree().getByRole('link', { name: /Folder, Down\s*Customers/ })).toBeTruthy()
    expect(tree().getByRole('link', { name: /Gateway/ }).getAttribute('data-folder')).toBeNull()
  })

  it('finds a folder by its name and keeps what is inside', async () => {
    serveFolders()
    render(<App />)
    await filter('nordwind')
    expect(names()).toEqual(['Customers', 'Nordwind', 'Warehouse', 'Backup line'])
  })

  it('says when neither a folder nor a host matches', async () => {
    serveFolders()
    render(<App />)
    await filter('nothing here')
    expect(await screen.findByText('Nothing matches "nothing here".')).toBeTruthy()
  })

  it('names the hosts in trouble on a folder card', async () => {
    serveFolders()
    render(<App />)
    const folders = within(await screen.findByRole('region', { name: 'Folders' }))
    const card = folders.getByRole('link', { name: /Customers/ })
    expect(card.textContent).toContain('2 hosts · 1 down')
    expect(card.textContent).toContain('Warehouse')
  })

  it('puts the folders above the hosts that answer, on the start page and on a folder page', async () => {
    serveFolders()
    render(<App />)
    await screen.findByRole('region', { name: 'Folders' })
    const titles = () => screen.getAllByRole('heading', { level: 2 }).map((h) => h.textContent)
    expect(titles().slice(0, 2)).toEqual(['Problems now', 'Folders'])
    cleanup()
    prepare('/targets/1')
    render(<App />)
    await screen.findByRole('region', { name: 'Folders' })
    expect(titles()[0]).toBe('Folders')
  })

  it('says that the checks of a host are switched off, not that it has none', async () => {
    prepare('/targets/2')
    serveFolders()
    render(<App />)
    expect(await screen.findByText('Its checks are switched off')).toBeTruthy()
    expect(screen.queryByText('No check')).toBeNull()
  })

  it('files a new endpoint next to the host that is open', async () => {
    prepare('/targets/5')
    serveFolders()
    history.pushState(null, '', '/targets/3')
    render(<App />)
    await screen.findByRole('navigation', { name: 'Monitored endpoints' })
    await screen.findByRole('heading', { name: 'Warehouse' })
    fireEvent.click(screen.getByRole('button', { name: 'New folder' }))
    const dialog = await screen.findByRole('dialog', { name: 'New folder' })
    expect((within(dialog).getByLabelText('Inside') as HTMLSelectElement).value).toBe('2')
  })

  it('returns to the folder after deleting something in it', async () => {
    prepare('/targets/3')
    const calls = serveFolders()
    render(<App />)
    await pick('More actions for Warehouse', 'Delete')
    await answer(true)
    await waitFor(() => expect(calls.some((c) => c.method === 'DELETE')).toBe(true))
    await waitFor(() => expect(location.pathname).toBe('/targets/2'))
  })
})
