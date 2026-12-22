import { cleanup, render, screen } from '@testing-library/preact'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { App } from './App'
import { globalSettings, ping, prepare, serve } from './test-api'

const json = (body: unknown) => new Response(JSON.stringify(body), { status: 200 })
/** The server measures every 120 seconds; the check has no interval of its own. */
const everyTwoMinutes = globalSettings.map((s) => (s.key === 'check.step_seconds' ? { ...s, value: '120' } : s))

function open(path: string) {
  prepare(path)
  serve({
    checks: [ping],
    probe: { stepSeconds: 120 },
    respond: (c) => (c.method === 'GET' && /\/api\/v1\/settings$/.test(c.url) ? json({ settings: everyTwoMinutes, problems: [] }) : undefined),
  })
  render(<App />)
}

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  history.pushState(null, '', '/')
})

describe('the line under the name of a host', () => {
  for (const tab of ['graph', 'checks', 'places', 'traces']) {
    it(`names the interval of the server on the tab ${tab}`, async () => {
      open(`/targets/2?tab=${tab}`)
      expect(await screen.findByText('Ping every 120 s')).toBeTruthy()
    })
  }
})
