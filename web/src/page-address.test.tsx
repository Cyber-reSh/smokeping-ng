import { cleanup, render, screen, waitFor } from '@testing-library/preact'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { App } from './App'
import { PageHeader } from './ui/Page'

const json = (body: unknown) => new Response(JSON.stringify(body), { status: 200 })
const answers: Record<string, unknown> = {
  '/api/v1/status': { setupRequired: false, version: '1', language: 'en' },
  '/api/v1/session': { user: { id: 1, name: 'admin', role: 'admin' } },
  '/api/v1/targets': { targets: [{ id: 2, publicId: 'h7k2m9qx4t', parentId: 0, kind: 'host', name: 'Fiber', address: '192.0.2.1' }], checks: [] },
  '/api/v1/settings': { settings: [], problems: [] },
  '/api/v1/health': { health: { problems: [] } },
  '/api/v1/alerts/active': { alerts: [] },
}
const open = (path: string) => {
  history.replaceState(null, '', path)
  vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
    const address = String(input).split('?')[0]!
    return address in answers ? json(answers[address]) : json({})
  })
  render(<App />)
}

beforeEach(() => { document.title = 'Smokeping-ng' })
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  history.replaceState(null, '', '/')
})

describe('the title of the browser tab', () => {
  it('names the page before the product', () => {
    render(<PageHeader title="Alarms" />)
    expect(document.title).toBe('Alarms · Smokeping-ng')
  })

  it('follows the page when its title changes', () => {
    const { rerender } = render(<PageHeader title="Fiber" />)
    rerender(<PageHeader title="LTE" />)
    expect(document.title).toBe('LTE · Smokeping-ng')
  })
})

describe('an address that leads nowhere', () => {
  it('says so and offers the way to the overview', async () => {
    open('/does/not/exist')
    expect(await screen.findByRole('heading', { level: 1, name: 'Page not found' })).toBeTruthy()
    expect(screen.getByText(/\/does\/not\/exist/)).toBeTruthy()
    expect(screen.getByRole('link', { name: 'To the overview' }).getAttribute('href')).toBe('/')
    expect(screen.queryByRole('heading', { level: 1, name: 'Overview' })).toBeNull()
    await waitFor(() => expect(document.title).toBe('Page not found · Smokeping-ng'))
  })

  it('still shows the overview on the start address', async () => {
    open('/')
    await waitFor(() => expect(screen.getByRole('heading', { level: 1 }).textContent).toBe('Overview'))
    expect(screen.queryByText('Page not found')).toBeNull()
  })
})
