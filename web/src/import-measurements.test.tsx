import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/preact'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { App } from './App'
import { resultText, spanText } from './pages/ImportMeasurements'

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
  { id: 3, parentId: 1, kind: 'host', name: 'Switch', address: '10.1.0.2' },
]
const checks = [{ id: 20, targetId: 2, kind: 'icmp', stepSeconds: 0, enabled: true }]

interface Upload { url: string; type: string | undefined; size: number }

/** Answers the API: the first file matches the host Gateway, the second matches nothing. */
function serve(o: { upload?: (url: string) => Response } = {}) {
  const matched: unknown[] = []
  const uploads: Upload[] = []
  vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
    const url = String(input)
    if (/\/imports\/rrd\/match$/.test(url)) {
      const body = JSON.parse(String(init?.body))
      matched.push(body)
      return new Response(JSON.stringify({
        matches: body.paths.map((p: string) => (p.endsWith('Gateway.rrd') ? { path: p, targetId: 2, hostPath: 'Offices / Gateway' } : { path: p, targetId: 0 })),
      }), { status: 200 })
    }
    if (/\/imports\/rrd\?/.test(url)) {
      const blob = init?.body as Blob
      uploads.push({ url, type: (init?.headers as Record<string, string>)['Content-Type'], size: blob.size })
      if (o.upload) return o.upload(url)
      return new Response(JSON.stringify({
        targetId: 2, pings: 20, ownSince: null,
        levels: [{ bucketSeconds: 300, found: 288, added: 288, from: '2025-12-06T00:00:00Z', to: '2025-12-07T00:00:00Z' }],
      }), { status: 200 })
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
  return { matched, uploads }
}

function rrdFile(path: string, size = 10): File {
  const f = new File([new Uint8Array(size)], path.split('/').pop() ?? path)
  Object.defineProperty(f, 'webkitRelativePath', { value: path })
  return f
}

const open = async () => {
  history.pushState(null, '', '/import/measurements')
  render(<App />)
  return (await screen.findByLabelText('Choose the folder with the RRD files')) as HTMLInputElement
}
const choose = (input: HTMLInputElement, files: File[]) => {
  Object.defineProperty(input, 'files', { value: files, configurable: true })
  fireEvent.change(input)
}

describe('measurement import page', () => {
  it('matches the files to hosts and imports them one by one', async () => {
    const calls = serve()
    const input = await open()
    choose(input, [rrdFile('smokeping/Offices/Gateway.rrd', 30), rrdFile('smokeping/Offices/Printer.rrd'), rrdFile('smokeping/Offices/notes.txt')])
    expect(await screen.findByText('Files found: 2')).toBeTruthy()
    expect(calls.matched).toEqual([{ paths: ['smokeping/Offices/Gateway.rrd', 'smokeping/Offices/Printer.rrd'] }])
    expect(screen.getByText(/1 ready to import, 1 without a host/)).toBeTruthy()
    expect(screen.getByText(/Files of other kinds that were skipped: 1/)).toBeTruthy()
    const gateway = screen.getByLabelText('Host for smokeping/Offices/Gateway.rrd') as HTMLSelectElement
    const printer = screen.getByLabelText('Host for smokeping/Offices/Printer.rrd') as HTMLSelectElement
    await waitFor(() => expect([gateway.value, printer.value]).toEqual(['2', '0']))

    fireEvent.click(screen.getByRole('button', { name: 'Import measurements (1)' }))
    expect(await screen.findByText(/5 min: 288 new/)).toBeTruthy()
    expect(calls.uploads).toHaveLength(1)
    expect(calls.uploads[0]?.url).toBe('/api/v1/imports/rrd?target=2&file=smokeping%2FOffices%2FGateway.rrd')
    expect(calls.uploads[0]?.type).toBe('application/octet-stream')
    expect(calls.uploads[0]?.size).toBe(30)
    expect(screen.getByText(/Imported: 1, failed: 0/)).toBeTruthy()
  })

  it('imports a file whose host was chosen by hand', async () => {
    const calls = serve()
    const input = await open()
    choose(input, [rrdFile('Offices/Printer.rrd')])
    await screen.findByText('Files found: 1')
    expect(screen.getByRole('button', { name: 'Import measurements (0)' }).hasAttribute('disabled')).toBe(true)
    await screen.findAllByRole('option', { name: 'Offices / Switch' })
    fireEvent.change(screen.getByLabelText('Host for Offices/Printer.rrd'), { target: { value: '3' } })
    fireEvent.click(await screen.findByRole('button', { name: 'Import measurements (1)' }))
    await waitFor(() => expect(calls.uploads).toHaveLength(1))
    expect(calls.uploads[0]?.url).toContain('target=3')
  })

  it('shows the message of the server for a file it refuses and goes on with the others', async () => {
    let n = 0
    const calls = serve({
      upload: () => (++n === 1
        ? new Response(JSON.stringify({ error: { code: 'rrd_unreadable', message: 'The file a/Gateway.rrd cannot be read as an RRDtool file: it is cut off.', hint: 'Copy it again.' } }), { status: 422 })
        : new Response(JSON.stringify({ targetId: 3, pings: 20, ownSince: null, levels: [] }), { status: 200 })),
    })
    const input = await open()
    choose(input, [rrdFile('a/Gateway.rrd'), rrdFile('a/Switch.rrd')])
    await screen.findByText('Files found: 2')
    await screen.findAllByRole('option', { name: 'Offices / Switch' })
    fireEvent.change(screen.getByLabelText('Host for a/Switch.rrd'), { target: { value: '3' } })
    fireEvent.click(await screen.findByRole('button', { name: 'Import measurements (2)' }))
    expect(await screen.findByText(/cannot be read as an RRDtool file: it is cut off. Copy it again./)).toBeTruthy()
    expect(await screen.findByText('The file holds no measurements.')).toBeTruthy()
    expect(calls.uploads).toHaveLength(2)
    expect(screen.getByText(/Imported: 1, failed: 1/)).toBeTruthy()
    const row = screen.getByText('a/Gateway.rrd').closest('tr') as HTMLElement
    expect(within(row).getByLabelText('Host for a/Gateway.rrd')).toBeTruthy()
  })

  it('says what to choose when the selection holds no RRD file', async () => {
    serve()
    const input = await open()
    choose(input, [rrdFile('smokeping/readme.txt')])
    expect(await screen.findByText(/holds no file with the ending .rrd/)).toBeTruthy()
  })

  it('is reachable from the import page', async () => {
    serve()
    history.pushState(null, '', '/import')
    render(<App />)
    fireEvent.click(await screen.findByRole('link', { name: 'Import the old measurements of SmokePing (RRD files)' }))
    expect(await screen.findByRole('heading', { name: 'Import SmokePing measurements' })).toBeTruthy()
  })
})

describe('texts about an imported file', () => {
  it('names the width of a level in the largest fitting unit', () => {
    expect([spanText(300), spanText(1800), spanText(3600), spanText(43200), spanText(86400), spanText(302400)]).toEqual(['5 min', '30 min', '1 h', '12 h', '1 d', '3.5 d'])
  })

  it('explains an import that added nothing', () => {
    const level = { bucketSeconds: 300, found: 5, added: 0, from: '', to: '' }
    expect(resultText({ targetId: 1, pings: 20, ownSince: null, levels: [level] })).toMatch(/Nothing new/)
    expect(resultText({ targetId: 1, pings: 20, ownSince: null, levels: [{ ...level, found: 0 }] })).toBe('The file holds no measurements.')
  })
})
