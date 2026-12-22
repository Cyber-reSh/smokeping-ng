import { cleanup, render, screen } from '@testing-library/preact'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { App } from './App'
import { ping, prepare, serve } from './test-api'

const notice = 'The name server gives no answer for "h.example", so the pings go to its last known address 192.0.2.1.'
const answers = { ...ping, status: { state: 'ok', loss: 0, medianMs: 3, rounds: 3 }, notice, paths: [{ pathId: 1, name: 'Server', checkId: 7, enabled: true, notice }] }

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  history.pushState(null, '', '/')
})

describe('a round that ran although something around it is wrong', () => {
  it('shows the notice above the graph without calling the measurement failed', async () => {
    prepare('/targets/2')
    serve({
      checks: [answers],
      respond: (c) => (/\/series\?/.test(c.url)
        ? new Response(JSON.stringify({ targetId: 2, checkId: 7, bucketSeconds: 0, from: '', to: '', lastError: '', notice, points: [], probe: { kind: 'icmp', count: 20, stepSeconds: 30 } }))
        : undefined),
    })
    render(<App />)
    expect(await screen.findByText(notice)).toBeTruthy()
    expect(screen.queryByText(/could not run/)).toBeNull()
  })

  it('shows the notice at the check, which keeps its state', async () => {
    prepare('/targets/2?tab=checks')
    serve({ checks: [answers] })
    render(<App />)
    const line = await screen.findByText(notice)
    expect(line.className).toContain('text-warn')
    expect(screen.getByRole('article', { name: 'Ping' }).textContent).toContain('Answers')
  })
})
