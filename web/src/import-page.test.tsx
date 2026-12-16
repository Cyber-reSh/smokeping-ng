import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/preact'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { App } from './App'
import { pick } from './test-api'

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
  { id: 2, parentId: 1, kind: 'host', name: 'Gateway', address: '10.1.0.1' },
]
const checks = [{ id: 20, targetId: 2, kind: 'icmp', stepSeconds: 0, enabled: true }]

const previewBody = {
  format: 'list',
  entries: [
    { line: 1, path: ['Offices'], name: 'Switch', address: '10.1.0.2', status: 'new' },
    { line: 2, path: ['Offices'], name: 'Gateway', address: '10.1.0.9', status: 'name_taken' },
    { line: 3, path: [], name: 'Mirror', address: '10.1.0.1', status: 'address_known', knownAs: 'Offices / Gateway' },
  ],
  issues: [{ line: 4, level: 'error', text: '"nope!" is not a host name, an IP address or a URL. Enter something like api.example.de.' }],
  notes: ['SmokePing measured with step 300 s and 20 pings per round.'],
  counts: { new: 1, name_taken: 1, address_known: 1 },
}

interface Calls { preview: unknown[]; run: unknown[] }

/** Answers the API; `preview` and `run` may return an error answer instead. */
function serve(o: { preview?: () => Response; run?: () => Response } = {}): Calls {
  const calls: Calls = { preview: [], run: [] }
  vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
    const url = String(input)
    const body = init?.body ? JSON.parse(String(init.body)) : undefined
    if (/\/imports\/preview$/.test(url)) {
      calls.preview.push(body)
      return o.preview ? o.preview() : new Response(JSON.stringify(previewBody), { status: 200 })
    }
    if (/\/imports$/.test(url)) {
      calls.run.push(body)
      return o.run ? o.run() : new Response(JSON.stringify({ createdHosts: 1, createdFolders: 0, failed: [] }), { status: 200 })
    }
    const map: Array<[RegExp, unknown]> = [
      [/\/api\/v1\/status$/, { setupRequired: false, version: '1', language: 'en' }],
      [/\/api\/v1\/session$/, { user: { id: 1, name: 'admin', role: 'admin' } }],
      [/\/api\/v1\/targets$/, { targets, checks }],
      [/\/api\/v1\/settings$/, { settings: [], problems: [] }],
      [/\/api\/v1\/health$/, { health: { checks: 1, maxParallel: 100, late: 0, skipping: 0, utilization: 0.1, problems: [] } }],
      [/\/api\/v1\/alerts/, { active: [], events: [] }],
    ]
    const hit = map.find(([re]) => re.test(url))
    if (!hit) throw new TypeError(`unexpected request ${url}`)
    return new Response(JSON.stringify(hit[1]), { status: 200 })
  })
  return calls
}

const open = async (path = '/import') => {
  history.pushState(null, '', path)
  render(<App />)
  return (await screen.findByLabelText('Hosts')) as HTMLTextAreaElement
}
const type = (box: HTMLTextAreaElement, text: string) => fireEvent.input(box, { target: { value: text } })

describe('import page', () => {
  it('checks the text with the chosen format and shows what was found', async () => {
    const calls = serve()
    const box = await open()
    expect(screen.getByRole('button', { name: 'Check the list' }).hasAttribute('disabled')).toBe(true)
    type(box, 'Offices;Switch;10.1.0.2')
    fireEvent.change(screen.getByLabelText('Format'), { target: { value: 'list' } })
    fireEvent.click(screen.getByRole('button', { name: 'Check the list' }))
    expect(await screen.findByText('Hosts found: 3')).toBeTruthy()
    expect(calls.preview).toEqual([{ text: 'Offices;Switch;10.1.0.2', format: 'list', parentId: 0 }])
    expect(screen.getByText('1 new, 1 with a name that is already in use, 1 with an address that is already monitored.')).toBeTruthy()
    expect(screen.getByText(/SmokePing measured with step 300 s/)).toBeTruthy()
    expect(screen.getByText(/Lines that cannot be imported: 1/)).toBeTruthy()
    expect(screen.getByText(/"nope!" is not a host name/)).toBeTruthy()
    expect(screen.getByText('Address already monitored: Offices / Gateway')).toBeTruthy()
  })

  it('selects the new hosts, keeps used names out and imports only the selection', async () => {
    const calls = serve()
    const box = await open()
    type(box, 'x')
    fireEvent.click(screen.getByRole('button', { name: 'Check the list' }))
    await screen.findByText('Hosts found: 3')
    const sw = screen.getByRole('checkbox', { name: 'Import Switch' }) as HTMLInputElement
    const taken = screen.getByRole('checkbox', { name: 'Import Gateway' }) as HTMLInputElement
    const known = screen.getByRole('checkbox', { name: 'Import Mirror' }) as HTMLInputElement
    expect([sw.checked, taken.checked, known.checked]).toEqual([true, false, false])
    expect(taken.disabled).toBe(true)
    expect(screen.getByRole('button', { name: 'Import selected hosts (1)' })).toBeTruthy()

    fireEvent.click(known)
    fireEvent.click(await screen.findByRole('button', { name: 'Import selected hosts (2)' }))
    expect(await screen.findByText('Hosts imported: 1')).toBeTruthy()
    expect(calls.run).toEqual([{ parentId: 0, entries: [
      { path: ['Offices'], name: 'Switch', address: '10.1.0.2' },
      { path: [], name: 'Mirror', address: '10.1.0.1' },
    ] }])
  })

  it('offers select none and select all that can be created', async () => {
    serve()
    const box = await open()
    type(box, 'x')
    fireEvent.click(screen.getByRole('button', { name: 'Check the list' }))
    await screen.findByText('Hosts found: 3')
    fireEvent.click(screen.getByRole('button', { name: 'Select none' }))
    expect(screen.getByRole('button', { name: 'Import selected hosts (0)' }).hasAttribute('disabled')).toBe(true)
    fireEvent.click(screen.getByRole('button', { name: 'Select all that can be created' }))
    expect(screen.getByRole('button', { name: 'Import selected hosts (2)' })).toBeTruthy()
  })

  it('shows the reason when the server refuses the text and keeps what was typed', async () => {
    serve({ preview: () => new Response(JSON.stringify({ error: { code: 'too_many_entries', message: 'The text holds 6 hosts; one import may hold at most 5.', hint: 'Split the list into several imports, or raise the setting import.max_entries.' } }), { status: 422 }) })
    const box = await open()
    type(box, 'a\nb\nc')
    fireEvent.click(screen.getByRole('button', { name: 'Check the list' }))
    expect(await screen.findByText('The text holds 6 hosts; one import may hold at most 5.')).toBeTruthy()
    expect(screen.getByText(/raise the setting import\.max_entries/)).toBeTruthy()
    expect(box.value).toBe('a\nb\nc')
  })

  it('drops the preview as soon as the text, the format or the destination changes', async () => {
    serve()
    const box = await open()
    type(box, 'x')
    fireEvent.click(screen.getByRole('button', { name: 'Check the list' }))
    await screen.findByText('Hosts found: 3')
    type(box, 'xy')
    expect(screen.queryByText('Hosts found: 3')).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Check the list' }))
    await screen.findByText('Hosts found: 3')
    fireEvent.change(screen.getByLabelText('Import into'), { target: { value: '1' } })
    expect(screen.queryByText('Hosts found: 3')).toBeNull()
  })

  it('sends the chosen destination folder', async () => {
    const calls = serve()
    const box = await open()
    await screen.findByRole('option', { name: 'Offices' })
    fireEvent.change(screen.getByLabelText('Import into'), { target: { value: '1' } })
    type(box, 'x')
    fireEvent.click(screen.getByRole('button', { name: 'Check the list' }))
    await screen.findByText('Hosts found: 3')
    expect((calls.preview[0] as { parentId: number }).parentId).toBe(1)
  })

  it('preselects the folder named in the link', async () => {
    serve()
    await open('/import?folder=1')
    await waitFor(() => expect((screen.getByLabelText('Import into') as HTMLSelectElement).value).toBe('1'))
  })

  it('names the hosts that could not be created', async () => {
    serve({ run: () => new Response(JSON.stringify({ createdHosts: 1, createdFolders: 0, failed: [{ name: 'Switch', message: 'An item named "Switch" already exists in this folder.' }] }), { status: 200 }) })
    const box = await open()
    type(box, 'x')
    fireEvent.click(screen.getByRole('button', { name: 'Check the list' }))
    await screen.findByText('Hosts found: 3')
    fireEvent.click(screen.getByRole('button', { name: 'Import selected hosts (1)' }))
    expect(await screen.findByText(/Hosts that could not be created \(1\):.*Switch: An item named "Switch" already exists/)).toBeTruthy()
  })

  it('loads the text of a file', async () => {
    serve()
    const box = await open()
    const input = document.getElementById('import-file') as HTMLInputElement
    const file = new File(['10.0.0.1\n10.0.0.2\n'], 'hosts.txt', { type: 'text/plain' })
    Object.defineProperty(file, 'text', { value: () => Promise.resolve('10.0.0.1\n10.0.0.2\n') })
    fireEvent.change(input, { target: { files: [file] } })
    await waitFor(() => expect(box.value).toBe('10.0.0.1\n10.0.0.2\n'))
  })
})

describe('ways into the import', () => {
  it('has a link in the sidebar', async () => {
    serve()
    history.pushState(null, '', '/')
    render(<App />)
    fireEvent.click(await screen.findByRole('link', { name: 'Import many hosts' }))
    await waitFor(() => expect(location.pathname).toBe('/import'))
  })

  it('starts from a folder page with that folder', async () => {
    serve()
    history.pushState(null, '', '/targets/1')
    render(<App />)
    await pick('Add', 'Import hosts here')
    await waitFor(() => expect(location.pathname + location.search).toBe('/import?folder=1'))
    expect(within(document.body).getByRole('link', { name: 'Import many hosts' })).toBeTruthy()
  })
})
