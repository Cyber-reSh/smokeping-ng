import { cleanup, createEvent, fireEvent, render, screen, waitFor, within } from '@testing-library/preact'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { App } from './App'
import { pick, prepare, serve, type Call } from './test-api'

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status })

// The server sends the items in their stored order; the tree keeps it, also with a host above a folder.
const targets = [
  { id: 1, parentId: 0, kind: 'host', name: 'Zulu', address: '192.0.2.1', position: 0 },
  { id: 2, parentId: 0, kind: 'folder', name: 'Office', address: '', position: 1 },
  { id: 3, parentId: 0, kind: 'folder', name: 'Alpha', address: '', position: 2 },
  { id: 4, parentId: 2, kind: 'host', name: 'Printer', address: '192.0.2.9', position: 0 },
]

function serveTree(answer?: (c: Call) => Response | undefined) {
  return serve({
    checks: [],
    respond: (c) => {
      const own = answer?.(c)
      if (own) return own
      if (c.method === 'GET' && /\/api\/v1\/targets$/.test(c.url)) return json({ targets, checks: [] })
      if (c.method === 'POST' && /\/api\/v1\/targets$/.test(c.url)) return json({ target: { id: 9, address: '', position: 0, ...c.body }, checks: [] }, 201)
      if (c.method === 'PATCH' && /\/targets\/\d+$/.test(c.url)) return json({ target: { ...targets[0], ...c.body } })
      return undefined
    },
  })
}

/** A drag event at a height on the screen; jsdom has no DragEvent, so the height is set on a plain event. */
function dragAt(kind: 'dragOver' | 'drop', el: Element, dataTransfer: object, clientY: number) {
  const ev = createEvent[kind](el, { dataTransfer })
  Object.defineProperty(ev, 'clientY', { value: clientY })
  fireEvent(el, ev)
}

const tree = () => within(screen.getByRole('navigation', { name: 'Monitored endpoints' }))
const treeNames = () => within(screen.getByRole('navigation', { name: 'Monitored endpoints' })).getAllByRole('link').map((a) => a.textContent)

beforeEach(() => {
  prepare('/')
  HTMLDialogElement.prototype.showModal = function () { this.setAttribute('open', '') }
})
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  history.pushState(null, '', '/')
})

describe('folders and their order', () => {
  it('shows the tree in the stored order', async () => {
    serveTree()
    render(<App />)
    await screen.findByRole('navigation', { name: 'Monitored endpoints' })
    expect(treeNames()).toEqual(['Zulu', 'Office', 'Printer', 'Alpha'])
  })

  it('creates a folder inside another folder', async () => {
    const calls = serveTree()
    render(<App />)
    await screen.findByRole('navigation', { name: 'Monitored endpoints' })
    fireEvent.click(screen.getByRole('button', { name: 'New folder' }))
    const dialog = await screen.findByRole('dialog', { name: 'New folder' })
    fireEvent.input(within(dialog).getByLabelText('Name'), { target: { value: 'Floor 2' } })
    fireEvent.change(within(dialog).getByLabelText('Inside'), { target: { value: '2' } })
    await waitFor(() => expect((within(dialog).getByLabelText('Inside') as HTMLSelectElement).value).toBe('2'))
    fireEvent.click(within(dialog).getByRole('button', { name: 'Create folder' }))
    await waitFor(() => {
      const post = calls.find((c) => c.method === 'POST' && /\/api\/v1\/targets$/.test(c.url))
      expect(post?.body).toEqual({ kind: 'folder', name: 'Floor 2', parentId: 2 })
    })
  })

  it('explains an empty folder name before sending', async () => {
    const calls = serveTree()
    render(<App />)
    fireEvent.click(await screen.findByRole('button', { name: 'New folder' }))
    const dialog = await screen.findByRole('dialog', { name: 'New folder' })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Create folder' }))
    expect(await within(dialog).findByText('Enter a name for the folder.')).toBeTruthy()
    expect(calls.some((c) => c.method === 'POST' && /\/api\/v1\/targets$/.test(c.url))).toBe(false)
  })

  it('offers a subfolder on a folder page, inside that folder', async () => {
    prepare('/targets/2')
    serveTree()
    render(<App />)
    await pick('Add', 'New subfolder')
    const dialog = await screen.findByRole('dialog', { name: 'New folder' })
    expect((within(dialog).getByLabelText('Inside') as HTMLSelectElement).value).toBe('2')
  })

  it('moves an item one place up or down from its menu', async () => {
    prepare('/targets/2')
    const calls = serveTree()
    render(<App />)
    await screen.findByRole('heading', { name: 'Office' })
    await pick('More actions for Office', 'Move up')
    await waitFor(() => expect(calls.find((c) => c.method === 'PATCH')?.body).toEqual({ index: 0 }))
    await pick('More actions for Office', 'Move down')
    await waitFor(() => expect(calls.filter((c) => c.method === 'PATCH').at(-1)?.body).toEqual({ index: 2 }))
  })

  it('cannot move the first item further up', async () => {
    prepare('/targets/1')
    serveTree()
    render(<App />)
    await screen.findByRole('heading', { name: 'Zulu' })
    fireEvent.click(screen.getByRole('button', { name: 'More actions for Zulu' }))
    expect((screen.getByRole('menuitem', { name: 'Move up' }) as HTMLButtonElement).disabled).toBe(true)
  })

  it('drops a host into a folder of the tree', async () => {
    const calls = serveTree()
    render(<App />)
    await screen.findByRole('navigation', { name: 'Monitored endpoints' })
    const zulu = tree().getByRole('link', { name: /Zulu/ })
    const alpha = tree().getByRole('link', { name: /^Folder.*Alpha$/ })
    const data = new Map<string, string>()
    const dataTransfer = { setData: (k: string, v: string) => data.set(k, v), getData: (k: string) => data.get(k) ?? '', effectAllowed: '', dropEffect: '' }
    vi.spyOn(alpha, 'getBoundingClientRect').mockReturnValue({ top: 0, height: 30, bottom: 30, left: 0, right: 100, width: 100, x: 0, y: 0, toJSON() {} })
    fireEvent.dragStart(zulu, { dataTransfer })
    dragAt('dragOver', alpha, dataTransfer, 15)
    dragAt('drop', alpha, dataTransfer, 15)
    await waitFor(() => expect(calls.find((c) => c.method === 'PATCH' && c.url.endsWith('/targets/1'))?.body).toEqual({ parentId: 3, index: 0 }))
  })

  it('drops an item above another to reorder', async () => {
    const calls = serveTree()
    render(<App />)
    await screen.findByRole('navigation', { name: 'Monitored endpoints' })
    const zulu = tree().getByRole('link', { name: /Zulu/ })
    const office = tree().getByRole('link', { name: /^Folder.*Office$/ })
    const data = new Map<string, string>()
    const dataTransfer = { setData: (k: string, v: string) => data.set(k, v), getData: (k: string) => data.get(k) ?? '', effectAllowed: '', dropEffect: '' }
    vi.spyOn(office, 'getBoundingClientRect').mockReturnValue({ top: 0, height: 30, bottom: 30, left: 0, right: 100, width: 100, x: 0, y: 0, toJSON() {} })
    fireEvent.dragStart(tree().getByRole('link', { name: /^Folder.*Alpha$/ }), { dataTransfer })
    dragAt('drop', office, dataTransfer, 2)
    await waitFor(() => expect(calls.find((c) => c.method === 'PATCH' && c.url.endsWith('/targets/3'))?.body).toEqual({ parentId: 0, index: 1 }))
    expect(zulu).toBeTruthy()
  })
})
