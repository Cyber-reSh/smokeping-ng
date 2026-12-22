import { cleanup, render, screen, waitFor } from '@testing-library/preact'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { App } from './App'
import { NARROW_QUERY } from './defaults'
import { FakeResizeObserver, pick, ping, serve } from './test-api'

/** Opens the page of the host on a screen that is narrow or wide. */
function open(narrow: boolean) {
  vi.stubGlobal('ResizeObserver', FakeResizeObserver)
  vi.stubGlobal('matchMedia', (query: string) => ({ matches: narrow && query === NARROW_QUERY, addEventListener() {}, removeEventListener() {} }))
  history.pushState(null, '', '/targets/2')
  serve({ checks: [ping] })
  render(<App />)
}

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  history.pushState(null, '', '/')
})

describe('the toolbar of the graph on a narrow screen', () => {
  it('keeps the scale, the smoke and the link in one menu, so the graph starts higher', async () => {
    open(true)
    await screen.findByRole('group', { name: 'Move and zoom' })
    expect(screen.queryByRole('switch', { name: 'Logarithmic scale' })).toBeNull()
    expect(screen.queryByRole('switch', { name: 'Smoke' })).toBeNull()
    await pick('Display of the graph', /Logarithmic scale/)
    await waitFor(() => expect(location.search).toBe('?scale=log'))
    await pick('Display of the graph', /Smoke/)
    await waitFor(() => expect(location.search).toBe('?scale=log&smoke=off'))
  })

  it('says in the menu what is switched on', async () => {
    open(true)
    await screen.findByRole('group', { name: 'Move and zoom' })
    screen.getByRole('button', { name: 'Display of the graph' }).click()
    expect((await screen.findByRole('menuitem', { name: /Logarithmic scale/ })).textContent).toContain('off')
    expect(screen.getByRole('menuitem', { name: /Smoke/ }).textContent).toContain('on')
    expect(screen.getByRole('menuitem', { name: /Copy link/ })).toBeTruthy()
  })
})

describe('the toolbar of the graph on a wide screen', () => {
  it('shows the scale and the smoke as switches', async () => {
    open(false)
    expect(await screen.findByRole('switch', { name: 'Logarithmic scale' })).toBeTruthy()
    expect(screen.getByRole('switch', { name: 'Smoke' })).toBeTruthy()
    expect(screen.queryByRole('button', { name: 'Display of the graph' })).toBeNull()
  })
})
