import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/preact'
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
    expect(screen.getByText('Measuring falls behind.')).toBeTruthy()
    expect(screen.getByRole('link', { name: 'Open settings' }).getAttribute('href')).toBe('/settings')
  })
  it('shows nothing while measuring keeps up', async () => {
    routes(signedIn({ checks: 3, maxParallel: 100, late: 0, skipping: 0, utilization: 0.1, problems: [] }))
    render(<App />)
    await screen.findByText('Nothing is monitored yet.')
    expect(screen.queryByText('Measuring falls behind.')).toBeNull()
  })
  it('keeps working when the health request fails', async () => {
    const r = signedIn({})
    routes({ ...r, 'GET /api/v1/health': json(500, { error: { code: 'x', message: 'broken', hint: '' } }) })
    render(<App />)
    expect(await screen.findByText('Nothing is monitored yet.')).toBeTruthy()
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
    expect(screen.getByRole('link', { name: /Switch/ }).querySelector('[aria-label="Check reports a problem"]')).toBeTruthy()
  })
  it('says so when nothing is monitored', () => {
    render(<Tree targets={[]} checks={[]} selected={0} />)
    expect(screen.getByText('Nothing is monitored yet.')).toBeTruthy()
  })
})
