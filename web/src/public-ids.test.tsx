import { cleanup, render, screen, waitFor } from '@testing-library/preact'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { App } from './App'
import { targetByKey, targetPath, targetPathOf } from './state'
import { ping, prepare, serve } from './test-api'

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  history.pushState(null, '', '/')
})

const targets = [
  { id: 1, publicId: 'f3k8m2q7wa', parentId: 0, kind: 'folder', name: 'Office', address: '' },
  { id: 2, publicId: 'h7k2m9qx4t', parentId: 1, kind: 'host', name: 'router', address: '192.0.2.1' },
]

function withPublicIds() {
  return serve({
    checks: [ping],
    respond: (c) => (/\/api\/v1\/targets$/.test(c.url) ? new Response(JSON.stringify({ targets, checks: [ping] }), { status: 200 }) : undefined),
  })
}

describe('public IDs in addresses', () => {
  it('builds addresses from the public ID and finds items by it', () => {
    const list = targets as Parameters<typeof targetByKey>[0]
    expect(targetPath(list[1]!)).toBe('/targets/h7k2m9qx4t')
    expect(targetPathOf(list, 1)).toBe('/targets/f3k8m2q7wa')
    expect(targetByKey(list, 'h7k2m9qx4t')?.id).toBe(2)
    expect(targetByKey(list, '2')?.id).toBe(2) // a link from before public IDs
    expect(targetByKey(list, 'nothing123')).toBeUndefined()
    // An older server sends no public ID: the number stands in.
    expect(targetPath({ id: 5 })).toBe('/targets/5')
  })

  it('opens the host page from its public ID and links the tree with public IDs only', async () => {
    prepare('/targets/h7k2m9qx4t')
    withPublicIds()
    render(<App />)
    expect(await screen.findByRole('heading', { name: 'router' })).toBeTruthy()
    await waitFor(() => expect(document.querySelector('[data-tree-row="2"]')?.getAttribute('href')).toBe('/targets/h7k2m9qx4t'))
    expect(document.querySelector('[data-tree-row="1"]')?.getAttribute('href')).toBe('/targets/f3k8m2q7wa')
    const hrefs = [...document.querySelectorAll('a[href^="/targets/"]')].map((a) => a.getAttribute('href') ?? '')
    expect(hrefs.length).toBeGreaterThan(0)
    for (const h of hrefs) expect(h).not.toMatch(/^\/targets\/\d+/)
  })
})
