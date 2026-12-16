import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/preact'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { App } from './App'
import { answer, pick, ping, prepare, serve, type Call } from './test-api'

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status })

const server = { id: 1, name: 'Server', kind: 'server', sourceAddress: '', usage: 1 }
const seen = '2026-12-16T03:00:00Z'
const office = { id: 3, name: 'Office', kind: 'agent', sourceAddress: '', usage: 1, hasToken: true, lastSeen: seen, agentVersion: '0.16.0' }
const setup = { install: 'sudo spng agent install --server https://spng.example.org --token spng_secret', docker: 'docker run … -e SPNG_AGENT_TOKEN=spng_secret … agent run' }

function serveAgents(paths: Array<Record<string, unknown>>, answer?: (c: Call) => Response | undefined) {
  return serve({
    checks: [ping],
    respond: (c) => {
      const own = answer?.(c)
      if (own) return own
      if (c.method === 'GET' && /\/api\/v1\/paths$/.test(c.url)) return json({ paths, groups: [] })
      if (c.method === 'POST' && /\/api\/v1\/paths$/.test(c.url)) return json({ path: { id: 4, sourceAddress: '', usage: 0, hasToken: true, ...c.body }, token: 'spng_secret', setup }, 201)
      if (c.method === 'POST' && /\/api\/v1\/paths\/\d+\/token$/.test(c.url)) return json({ path: office, token: 'spng_secret', setup })
      if (c.method === 'DELETE' && /\/api\/v1\/paths\/\d+\/token$/.test(c.url)) return new Response(null, { status: 204 })
      if (c.method === 'PATCH' && /\/api\/v1\/paths\/\d+$/.test(c.url)) return json({ path: { ...office, ...c.body } })
      return undefined
    },
  })
}

beforeEach(() => prepare('/paths'))
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  history.pushState(null, '', '/')
})

describe('agents on the paths page', () => {
  it('adds an agent and shows its token once with the commands', async () => {
    const calls = serveAgents([server])
    render(<App />)
    fireEvent.click(await screen.findByRole('button', { name: 'Add path' }))
    const form = await screen.findByRole('form', { name: 'Add path' })
    fireEvent.click(within(form).getByLabelText('Agent at another place'))
    expect(within(form).queryByLabelText('Source address')).toBeNull()
    expect(within(form).queryByRole('button', { name: 'Test path' })).toBeNull()
    fireEvent.input(within(form).getByLabelText('Name'), { target: { value: 'Office' } })
    fireEvent.click(within(form).getByRole('button', { name: 'Add path' }))
    const panel = await screen.findByRole('region', { name: 'Set up the agent Office' })
    expect(calls.find((c) => c.method === 'POST' && c.url.endsWith('/api/v1/paths'))?.body).toEqual({ name: 'Office', kind: 'agent' })
    expect(panel.textContent).toContain('spng_secret')
    expect(panel.textContent).toContain(setup.install)
    expect(panel.textContent).toContain(setup.docker)
    expect(panel.textContent).toContain('shown only now')
    const write = vi.fn().mockResolvedValue(undefined)
    vi.stubGlobal('navigator', { ...navigator, clipboard: { writeText: write } })
    fireEvent.click(within(panel).getByRole('button', { name: 'Copy the install command' }))
    await waitFor(() => expect(write).toHaveBeenCalledWith(setup.install))
    expect(panel.textContent).toContain('Copied.')
    fireEvent.click(within(panel).getByRole('button', { name: 'Done' }))
    expect(screen.queryByText(/spng_secret/)).toBeNull()
  })

  it('shows the contact, version and problem of an agent', async () => {
    serveAgents([server, { ...office, offline: true, agentProblem: 'The clock of the agent Office is off by 40s.' }])
    render(<App />)
    const row = await screen.findByRole('listitem', { name: 'Office' })
    expect(row.textContent).toContain('Offline')
    expect(row.textContent).toContain('Version 0.16.0')
    expect(row.textContent).toContain('The clock of the agent Office is off by 40s.')
    expect(row.textContent).toContain(`Last contact ${new Date(seen).toLocaleString()}`)
  })

  it('says when an agent has no token or never called in', async () => {
    serveAgents([server, { ...office, hasToken: false, lastSeen: undefined }, { ...office, id: 5, name: 'Lab', lastSeen: undefined }])
    render(<App />)
    expect((await screen.findByRole('listitem', { name: 'Office' })).textContent).toContain('No token: no agent can measure this path.')
    expect(screen.getByRole('listitem', { name: 'Lab' }).textContent).toContain('Has not called in yet.')
  })

  it('switches checks with credentials on for an agent', async () => {
    const calls = serveAgents([server, office])
    render(<App />)
    const row = await screen.findByRole('listitem', { name: 'Office' })
    fireEvent.click(within(row).getByRole('switch', { name: 'May run checks with credentials' }))
    await waitFor(() => expect(calls.some((c) => c.method === 'PATCH')).toBe(true))
    expect(calls.find((c) => c.method === 'PATCH')?.body).toEqual({ allowCredentials: true })
  })

  it('issues a new token and revokes it after asking', async () => {
    const calls = serveAgents([server, office])
    render(<App />)
    await screen.findByRole('listitem', { name: 'Office' })
    await pick('More actions for Office', 'Issue a new token')
    expect((await screen.findByRole('dialog')).textContent).toContain('stops working')
    await answer(true)
    expect((await screen.findByRole('region', { name: 'Set up the agent Office' })).textContent).toContain('spng_secret')
    await pick('More actions for Office', 'Revoke token')
    await answer(true)
    await waitFor(() => expect(calls.some((c) => c.method === 'DELETE' && c.url.endsWith('/paths/3/token'))).toBe(true))
  })
})
