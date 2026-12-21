import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/preact'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { App } from './App'
import { answer, pick, ping, prepare, serve, type Call } from './test-api'

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status })

const server = { id: 1, name: 'Server', kind: 'server', sourceAddress: '', usage: 1 }
const seen = '2026-12-16T03:00:00Z'
const office = { id: 3, name: 'Office', kind: 'agent', sourceAddress: '', usage: 1, hasToken: true, lastSeen: seen, agentVersion: '0.16.0' }
const setup = {
  server: 'https://spng.example.org',
  install: 'sudo spng agent install --server https://spng.example.org --token spng_secret',
  docker: 'docker run … -e SPNG_AGENT_TOKEN=spng_secret … satellite run',
  downloads: [
    { os: 'linux', arch: 'amd64', command: 'curl -fLO https://example.org/linux_amd64.tar.gz … --token spng_secret' },
    { os: 'linux', arch: 'arm64', command: 'curl -fLO https://example.org/linux_arm64.tar.gz … --token spng_secret' },
    { os: 'windows', arch: 'amd64', command: 'Invoke-WebRequest https://example.org/windows_amd64.zip … --token spng_secret' },
  ],
}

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

beforeEach(() => prepare('/satellites'))
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  history.pushState(null, '', '/')
})

describe('satellites on the page Satellites', () => {
  it('adds a satellite and shows the commands for the system of the other machine', async () => {
    const paths: Array<Record<string, unknown>> = [server]
    const calls = serveAgents(paths, (c) => {
      if (c.method === 'POST' && /\/api\/v1\/paths$/.test(c.url)) paths.push({ id: 4, kind: 'agent', name: 'Office', sourceAddress: '', usage: 0, hasToken: true })
      return undefined
    })
    render(<App />)
    fireEvent.click((await screen.findAllByRole('button', { name: 'Add satellite' }))[0]!)
    const form = await screen.findByRole('form', { name: 'Add satellite' })
    fireEvent.input(within(form).getByLabelText('Name'), { target: { value: 'Office' } })
    fireEvent.click(within(form).getByRole('button', { name: 'Add satellite' }))
    const panel = await screen.findByRole('region', { name: 'Set up the satellite Office' })
    expect(calls.find((c) => c.method === 'POST' && c.url.endsWith('/api/v1/paths'))?.body).toEqual({ name: 'Office', kind: 'agent' })
    expect(panel.textContent).toContain('shown only now')
    expect(panel.textContent).toContain(setup.downloads[0]!.command)

    fireEvent.click(within(panel).getByRole('button', { name: 'ARM (Raspberry Pi)' }))
    expect(panel.textContent).toContain(setup.downloads[1]!.command)
    const write = vi.fn().mockResolvedValue(undefined)
    vi.stubGlobal('navigator', { ...navigator, clipboard: { writeText: write } })
    fireEvent.click(within(panel).getByRole('button', { name: 'Copy the commands' }))
    await waitFor(() => expect(write).toHaveBeenCalledWith(setup.downloads[1]!.command))
    expect(panel.textContent).toContain('Copied.')

    fireEvent.click(within(panel).getByRole('button', { name: 'Windows' }))
    expect(panel.textContent).toContain(setup.downloads[2]!.command)
    fireEvent.click(within(panel).getByRole('button', { name: 'Docker' }))
    expect(panel.textContent).toContain(setup.docker)
    fireEvent.click(within(panel).getByRole('button', { name: 'OPNsense' }))
    expect(panel.textContent).toContain(setup.server)
    expect(panel.textContent).toContain('os-spng-agent')

    fireEvent.click(within(panel).getByRole('button', { name: 'Done, hide the commands' }))
    expect(screen.queryByText(/spng_secret/)).toBeNull()
    const card = screen.getByRole('listitem', { name: 'Office' })
    expect(within(card).getByRole('button', { name: 'Show setup commands' })).toBeTruthy()
    expect(card.textContent).toContain('Waiting for the first contact.')
  })

  it('ticks a folder or host for a connected satellite that measures nothing yet', async () => {
    const calls = serveAgents([server, { ...office, usage: 0 }], (c) => (c.method === 'PATCH' && /\/api\/v1\/targets\/2$/.test(c.url) ? json({ target: {} }) : undefined))
    render(<App />)
    const card = await screen.findByRole('listitem', { name: 'Office' })
    expect(within(card).getByRole('listitem', { name: 'Step 2, done: Connected to this server' })).toBeTruthy()
    expect(within(card).getByRole('listitem', { name: 'Step 3, open: Choose what it measures' }).textContent).toContain('measures nothing until')
    fireEvent.click(within(card).getByRole('button', { name: 'Choose hosts and folders' }))
    const sheet = await screen.findByRole('dialog', { name: 'What Office measures' })
    fireEvent.click(within(sheet).getByRole('checkbox', { name: 'router' }))
    await waitFor(() => expect(calls.some((c) => c.method === 'PATCH' && c.url.endsWith('/targets/2'))).toBe(true))
    expect(calls.find((c) => c.method === 'PATCH')?.body).toEqual({ selection: { paths: [1, 3], groups: [] } })
  })

  it('keeps /paths and /agents working as the old addresses of the page', async () => {
    history.pushState(null, '', '/paths')
    serveAgents([server, office])
    render(<App />)
    await screen.findByRole('listitem', { name: 'Office' })
    await waitFor(() => expect(location.pathname).toBe('/satellites'))
  })

  it('shows the contact, version and problem of a satellite', async () => {
    serveAgents([server, { ...office, offline: true, agentProblem: 'The clock of the satellite Office is off by 40s.' }])
    render(<App />)
    const row = await screen.findByRole('listitem', { name: 'Office' })
    expect(row.textContent).toContain('Offline')
    expect(row.textContent).toContain('Version 0.16.0')
    expect(row.textContent).toContain('The clock of the satellite Office is off by 40s.')
    expect(row.textContent).toContain(`Last contact ${new Date(seen).toLocaleString()}`)
  })

  it('says when a satellite has no token or never called in', async () => {
    serveAgents([server, { ...office, hasToken: false, lastSeen: undefined }, { ...office, id: 5, name: 'Lab', lastSeen: undefined }])
    render(<App />)
    expect((await screen.findByRole('listitem', { name: 'Office' })).textContent).toContain('No token: no satellite can measure this place.')
    const lab = screen.getByRole('listitem', { name: 'Lab' })
    expect(lab.textContent).toContain('Not connected yet')
    expect(lab.textContent).toContain('spng satellite check')
  })

  it('switches checks with credentials on for a satellite', async () => {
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
    expect((await screen.findByRole('region', { name: 'Set up the satellite Office' })).textContent).toContain('spng_secret')
    await pick('More actions for Office', 'Revoke token')
    await answer(true)
    await waitFor(() => expect(calls.some((c) => c.method === 'DELETE' && c.url.endsWith('/paths/3/token'))).toBe(true))
  })
})
