import { cleanup, render, screen, within } from '@testing-library/preact'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { App } from './App'
import { ping, prepare, serve } from './test-api'

const json = (body: unknown) => new Response(JSON.stringify(body), { status: 200 })

const warning = {
  message: 'The source address 192.0.2.10 does not belong to this machine.',
  hint: 'Clear the source address or enter an address of this machine.',
}

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  history.pushState(null, '', '/')
})

/** The text the warning of a saved source address shows: what is wrong and what to do. */
const says = (within_: HTMLElement) => {
  const note = within(within_).getByText(warning.message).parentElement as HTMLElement
  expect(note.textContent).toContain(warning.hint)
}

describe('a saved source address of another machine', () => {
  it('is named on its path', async () => {
    prepare('/satellites')
    serve({
      checks: [ping],
      respond: (c) => c.method === 'GET' && /\/api\/v1\/paths$/.test(c.url)
        ? json({ paths: [{ id: 1, name: 'Server', kind: 'server', sourceAddress: '', usage: 1 }, { id: 2, name: 'Uplink B', kind: 'server', sourceAddress: '192.0.2.10', usage: 0, warning }], groups: [] })
        : undefined,
    })
    render(<App />)
    says(await screen.findByRole('listitem', { name: 'Uplink B' }))
    expect(within(screen.getByRole('listitem', { name: 'Server' })).queryByText(warning.message)).toBeNull()
  })

  it('is named on its setting', async () => {
    prepare('/settings')
    serve({
      checks: [ping],
      respond: (c) => c.method === 'GET' && /\/api\/v1\/settings$/.test(c.url)
        ? json({ settings: [{ key: 'probe.icmp.source_address', value: '192.0.2.10', default: '', saved: true, type: 'text', help: 'Where pings leave from.', warning }], problems: [] })
        : undefined,
    })
    render(<App />)
    await screen.findByText('probe.icmp.source_address')
    says(document.body)
  })

  it('is named on the card of its check', async () => {
    prepare('/targets/2?tab=checks')
    serve({ checks: [{ ...ping, settings: { sourceAddress: '192.0.2.10' }, warning }] })
    render(<App />)
    says(await screen.findByRole('article', { name: 'Ping' }))
  })
})
