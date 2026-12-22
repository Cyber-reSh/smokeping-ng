import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/preact'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { App } from './App'
import { Tree } from './components/Tree'

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

function routes(map: Record<string, () => Response>) {
  return vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
    const key = `${init?.method ?? 'GET'} ${String(input)}`
    const handler = map[key]
    if (!handler) throw new TypeError(`unexpected request ${key}`)
    return handler()
  })
}
const json = (status: number, body: unknown) => () => new Response(JSON.stringify(body), { status })

describe('first start', () => {
  it('shows the setup form and explains a wrong setup code', async () => {
    routes({
      'GET /api/v1/status': json(200, { setupRequired: true, version: '1', language: 'en' }),
      'POST /api/v1/setup': json(403, { error: { code: 'bad_setup_code', message: 'The setup code is not correct.', hint: 'Run spng setup-code on the server.' } }),
    })
    render(<App />)
    await screen.findByText('Set up Smokeping-ng')
    fireEvent.input(screen.getByLabelText('Setup code'), { target: { value: 'AAAA' } })
    fireEvent.input(screen.getByLabelText('Password'), { target: { value: 'a long enough password' } })
    fireEvent.submit(screen.getByRole('button', { name: 'Create account' }).closest('form') as HTMLFormElement)
    expect(await screen.findByText('The setup code is not correct.')).toBeTruthy()
    expect(screen.getByRole('alert').textContent).toContain('spng setup-code')
  })
})

describe('sign in', () => {
  it('shows the sign-in page when no session exists', async () => {
    routes({
      'GET /api/v1/status': json(200, { setupRequired: false, version: '1', language: 'en' }),
      'GET /api/v1/session': json(401, { error: { code: 'unauthenticated', message: 'Please sign in.', hint: '' } }),
    })
    render(<App />)
    expect(await screen.findByRole('heading', { name: 'Sign in' })).toBeTruthy()
  })
  it('says that the server does not answer instead of asking for the password again', async () => {
    routes({
      'GET /api/v1/status': json(200, { setupRequired: false, version: '1', language: 'en' }),
      'GET /api/v1/session': () => new Response('<html>Bad gateway</html>', { status: 502 }),
    })
    render(<App />)
    await waitFor(() => expect(screen.getByRole('alert').textContent).toContain('does not answer'))
    expect(screen.queryByRole('heading', { name: 'Sign in' })).toBeNull()
  })
  it('explains an unreachable server in plain words', async () => {
    vi.spyOn(globalThis, 'fetch').mockRejectedValue(new TypeError('Failed to fetch'))
    render(<App />)
    await waitFor(() => expect(screen.getByRole('alert').textContent).toContain('cannot be reached'))
    expect(screen.getByRole('button', { name: 'Reload' })).toBeTruthy()
  })
})

describe('measuring notice', () => {
  const signedIn = (health: unknown) => ({
    'GET /api/v1/status': json(200, { setupRequired: false, version: '1', language: 'en' }),
    'GET /api/v1/session': json(200, { user: { id: 1, name: 'admin', role: 'admin' } }),
    'GET /api/v1/targets': json(200, { targets: [], checks: [] }),
    'GET /api/v1/settings': json(200, { settings: [], problems: [] }),
    'GET /api/v1/health': json(200, { health: health }),
  })
  it('warns with the reason and a link to the settings when measuring falls behind', async () => {
    routes(signedIn({ checks: 3, maxParallel: 100, late: 2, skipping: 0, utilization: 0.4, problems: ['2 of 3 checks started late. Raise check.max_parallel.'] }))
    render(<App />)
    expect(await screen.findByText(/2 of 3 checks started late/)).toBeTruthy()
    expect(screen.getByText('The server reports a problem.')).toBeTruthy()
    expect(screen.getByRole('link', { name: 'Open settings' }).getAttribute('href')).toBe('/settings')
  })
  it('shows nothing while measuring keeps up', async () => {
    routes(signedIn({ checks: 3, maxParallel: 100, late: 0, skipping: 0, utilization: 0.1, problems: [] }))
    render(<App />)
    await screen.findByText('Nothing is monitored yet.')
    expect(screen.queryByText('The server reports a problem.')).toBeNull()
  })
  it('keeps working when the health request fails', async () => {
    const r = signedIn({})
    routes({ ...r, 'GET /api/v1/health': json(500, { error: { code: 'x', message: 'broken', hint: '' } }) })
    render(<App />)
    expect(await screen.findByText('Nothing is monitored yet.')).toBeTruthy()
  })
})

describe('notice of an old display', () => {
  const signedIn = {
    'GET /api/v1/status': json(200, { setupRequired: false, version: '1', language: 'en' }),
    'GET /api/v1/session': json(200, { user: { id: 1, name: 'admin', role: 'admin' } }),
    'GET /api/v1/targets': json(200, { targets: [], checks: [] }),
    'GET /api/v1/settings': json(200, { settings: [], problems: [] }),
    'GET /api/v1/health': json(200, { health: { problems: [] } }),
  }
  it('says in the page since when it shows an old state while the server does not answer, and recovers', async () => {
    const fetching = routes(signedIn)
    render(<App />)
    await screen.findByText('Nothing is monitored yet.')
    expect(screen.queryByRole('alert')).toBeNull()

    fetching.mockRejectedValue(new TypeError('Failed to fetch'))
    window.dispatchEvent(new Event('offline'))
    const notice = await screen.findByRole('alert')
    expect(notice.textContent).toContain('Smokeping-ng cannot be reached.')
    expect(notice.textContent).toMatch(/This page shows the state of \d/)
    // The notice stands in the content, which a phone shows, and the list is still there.
    expect(document.getElementById('main')!.contains(notice)).toBe(true)
    expect(document.getElementById('sidebar')!.contains(notice)).toBe(false)
    expect(screen.getByText('Nothing is monitored yet.')).toBeTruthy()

    routes(signedIn)
    fireEvent.click(within(notice).getByRole('button', { name: 'Try now' }))
    await waitFor(() => expect(screen.queryByRole('alert')).toBeNull())
  })
  it('names the problems of the server without calling each one a measuring problem', async () => {
    routes({ ...signedIn, 'GET /api/v1/health': json(200, { health: { problems: ['The copy of the database failed: the disk is full.'] } }) })
    render(<App />)
    const text = await screen.findByText(/The copy of the database failed/)
    expect(text.closest('[role=status]')!.textContent).toContain('The server reports a problem.')
  })
})

describe('Tree', () => {
  const targets = [
    { id: 1, parentId: 0, kind: 'folder' as const, name: 'Core', address: '' },
    { id: 2, parentId: 1, kind: 'host' as const, name: 'Router', address: '10.0.0.1' },
    { id: 3, parentId: 1, kind: 'host' as const, name: 'Switch', address: '10.0.0.2' },
  ]
  it('lists hosts inside their folder and marks the failing one', () => {
    render(<Tree targets={targets} checks={[{ id: 9, targetId: 3, kind: 'icmp', stepSeconds: 0, enabled: true, label: 'Ping', lastError: 'no permission' }]} selected={2} />)
    expect(screen.getByRole('link', { name: /Router/ }).getAttribute('aria-current')).toBe('page')
    expect(screen.getByRole('link', { name: /Switch/ }).querySelector('[aria-label="Cannot measure: no permission"]')).toBeTruthy()
  })
  it('says so when nothing is monitored', () => {
    render(<Tree targets={[]} checks={[]} selected={0} />)
    expect(screen.getByText('Nothing is monitored yet.')).toBeTruthy()
  })
})

describe('adding an endpoint', () => {
  const proposals = [
    { kind: 'icmp', stepSeconds: 30, label: 'Ping' },
    { kind: 'tcp', stepSeconds: 30, label: 'TCP 22', settings: { port: 22 } },
    { kind: 'http', stepSeconds: 30, label: 'HTTPS /', settings: { scheme: 'https', port: 443 } },
  ]
  const suggestion = (checks: unknown[], notes: string[] = []) => ({ name: 'example.org', host: 'example.org', addresses: ['192.0.2.1'], reachable: true, checks, notes })

  /** Serves the signed-in application; the body of the request that creates the host is collected in `created`. */
  function serveAdd(found: unknown) {
    const created: unknown[] = []
    vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
      const key = `${init?.method ?? 'GET'} ${String(input)}`
      const map: Record<string, unknown> = {
        'GET /api/v1/status': { setupRequired: false, version: '1', language: 'en' },
        'GET /api/v1/session': { user: { id: 1, name: 'admin', role: 'admin' } },
        'GET /api/v1/targets': { targets: [], checks: [] },
        'GET /api/v1/settings': { settings: [], problems: [] },
        'GET /api/v1/health': { health: { checks: 0, maxParallel: 100, late: 0, skipping: 0, utilization: 0, problems: [] } },
        'GET /api/v1/alerts?limit=1': { active: [], events: [] },
        'POST /api/v1/detect': found,
        'POST /api/v1/targets': { target: { id: 5, parentId: 0, kind: 'host', name: 'example.org', address: 'example.org' }, checks: [] },
      }
      if (key === 'POST /api/v1/targets') created.push(JSON.parse(String(init?.body)))
      if (!(key in map)) throw new TypeError(`unexpected request ${key}`)
      return new Response(JSON.stringify(map[key]), { status: key === 'POST /api/v1/targets' ? 201 : 200 })
    })
    return created
  }
  const open = async () => {
    vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} unobserve() {} })
    vi.stubGlobal('matchMedia', () => ({ matches: false, addEventListener() {}, removeEventListener() {} }))
    HTMLDialogElement.prototype.showModal = function () { this.setAttribute('open', '') }
    HTMLDialogElement.prototype.close = function () { this.removeAttribute('open') }
    render(<App />)
    fireEvent.click((await screen.findAllByRole('button', { name: 'Add endpoint' }))[0] as HTMLElement)
    const dialog = await screen.findByRole('dialog')
    fireEvent.input(within(dialog).getByLabelText(/Address, host name or URL/), { target: { value: 'example.org' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Check address' }))
    return dialog
  }

  it('lists the proposed checks with ticks and sends the ticked ones', async () => {
    const created = serveAdd(suggestion(proposals))
    const dialog = await open()
    const ping = await within(dialog).findByRole('checkbox', { name: 'Ping' }) as HTMLInputElement
    const tcp = within(dialog).getByRole('checkbox', { name: 'TCP 22' }) as HTMLInputElement
    const web = within(dialog).getByRole('checkbox', { name: 'HTTPS /' }) as HTMLInputElement
    expect([ping.checked, tcp.checked, web.checked]).toEqual([true, true, true])
    fireEvent.click(tcp)
    fireEvent.click(within(dialog).getByRole('button', { name: 'Add endpoint' }))
    await waitFor(() => expect(created).toHaveLength(1))
    expect(created[0]).toMatchObject({
      kind: 'host', address: 'example.org',
      checks: [{ kind: 'icmp', stepSeconds: 30 }, { kind: 'http', stepSeconds: 30, settings: { scheme: 'https', port: 443 } }],
    })
    expect((created[0] as { checks: unknown[] }).checks).toHaveLength(2)
  })

  it('an address that answers only on a port still offers the checks', async () => {
    serveAdd(suggestion([proposals[0], proposals[2]], ['The host does not answer pings, but port 443 is open.']))
    const dialog = await open()
    expect(await within(dialog).findByText('The host does not answer pings, but port 443 is open.')).toBeTruthy()
    expect(within(dialog).getByRole('checkbox', { name: 'HTTPS /' })).toBeTruthy()
    expect(within(dialog).getByRole('checkbox', { name: 'Ping' })).toBeTruthy()
  })

  it('asks for at least one tick before it adds the host', async () => {
    const created = serveAdd(suggestion([proposals[0]]))
    const dialog = await open()
    fireEvent.click(await within(dialog).findByRole('checkbox', { name: 'Ping' }))
    const add = within(dialog).getByRole('button', { name: 'Add endpoint' }) as HTMLButtonElement
    expect(add.disabled).toBe(true)
    expect(within(dialog).getByText('Tick at least one check to measure.')).toBeTruthy()
    expect(created).toEqual([])
  })

  it('starts with every check ticked again for the next address', async () => {
    serveAdd(suggestion(proposals))
    const dialog = await open()
    fireEvent.click(await within(dialog).findByRole('checkbox', { name: 'TCP 22' }))
    fireEvent.input(within(dialog).getByLabelText(/Address, host name or URL/), { target: { value: 'other.example.org' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Check address' }))
    const tcp = await within(dialog).findByRole('checkbox', { name: 'TCP 22' }) as HTMLInputElement
    expect(tcp.checked).toBe(true)
  })
})
