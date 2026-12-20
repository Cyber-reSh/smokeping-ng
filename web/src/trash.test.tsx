import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/preact'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { App } from './App'
import { answer, ping, prepare, serve, type Call } from './test-api'

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status })

const entries = [
  { kind: 'folder', id: 5, name: 'Office', deletedAt: '2026-12-20T10:00:00Z', location: [], folders: 1, hosts: 2, checks: 3 },
  { kind: 'host', id: 8, name: 'switch', address: '192.0.2.8', deletedAt: '2026-12-19T10:00:00Z', location: ['Office'], blockedBy: 'Office' },
  { kind: 'check', id: 9, name: 'HTTPS /health', deletedAt: '2026-12-18T10:00:00Z', location: ['Core', 'router'] },
]

function serveTrash(answerOwn?: (c: Call) => Response | undefined) {
  return serve({
    checks: [ping],
    respond: (c) => {
      const own = answerOwn?.(c)
      if (own) return own
      if (c.method === 'GET' && /\/api\/v1\/trash$/.test(c.url)) return json({ entries, keepDays: 0 })
      if (c.method === 'POST' && /\/trash\/targets\/\d+\/restore$/.test(c.url)) return json({ target: { id: 5, name: 'Office (2)' } })
      if (c.method === 'POST' && /\/trash\/checks\/\d+\/restore$/.test(c.url)) return json({ check: {} })
      if (c.method === 'DELETE' && /\/trash\/(targets|checks)\/\d+$/.test(c.url)) return new Response(null, { status: 204 })
      if (c.method === 'DELETE' && /\/api\/v1\/trash$/.test(c.url)) return json({ removed: 3 })
      return undefined
    },
  })
}

beforeEach(() => prepare('/trash'))
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  history.pushState(null, '', '/')
})

describe('the trash', () => {
  it('lists what was deleted, where it was and what comes back with it', async () => {
    serveTrash()
    render(<App />)
    const folder = await screen.findByRole('listitem', { name: 'Office' })
    expect(folder.textContent).toContain('Folder · 1 folder inside · 2 hosts · 3 checks')
    expect(folder.textContent).toContain('Was in: Top level')
    expect(screen.getByRole('listitem', { name: 'HTTPS /health' }).textContent).toContain('Was in: Core / router')
    const blocked = screen.getByRole('listitem', { name: 'switch' })
    expect(blocked.textContent).toContain('"Office" is in the trash too. Restore it first.')
    expect(within(blocked).getByRole('button', { name: 'Restore' })).toHaveProperty('disabled', true)
    expect(document.body.textContent).toContain('Entries stay until you delete them.')
  })

  it('restores an entry and says when it got another name', async () => {
    const calls = serveTrash()
    render(<App />)
    fireEvent.click(within(await screen.findByRole('listitem', { name: 'Office' })).getByRole('button', { name: 'Restore' }))
    await waitFor(() => expect(calls.some((c) => c.method === 'POST' && c.url.endsWith('/trash/targets/5/restore'))).toBe(true))
    expect(await screen.findByText('"Office" is restored as "Office (2)", because the name is taken.')).toBeTruthy()
  })

  it('asks before it deletes for good and before it empties the trash', async () => {
    const calls = serveTrash()
    render(<App />)
    fireEvent.click(within(await screen.findByRole('listitem', { name: 'HTTPS /health' })).getByRole('button', { name: 'Delete for good' }))
    expect((await screen.findByRole('dialog')).textContent).toContain('cannot be undone')
    expect(calls.some((c) => c.method === 'DELETE')).toBe(false)
    await answer(true)
    await waitFor(() => expect(calls.some((c) => c.method === 'DELETE' && c.url.endsWith('/trash/checks/9'))).toBe(true))

    fireEvent.click(screen.getByRole('button', { name: 'Empty trash' }))
    expect((await screen.findByRole('dialog')).textContent).toContain('3 entries')
    await answer(true)
    await waitFor(() => expect(calls.some((c) => c.method === 'DELETE' && /\/api\/v1\/trash$/.test(c.url))).toBe(true))
  })
})
