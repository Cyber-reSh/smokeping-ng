import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/preact'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { App } from './App'
import { host, https, pick, ping, prepare, serve, type Call } from './test-api'

const targets = [
  ...host,
  { id: 3, parentId: 4, kind: 'host', name: 'switch', address: '192.0.2.3' },
  { id: 4, parentId: 0, kind: 'folder', name: 'Shops', address: '' },
]
const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status })

/** Serves the host page with three targets; `answer` replaces the answer to one call. */
function serveClone(checks: Array<Record<string, unknown>>, answer?: (c: Call) => Response | undefined) {
  return serve({
    checks,
    respond: (c) => {
      const own = answer?.(c)
      if (own) return own
      if (c.method === 'GET' && /\/api\/v1\/targets$/.test(c.url)) return json({ targets, checks })
      if (c.method === 'POST' && /\/targets\/2\/clone$/.test(c.url)) {
        return json({ target: { id: 5, parentId: 0, kind: 'host', name: '192.0.2.9', address: '192.0.2.9' }, checks: [], rules: [] }, 201)
      }
      if (c.method === 'POST' && /\/targets\/3\/checks$/.test(c.url)) return json({ check: { ...https, id: 11, targetId: 3 } }, 201)
      if (c.method === 'POST' && /\/checks\/test$/.test(c.url)) return json({ result: { sent: 3, rtts: [1, 2, 3], lossPercent: 0, note: '' } })
      return undefined
    },
  })
}

beforeEach(() => {
  prepare('/targets/2?tab=checks')
  HTMLDialogElement.prototype.showModal = function () { this.setAttribute('open', '') }
  HTMLDialogElement.prototype.close = function () { this.removeAttribute('open'); this.dispatchEvent(new Event('close')) }
})
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  history.pushState(null, '', '/')
})

const cloneHost = async () => {
  await pick('More actions for router', 'Clone host')
  return screen.findByRole('dialog', { name: 'Clone host' })
}

describe('cloning a host', () => {
  it('sends the address and opens the copy', async () => {
    const calls = serveClone([ping])
    render(<App />)
    const dialog = await cloneHost()
    expect(within(dialog).getByText('Checks and alert rules of router are copied. Measurements stay with router.')).toBeTruthy()
    fireEvent.input(within(dialog).getByLabelText('Address, host name or URL'), { target: { value: '192.0.2.9' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Clone host' }))
    await waitFor(() => expect(location.pathname).toBe('/targets/5'))
    const sent = calls.find((c) => c.method === 'POST' && c.url.endsWith('/targets/2/clone'))
    expect(sent?.body).toEqual({ address: '192.0.2.9', parentId: 0 })
  })

  it('shows the reason of a refused clone', async () => {
    serveClone([ping], (c) => c.url.endsWith('/clone')
      ? json({ error: { code: 'duplicate_name', message: 'The name "switch" is already used in this folder.', hint: 'Choose another name.' } }, 409)
      : undefined)
    render(<App />)
    const dialog = await cloneHost()
    fireEvent.input(within(dialog).getByLabelText('Address, host name or URL'), { target: { value: '192.0.2.9' } })
    fireEvent.input(within(dialog).getByLabelText('Name'), { target: { value: 'switch' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Clone host' }))
    expect(await within(dialog).findByText(/is already used in this folder/)).toBeTruthy()
  })

  it('is offered on hosts only', async () => {
    serveClone([ping])
    prepare('/targets/4')
    render(<App />)
    fireEvent.click(await screen.findByRole('button', { name: /More actions for/ }))
    await screen.findByRole('menuitem', { name: 'Rename' })
    expect(screen.queryByRole('menuitem', { name: 'Clone host' })).toBeNull()
  })
})

describe('cloning a check', () => {
  const secret = { ...https, settings: { scheme: 'https', path: '/health', headers: ['X-Key: ••••••'] } }
  const openCopy = async () => {
    await screen.findByRole('article', { name: 'HTTPS /health' })
    await pick('More actions for HTTPS /health', 'Clone')
    return screen.findByRole('form', { name: 'Check settings' })
  }

  it('prefills the form and keeps masked headers', async () => {
    const calls = serveClone([secret])
    render(<App />)
    const form = await openCopy()
    expect(screen.getByRole('dialog', { name: 'Copy of HTTPS /health' })).toBeTruthy()
    expect((within(form).getByLabelText('Path') as HTMLInputElement).value).toBe('/health')
    fireEvent.change(within(form).getByLabelText('Host'), { target: { value: '3' } })
    fireEvent.click(within(form).getByRole('button', { name: 'Save check' }))
    await waitFor(() => expect(calls.some((c) => c.method === 'POST' && c.url.endsWith('/targets/3/checks'))).toBe(true))
    const sent = calls.find((c) => c.method === 'POST' && c.url.endsWith('/targets/3/checks'))
    expect(sent?.body.copyFrom).toBe(9)
    expect(sent?.body.kind).toBe('http')
    expect(sent?.body.settings.headers).toEqual(['X-Key: ••••••'])
  })

  it('tests with the headers of the source', async () => {
    const calls = serveClone([secret])
    render(<App />)
    const form = await openCopy()
    fireEvent.change(within(form).getByLabelText('Host'), { target: { value: '3' } })
    fireEvent.click(within(form).getByRole('button', { name: 'Test now' }))
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/checks/test'))).toBe(true))
    const sent = calls.find((c) => c.url.endsWith('/checks/test'))
    expect(sent?.body.checkId).toBe(9)
    expect(sent?.body.targetId).toBe(3)
  })
})
