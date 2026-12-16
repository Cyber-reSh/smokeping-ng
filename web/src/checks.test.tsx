import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/preact'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { App } from './App'
import { answer, https, pick, ping, prepare, serve, tcp } from './test-api'

beforeEach(() => prepare('/targets/2?tab=checks'))
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  history.pushState(null, '', '/')
})

const card = async (label: string) => (await screen.findByRole('article', { name: label })) as HTMLElement

describe('the check cards of a host', () => {
  it('shows one card per check with its label', async () => {
    serve({ checks: [ping, tcp, https] })
    render(<App />)
    for (const label of ['Ping', 'TCP 22', 'HTTPS /health']) expect(await card(label)).toBeTruthy()
    expect(screen.getAllByRole('article')).toHaveLength(3)
  })

  it('says that a check runs, and which one is shown in the big graph', async () => {
    serve({ checks: [ping, tcp] })
    render(<App />)
    expect(within(await card('Ping')).getByText('Running')).toBeTruthy()
    expect(within(await card('Ping')).getByText('Shown in the graph')).toBeTruthy()
    expect(within(await card('TCP 22')).queryByText('Shown in the graph')).toBeNull()
  })

  it('marks a failing check with its last error', async () => {
    serve({ checks: [ping, { ...tcp, note: 'Connection refused: nothing listens on port 22.' }] })
    render(<App />)
    const c = await card('TCP 22')
    expect(within(c).getByText('Connection refused: nothing listens on port 22.')).toBeTruthy()
    expect(within(c).getByText('Cannot measure')).toBeTruthy()
    expect(c.querySelector('[data-state="error"]')).toBeTruthy()
  })

  it('shows an alarm of the check', async () => {
    serve({ checks: [ping, tcp], alarms: [{ ruleId: 1, checkId: 8, ruleName: 'Down', targetId: 2, targetName: 'router', since: '2026-12-15T10:00:00Z', value: 100, message: 'Loss is 100 %.' }] })
    render(<App />)
    expect(await within(await card('TCP 22')).findByText('Alarm')).toBeTruthy()
    expect(within(await card('Ping')).getByText('Running')).toBeTruthy()
  })

  it('shows the certificate expiry and warns when it is near', async () => {
    const soon = new Date(Date.now() + 3 * 86400e3).toISOString()
    const later = new Date(Date.now() + 90 * 86400e3).toISOString()
    serve({ checks: [ping, { ...https, certExpires: soon }, { ...https, id: 10, label: 'HTTPS /late', certExpires: later }] })
    render(<App />)
    const near = within(await card('HTTPS /health')).getByText(/Certificate expires/)
    await waitFor(() => expect(near.className).toContain('warn'))
    expect(within(await card('HTTPS /late')).getByText(/Certificate expires/).className).not.toContain('warn')
  })

  it('opens the graph of a check by its card', async () => {
    const calls = serve({ checks: [ping, tcp] })
    render(<App />)
    const c = await card('TCP 22')
    fireEvent.click(within(c).getByRole('button', { name: 'Show the graph of TCP 22' }))
    await waitFor(() => expect(location.search).toBe('?check=8'))
    await waitFor(() => expect(calls.some((x) => /\/series\?/.test(x.url) && x.url.includes('check=8') && x.url.includes('max_points=1024'))).toBe(true))
    fireEvent.click(screen.getByRole('tab', { name: /Checks/ }))
    expect(within(await card('TCP 22')).getByText('Shown in the graph')).toBeTruthy()
  })

  it('shows the graph of the check named in the address', async () => {
    prepare('/targets/2?check=8')
    const calls = serve({ checks: [ping, tcp] })
    render(<App />)
    await waitFor(() => expect(calls.some((x) => /\/series\?/.test(x.url) && x.url.includes('check=8') && x.url.includes('max_points=1024'))).toBe(true))
  })

  it('switches a check off with its toggle', async () => {
    const calls = serve({ checks: [ping, tcp] })
    render(<App />)
    fireEvent.click(within(await card('TCP 22')).getByRole('switch', { name: 'Active' }))
    await waitFor(() => expect(calls.find((x) => x.method === 'PATCH')?.body).toEqual({ enabled: false }))
    expect(calls.find((x) => x.method === 'PATCH')?.url).toMatch(/\/checks\/8$/)
  })

  it('shows a switched-off check as such', async () => {
    serve({ checks: [ping, { ...tcp, enabled: false }] })
    render(<App />)
    expect(within(await card('TCP 22')).getByText('Switched off')).toBeTruthy()
  })

  it('deletes a check after confirmation', async () => {
    const calls = serve({ checks: [ping, tcp] })
    render(<App />)
    await card('TCP 22')
    await pick('More actions for TCP 22', 'Delete')
    expect(await screen.findByRole('dialog', { name: 'Delete the check "TCP 22"?' })).toBeTruthy()
    await answer(false)
    await waitFor(() => expect(screen.queryByRole('dialog', { name: /Delete the check/ })).toBeNull())
    expect(calls.some((x) => x.method === 'DELETE')).toBe(false)
    await pick('More actions for TCP 22', 'Delete')
    await answer(true)
    await waitFor(() => expect(calls.find((x) => x.method === 'DELETE')?.url).toMatch(/\/checks\/8$/))
  })

  it('offers to add the first check of a host without checks', async () => {
    serve({ checks: [] })
    render(<App />)
    expect(await screen.findByText('No active check')).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Add check' })).toBeTruthy()
  })
})
