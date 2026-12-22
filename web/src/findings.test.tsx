import { cleanup, render, screen, within } from '@testing-library/preact'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { App } from './App'
import { AlarmNotice } from './components/AlarmNotice'
import { LEGEND_STATES, stateHelp, stateName } from './status'
import { ping, prepare, serve } from './test-api'

const row = (status: unknown) => ({ ...ping, status })
const series = (c: { url: string }) => (/\/api\/v1\/series\?/.test(c.url)
  ? new Response(JSON.stringify({ from: '', to: '', series: [{ checkId: 7, targetId: 2, bucketSeconds: 0, points: [] }] })) : undefined)

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  history.pushState(null, '', '/')
})

describe('the card of a host without measurements', () => {
  it('says once that there are none and when the first round arrives', async () => {
    prepare('/')
    serve({ checks: [row({ state: 'nodata', rounds: 0 })], respond: series })
    render(<App />)
    const card = (await screen.findByText('The first round arrives within 30 s.')).closest('li') as HTMLElement
    expect(await within(card).findByText('No measurements yet.')).toBeTruthy()
    expect(card.textContent!.match(/No measurements/g)).toHaveLength(1)
  })

  it('does not say "yet" about a host that was measured before', async () => {
    prepare('/')
    serve({ checks: [row({ state: 'nodata', rounds: 0, at: '2026-12-20T10:00:00Z' })], respond: series })
    render(<App />)
    const card = (await screen.findByText(/^No new measurements since/)).closest('li') as HTMLElement
    expect(await within(card).findByText('No measurements in this range.')).toBeTruthy()
    expect(card.textContent).not.toContain('yet')
  })
})

describe('the legend of the states', () => {
  it('explains every state in other words than its name', () => {
    for (const s of LEGEND_STATES) expect(stateHelp(s)).not.toBe(stateName(s))
    expect(stateHelp('off')).toBe('No active check, nothing is measured')
  })
})

describe('the notice about active alarms', () => {
  it('leaves the names of the hosts to wider screens, so it takes one line on a phone', () => {
    const alarms = [{ ruleId: 1, checkId: 7, targetId: 2, targetName: 'Sites / Hamburg / VPN gateway' }] as never
    render(<AlarmNotice alarms={alarms} />)
    const names = screen.getByText('Sites / Hamburg / VPN gateway').closest('[data-names]') as HTMLElement
    expect(names.className.split(' ')).toEqual(expect.arrayContaining(['max-sm:hidden']))
    expect(screen.getByText('1 alarm is active.').closest('[data-names]')).toBeNull()
    expect(screen.getByRole('link', { name: 'Open alarms' }).closest('[data-names]')).toBeNull()
  })
})

describe('the word for what is measured', () => {
  it('is "host" in every text of the interface', () => {
    const files = import.meta.glob(['./**/*.{ts,tsx}', '!./**/*.test.{ts,tsx}'], { query: '?raw', import: 'default', eager: true }) as Record<string, string>
    const texts = Object.entries(files).flatMap(([file, code]) => [...code.matchAll(/(?:tn?\(|label: |: )'((?:[^'\\]|\\.)*)'/g)].map((m) => `${file}: ${m[1]}`))
    expect(texts.length).toBeGreaterThan(300)
    // The HTTP preset names an API endpoint, which is the usual word for an address of an API.
    expect(texts.filter((x) => /endpoint/i.test(x) && !x.endsWith(': API endpoint'))).toEqual([])
  })
})
