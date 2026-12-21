import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/preact'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { App } from './App'
import { orderedStages, stageColor, stageInfo } from './stages'
import { ping, prepare, serve, tcp } from './test-api'

beforeEach(() => prepare('/targets/2?check=8'))
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  history.pushState(null, '', '/')
})

const answer = {
  stages: ['lookup', 'connect', 'tls'],
  median: { lookup: 30, connect: 10, tls: 20 },
  rounds: 12,
  points: [
    { at: '2026-12-21T10:00:00Z', values: { lookup: 30, connect: 10, tls: 20 } },
    { at: '2026-12-21T10:01:00Z', values: { lookup: 90, connect: 10, tls: 20 } },
  ],
}

describe('the breakdown of the time', () => {
  it('shows where the time of a TCP check goes', async () => {
    const calls = serve({ checks: [ping, tcp], stages: answer })
    render(<App />)
    const panel = await screen.findByRole('region', { name: 'Where the time goes' })
    await waitFor(() => expect(within(panel).getByText('Name lookup')).toBeTruthy())
    expect(within(panel).getByText('Connection')).toBeTruthy()
    expect(within(panel).getByText('TLS handshake')).toBeTruthy()
    expect(within(panel).getByText('50 %')).toBeTruthy() // the lookup is 30 of 60 ms
    expect(within(panel).getByText('Median of 12 rounds in the range')).toBeTruthy()
    expect(within(panel).getByRole('img', { name: /Time per stage over time/ })).toBeTruthy()
    expect(calls.some((c) => /\/checks\/\d+\/stages\?/.test(c.url))).toBe(true)
  })

  it('explains an empty range instead of showing an empty chart', async () => {
    serve({ checks: [ping, tcp], stages: { stages: [], keepDays: 30 } })
    render(<App />)
    expect(await screen.findByText(/No breakdown in this range\. It is recorded for new rounds and kept for 30 days\./)).toBeTruthy()
  })

  it('stays away from a ping, which has no stages', async () => {
    prepare('/targets/2?check=7')
    const calls = serve({ checks: [ping, tcp] })
    render(<App />)
    await screen.findByText(/Ping every/)
    expect(screen.queryByRole('region', { name: 'Where the time goes' })).toBeNull()
    expect(calls.some((c) => /\/stages\?/.test(c.url))).toBe(false)
  })
})

describe('the form of a check', () => {
  it('offers the name lookup and shows the stages of a test round', async () => {
    prepare('/targets/2?tab=checks')
    const calls = serve({
      checks: [tcp],
      respond: (c) => (c.method === 'POST' && /\/checks\/test$/.test(c.url)
        ? new Response(JSON.stringify({ result: { sent: 3, rtts: [40, 41, 42], lossPercent: 0, note: '', stages: { lookup: 25, connect: 15 } } }))
        : undefined),
    })
    render(<App />)
    fireEvent.click(within(await screen.findByRole('article', { name: 'TCP 22' })).getByRole('button', { name: 'Edit' }))
    const form = await screen.findByRole('form', { name: 'Check settings' })
    const lookup = within(form).getByLabelText(/Name lookup in the time/) as HTMLSelectElement
    expect(lookup.value).toBe('')
    expect(await within(form).findByText('empty: include')).toBeTruthy()
    fireEvent.change(lookup, { target: { value: 'exclude' } })
    fireEvent.click(within(form).getByRole('button', { name: 'Test now' }))
    expect(await within(form).findByText('Name lookup')).toBeTruthy()
    expect(within(form).getByText('Connection')).toBeTruthy()
    const test = calls.find((c) => /\/checks\/test$/.test(c.url))
    expect(test?.body).toMatchObject({ kind: 'tcp', settings: { port: 22, lookup: 'exclude' } })
  })
})

describe('stage names', () => {
  it('orders the stages the way they happen', () => {
    expect(orderedStages(['login', 'lookup', 'x', 'connect'])).toEqual(['lookup', 'connect', 'login', 'x'])
  })
  it('names the stage after a request by the kind', () => {
    expect(stageInfo('work', 'http').label).toBe('Server answer')
    expect(stageInfo('work', 'imap').label).toBe('After sign-in')
  })
  it('gives every stage a colour of the theme', () => {
    expect(stageColor('tls')).toBe('var(--stage-tls)')
    expect(stageColor('unheard-of')).toBe('var(--stage-work)')
  })
})
