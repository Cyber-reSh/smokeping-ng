import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/preact'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { App } from './App'
import { answer, prepare, serve } from './test-api'

const settings = [
  { key: 'check.step_seconds', value: '30', default: '30', saved: false, type: 'number', unit: 's', min: 1, max: 3600, help: 'How often a check runs.' },
  { key: 'probe.icmp.count', value: '20', default: '20', saved: false, type: 'number', min: 1, max: 100, help: 'Packets per round.' },
  { key: 'server.listen', value: ':8080', default: ':8080', saved: false, type: 'text', help: 'The address the server listens on.', restart: true },
]
const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status })

/** Opens the settings page. With hold the list of settings arrives only once release is called; with fail the
 * server refuses the list until heal is called. */
function open(o: { hold?: boolean; fail?: boolean } = {}): { release: () => void; heal: () => void } {
  let release = () => {}
  const gate = o.hold ? new Promise<void>((done) => { release = done }) : Promise.resolve()
  let failing = Boolean(o.fail)
  serve({ checks: [], respond: (c) => (c.method === 'GET' && /\/api\/v1\/settings$/.test(c.url) ? json({ settings, problems: [] }) : undefined) })
  const inner = vi.mocked(globalThis.fetch).getMockImplementation()!
  vi.mocked(globalThis.fetch).mockImplementation(async (input, init) => {
    if ((init?.method ?? 'GET') === 'GET' && /\/api\/v1\/settings$/.test(String(input))) {
      await gate
      if (failing) { return json({ error: { code: 'database_busy', message: 'The database is busy.', hint: 'Try again in a moment.' } }, 503) }
    }
    return inner(input, init)
  })
  render(<App />)
  return { release, heal: () => { failing = false } }
}

beforeEach(() => prepare('/settings'))
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  history.pushState(null, '', '/')
})

describe('the settings page while it loads', () => {
  it('says that the settings are loading until they arrive', async () => {
    const { release } = open({ hold: true })
    expect((await screen.findByText('Loading the settings…')).closest('[aria-busy="true"]')).toBeTruthy()
    expect(screen.queryByText('No setting matches. Change the search or show all settings.')).toBeNull()
    // The list has not arrived: the page shows no setting yet.
    await new Promise((later) => setTimeout(later, 50))
    expect(screen.queryByLabelText('Step')).toBeNull()
    release()
    expect(await screen.findByLabelText('Step')).toBeTruthy()
    expect(screen.queryByText(/Loading the settings/)).toBeNull()
  })

  it('offers to try again when the settings could not be loaded', async () => {
    const { heal } = open({ fail: true })
    expect(await screen.findByText('The database is busy.')).toBeTruthy()
    expect(screen.queryByText(/Loading the settings/)).toBeNull()
    heal()
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }))
    expect(await screen.findByLabelText('Step')).toBeTruthy()
    expect(screen.queryByText('The database is busy.')).toBeNull()
  })
})

describe('the groups of the settings on a small screen', () => {
  it('jumps to the chosen group', async () => {
    const scrolled: Element[] = []
    Element.prototype.scrollIntoView = function () { scrolled.push(this) }
    open()
    const jump = await screen.findByRole('combobox', { name: 'Go to a group of settings' }) as HTMLSelectElement
    await screen.findByLabelText('Step')
    expect([...jump.options].map((o) => o.value)).toEqual(['', 'check', 'probe.icmp', 'server'])
    fireEvent.change(jump, { target: { value: 'server' } })
    expect(scrolled.map((el) => el.id)).toEqual(['group-server'])
    // The list is ready for the next jump.
    expect(jump.value).toBe('')
  })
})

describe('unsaved settings', () => {
  const change = async () => {
    open()
    fireEvent.input(await screen.findByLabelText('Step'), { target: { value: '45' } })
    await screen.findByText('1 unsaved change')
  }

  it('asks before another page opens, and stays with the changes on no', async () => {
    await change()
    fireEvent.click(screen.getByRole('link', { name: 'Trash' }))
    expect(await screen.findByRole('heading', { name: 'Leave the settings without saving?' })).toBeTruthy()
    await answer(false)
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(location.pathname).toBe('/settings')
    expect((screen.getByLabelText('Step') as HTMLInputElement).value).toBe('45')
  })

  it('opens the other page on yes', async () => {
    await change()
    fireEvent.click(screen.getByRole('link', { name: 'Trash' }))
    await screen.findByRole('heading', { name: 'Leave the settings without saving?' })
    await answer(true)
    await waitFor(() => expect(location.pathname).toBe('/trash'))
  })

  it('asks when the back button of the browser leaves the page, and stays with the changes on no', async () => {
    await change()
    history.back()
    expect(await screen.findByRole('heading', { name: 'Leave the settings without saving?' })).toBeTruthy()
    expect(location.pathname).toBe('/settings')
    await answer(false)
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect((screen.getByLabelText('Step') as HTMLInputElement).value).toBe('45')
  })

  it('goes back on yes', async () => {
    await change()
    history.back()
    await screen.findByRole('heading', { name: 'Leave the settings without saving?' })
    await answer(true)
    await waitFor(() => expect(location.pathname).toBe('/'))
    expect(await screen.findByRole('heading', { level: 1, name: 'Overview' })).toBeTruthy()
  })

  it('lets the browser ask before the tab closes', async () => {
    await change()
    const leaving = new Event('beforeunload', { cancelable: true })
    window.dispatchEvent(leaving)
    expect(leaving.defaultPrevented).toBe(true)
  })

  it('asks nothing while nothing was changed', async () => {
    open()
    await screen.findByLabelText('Step')
    const leaving = new Event('beforeunload', { cancelable: true })
    window.dispatchEvent(leaving)
    expect(leaving.defaultPrevented).toBe(false)
    fireEvent.click(screen.getByRole('link', { name: 'Trash' }))
    await waitFor(() => expect(location.pathname).toBe('/trash'))
    expect(screen.queryByRole('dialog')).toBeNull()
  })
})
