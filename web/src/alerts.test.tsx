import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/preact'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { App } from './App'
import { Tree } from './components/Tree'
import { describe as describeRule } from './pages/Alerts'
import { answer, pick } from './test-api'

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  history.pushState(null, '', '/')
})

// jsdom has no modal dialogs; the forms of rules and channels open as one.
beforeEach(() => {
  HTMLDialogElement.prototype.showModal ??= function (this: HTMLDialogElement) { this.setAttribute('open', '') }
  HTMLDialogElement.prototype.close ??= function (this: HTMLDialogElement) { this.removeAttribute('open') }
})

const json = (status: number, body: unknown) => () => new Response(status === 204 ? null : JSON.stringify(body), { status })

const targets = [
  { id: 1, parentId: 0, kind: 'folder', name: 'Core', address: '' },
  { id: 2, parentId: 1, kind: 'host', name: 'Router', address: '10.0.0.1' },
  { id: 3, parentId: 0, kind: 'host', name: 'Edge', address: '10.0.0.9' },
]
const alarm = { ruleId: 5, checkId: 7, ruleName: 'Loss', targetId: 2, targetName: 'Core / Router', since: '2026-12-14T12:00:00Z', value: 50, message: 'Loss on "Core / Router" is 50 %.' }
const rule = { id: 5, name: 'Loss', targetId: 0, metric: 'loss', raiseAbove: 20, raiseRounds: 3, clearBelow: 5, clearRounds: 3, enabled: true, sentence: 'Loss above 20 % for 3 rounds in a row starts an alarm.' }

function serve(extra: Record<string, () => Response> = {}, active: unknown[] = [alarm]) {
  const calls: string[] = []
  const map: Record<string, () => Response> = {
    'GET /api/v1/status': json(200, { setupRequired: false, version: '1', language: 'en' }),
    'GET /api/v1/session': json(200, { user: { id: 1, name: 'admin', role: 'admin' } }),
    'GET /api/v1/targets': json(200, { targets, checks: [] }),
    'GET /api/v1/settings': json(200, { settings: [], problems: [] }),
    'GET /api/v1/health': json(200, { health: { checks: 2, maxParallel: 100, late: 0, skipping: 0, utilization: 0.1, problems: [] } }),
    'GET /api/v1/alerts?limit=1': json(200, { active, events: [] }),
    'GET /api/v1/alerts': json(200, { active, events: [{ id: 1, at: '2026-12-14T12:00:00Z', kind: 'raised', ruleId: 5, ruleName: 'Loss', targetId: 2, targetName: 'Core / Router', value: 50, message: alarm.message }] }),
    'GET /api/v1/alert-rules': json(200, { rules: [rule], defaults: { raiseRounds: 3, clearRounds: 3, maxRounds: 100 } }),
    'GET /api/v1/notification-channels': json(200, { channels: [], services: [] }),
    ...extra,
  }
  vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
    const key = `${init?.method ?? 'GET'} ${String(input)}`
    calls.push(key + (init?.body ? ` ${String(init.body)}` : ''))
    const handler = map[key]
    if (!handler) throw new TypeError(`unexpected request ${key}`)
    return handler()
  })
  return calls
}

describe('alarm notice and tree', () => {
  it('names the active alarms above every page and links to the alarms page', async () => {
    serve()
    render(<App />)
    const notice = await screen.findByText('1 alarm is active.')
    expect(notice.closest('[role="status"]')?.textContent).toContain('Core / Router')
    expect(screen.getByRole('link', { name: 'Open alarms' }).getAttribute('href')).toBe('/alerts')
    expect(screen.getByRole('link', { name: /Alarms/ }).textContent).toContain('1')
  })
  it('shows nothing while no alarm is active', async () => {
    serve({}, [])
    render(<App />)
    await screen.findAllByText('Router')
    expect(screen.queryByText(/alarm is active|alarms are active/)).toBeNull()
  })
  it('marks the host and the folder above it', () => {
    render(<Tree targets={targets as never} checks={[]} alarms={[alarm]} selected={0} />)
    expect(screen.getByRole('link', { name: /Router/ }).querySelector('[aria-label="Alarm active"]')).toBeTruthy()
    expect(screen.getByRole('link', { name: /Core/ }).parentElement?.querySelector('[aria-label="Alarm active"]')).toBeTruthy()
    expect(screen.getByRole('link', { name: /Edge/ }).querySelector('[aria-label="Alarm active"]')).toBeNull()
  })
  it('says "and more" when more alarms are active than the notice names', async () => {
    const many = [1, 2, 3, 4, 5].map((i) => ({ ...alarm, checkId: i, targetName: `Host ${i}` }))
    serve({}, many)
    render(<App />)
    expect(await screen.findByText('5 alarms are active.')).toBeTruthy()
    expect(screen.getByText(/and 2 more/)).toBeTruthy()
  })
})

describe('alarms page', () => {
  beforeEach(() => history.pushState(null, '', '/alerts'))

  it('lists active alarms, rules and the history', async () => {
    serve()
    render(<App />)
    expect(await screen.findByRole('heading', { name: 'Alarms' })).toBeTruthy()
    expect(await screen.findByText('Loss above 20 % for 3 rounds in a row starts an alarm.')).toBeTruthy()
    expect(screen.getAllByText('Loss on "Core / Router" is 50 %.').length).toBeGreaterThanOrEqual(2) // active list and history
    expect(screen.getByText('Started')).toBeTruthy()
  })

  it('explains an empty state in plain words', async () => {
    serve({
      'GET /api/v1/alerts': json(200, { active: [], events: [] }),
      'GET /api/v1/alert-rules': json(200, { rules: [], defaults: { raiseRounds: 3, clearRounds: 3, maxRounds: 100 } }),
    }, [])
    render(<App />)
    expect(await screen.findByText('No alarm is active.')).toBeTruthy()
    expect(screen.getByText('No rules yet')).toBeTruthy()
    expect(screen.getByText('Nothing has happened yet.')).toBeTruthy()
  })

  it('creates a rule from a starting point and shows the sentence while typing', async () => {
    const calls = serve({ 'POST /api/v1/alert-rules': json(201, { rule }) })
    render(<App />)
    fireEvent.click(await screen.findByRole('button', { name: 'Add rule' }))
    const form = await screen.findByRole('form', { name: 'Add rule' })
    fireEvent.click(within(form).getByRole('button', { name: 'Slow answers' }))
    expect(form.querySelector('[aria-live="polite"]')?.textContent).toContain('Median above 100 ms for 3 rounds in a row')
    fireEvent.input(within(form).getByLabelText('Rounds in a row to start'), { target: { value: '1' } })
    expect(form.querySelector('[aria-live="polite"]')?.textContent).toContain('for 1 round in a row')
    fireEvent.submit(form)
    await waitFor(() => expect(calls.some((c) => c.startsWith('POST /api/v1/alert-rules'))).toBe(true))
    const body = JSON.parse(calls.find((c) => c.startsWith('POST /api/v1/alert-rules'))!.split(' ').slice(2).join(' '))
    expect(body).toMatchObject({ metric: 'median', raiseAbove: 100, raiseRounds: 1, clearBelow: 80, clearRounds: 3, targetId: 0 })
  })

  it('explains a number that was not filled in instead of sending the form', async () => {
    const calls = serve()
    render(<App />)
    fireEvent.click(await screen.findByRole('button', { name: 'Add rule' }))
    const form = await screen.findByRole('form', { name: 'Add rule' })
    fireEvent.input(within(form).getByLabelText('Starts when above'), { target: { value: '' } })
    fireEvent.submit(form)
    expect((await screen.findByRole('alert')).textContent).toContain('Enter a number for "Starts when above".')
    expect(calls.some((c) => c.startsWith('POST'))).toBe(false)
  })

  it('shows the readable reason when the server refuses a rule', async () => {
    serve({ 'POST /api/v1/alert-rules': json(422, { error: { code: 'invalid_limits', message: 'The value that ends an alarm (30) is higher than the value that starts it (10).', hint: 'Choose an ending value that is equal to or lower than the starting value.' } }) })
    render(<App />)
    fireEvent.click(await screen.findByRole('button', { name: 'Add rule' }))
    fireEvent.submit(await screen.findByRole('form', { name: 'Add rule' }))
    expect((await screen.findByRole('alert')).textContent).toContain('equal to or lower than the starting value')
  })

  it('turns a rule off with one click', async () => {
    const calls = serve({ 'PATCH /api/v1/alert-rules/5': json(200, { rule: { ...rule, enabled: false } }) })
    render(<App />)
    fireEvent.click(await screen.findByRole('switch', { name: /^Active: / }))
    await waitFor(() => expect(calls.some((c) => c.startsWith('PATCH /api/v1/alert-rules/5') && c.includes('"enabled":false'))).toBe(true))
  })

  it('deletes a rule only after confirmation', async () => {
    const calls = serve({ 'DELETE /api/v1/alert-rules/5': json(204, null) })
    render(<App />)
    await pick(/^More actions for /, 'Delete')
    await answer(false)
    expect(calls.some((c) => c.startsWith('DELETE'))).toBe(false)
    await pick(/^More actions for /, 'Delete')
    await answer(true)
    await waitFor(() => expect(calls.some((c) => c.startsWith('DELETE /api/v1/alert-rules/5'))).toBe(true))
  })
})

describe('the kind of check of a rule', () => {
  beforeEach(() => history.pushState(null, '', '/alerts'))
  const withDefault = (checkKind: string, extra: Record<string, () => Response> = {}) =>
    serve({ 'GET /api/v1/alert-rules': json(200, { rules: [rule], defaults: { raiseRounds: 3, clearRounds: 3, maxRounds: 100, checkKind } }), ...extra })
  const posted = (calls: string[], verb = 'POST /api/v1/alert-rules') => JSON.parse(calls.find((c) => c.startsWith(verb))!.split(' ').slice(2).join(' '))

  it('a new rule starts with the default kind of the server', async () => {
    withDefault('http')
    render(<App />)
    await screen.findByText(/Loss above 20 %/) // the rules and their defaults have loaded
    fireEvent.click(await screen.findByRole('button', { name: 'Add rule' }))
    const form = await screen.findByRole('form', { name: 'Add rule' })
    expect((within(form).getByLabelText('Kind of check') as HTMLSelectElement).value).toBe('http')
    expect(form.querySelector('[aria-live="polite"]')?.textContent).toContain('It looks at HTTP checks only.')
  })

  it('the rule form sends the chosen kind', async () => {
    const calls = withDefault('', { 'POST /api/v1/alert-rules': json(201, { rule }) })
    render(<App />)
    fireEvent.click(await screen.findByRole('button', { name: 'Add rule' }))
    const form = await screen.findByRole('form', { name: 'Add rule' })
    const kind = within(form).getByLabelText('Kind of check') as HTMLSelectElement
    expect([...kind.options].map((o) => o.textContent)).toEqual(['Every kind of check', 'Ping', 'TCP', 'HTTP', 'DNS', 'IMAP sign-in', 'JMAP sign-in', 'POP3 sign-in', 'SMTP sign-in', 'FTP sign-in', 'SSH sign-in', 'SFTP sign-in', 'Redis sign-in', 'PostgreSQL sign-in', 'MySQL sign-in', 'LDAP sign-in', 'NTP', 'TLS', 'Socket'])
    expect(kind.value).toBe('')
    fireEvent.change(kind, { target: { value: 'imap' } })
    expect(form.querySelector('[aria-live="polite"]')?.textContent).toContain('It looks at IMAP sign-in checks only.')
    fireEvent.change(kind, { target: { value: 'tcp' } })
    expect(form.querySelector('[aria-live="polite"]')?.textContent).toContain('It looks at TCP checks only.')
    fireEvent.submit(form)
    await waitFor(() => expect(calls.some((c) => c.startsWith('POST /api/v1/alert-rules'))).toBe(true))
    expect(posted(calls)).toMatchObject({ checkKind: 'tcp', targetId: 0 })
  })

  it('the rule shows its scope sentence and keeps its kind when edited', async () => {
    const scoped = { ...rule, checkKind: 'http', sentence: `${rule.sentence} It looks at HTTP checks only.` }
    const calls = serve({
      'GET /api/v1/alert-rules': json(200, { rules: [scoped], defaults: { raiseRounds: 3, clearRounds: 3, maxRounds: 100, checkKind: '' } }),
      'PATCH /api/v1/alert-rules/5': json(200, { rule: scoped }),
    })
    render(<App />)
    expect(await screen.findByText(/It looks at HTTP checks only\./)).toBeTruthy()
    fireEvent.click(screen.getAllByRole('button', { name: 'Edit' })[0] as HTMLElement)
    const form = await screen.findByRole('form', { name: 'Edit rule' })
    expect((within(form).getByLabelText('Kind of check') as HTMLSelectElement).value).toBe('http')
    fireEvent.submit(form)
    await waitFor(() => expect(calls.some((c) => c.startsWith('PATCH /api/v1/alert-rules/5'))).toBe(true))
    expect(posted(calls, 'PATCH /api/v1/alert-rules/5')).toMatchObject({ checkKind: 'http' })
  })

  it('a rule of an older server counts as every kind', async () => {
    serve()
    render(<App />)
    fireEvent.click(await screen.findAllByRole('button', { name: 'Edit' }).then((b) => b[0] as HTMLElement))
    const form = await screen.findByRole('form', { name: 'Edit rule' })
    expect((within(form).getByLabelText('Kind of check') as HTMLSelectElement).value).toBe('')
  })
})

describe('describe', () => {
  const base = { name: '', targetId: 0, checkKind: '', metric: 'loss' as const, raiseAbove: '20', raiseRounds: '3', clearBelow: '5', clearRounds: '1' }
  it('writes the rule in plain words and stays empty while limits are missing', () => {
    expect(describeRule(base)).toBe('Loss above 20 % for 3 rounds in a row starts an alarm; it ends when the value stays at or below 5 % for 1 round in a row.')
    expect(describeRule({ ...base, raiseAbove: '' })).toBe('')
    expect(describeRule({ ...base, clearBelow: 'x' })).toBe('')
  })
})

describe('notification channels', () => {
  beforeEach(() => history.pushState(null, '', '/alerts'))
  const channel = { id: 3, name: 'Phone', scheme: 'ntfy', address: 'ntfy://…', enabled: true, sendEnded: true, lastAt: '2026-12-14T12:00:00Z', lastOk: false, lastError: 'The message could not be delivered to ntfy: connection refused.' }
  const withChannels = (list: unknown[], extra: Record<string, () => Response> = {}) =>
    serve({ 'GET /api/v1/notification-channels': json(200, { channels: list, services: ['ntfy', 'smtp'] }), ...extra })

  it('explains the empty state and lists channels with the result of the last message', async () => {
    withChannels([])
    const { unmount } = render(<App />)
    expect(await screen.findByText('No channel yet')).toBeTruthy()
    unmount()
    withChannels([channel])
    render(<App />)
    expect(await screen.findByText(/connection refused/)).toBeTruthy()
    expect(screen.getByText('ntfy')).toBeTruthy()
    expect(document.body.textContent).not.toContain('ntfy.sh')
  })

  it('says how many messages wait for a channel that cannot be reached', async () => {
    withChannels([{ ...channel, waiting: 3 }, { ...channel, id: 4, name: 'Mail', waiting: 1 }, { ...channel, id: 5, name: 'Chat', waiting: 0 }])
    render(<App />)
    expect(await screen.findByText('3 messages wait and are tried again.')).toBeTruthy()
    expect(screen.getByText('1 message waits and is tried again.')).toBeTruthy()
    expect(screen.getAllByText(/tried again/)).toHaveLength(2)
  })

  it('adds a channel from an example and sends the address once', async () => {
    const calls = withChannels([], { 'POST /api/v1/notification-channels': json(201, { channel }) })
    render(<App />)
    fireEvent.click(await screen.findByRole('button', { name: 'Add channel' }))
    const form = await screen.findByRole('form', { name: 'Add channel' })
    fireEvent.click(within(form).getByText('ntfy://ntfy.sh/MY-TOPIC'))
    expect((within(form).getByLabelText('Address of the service') as HTMLInputElement).value).toBe('ntfy://ntfy.sh/MY-TOPIC')
    fireEvent.input(within(form).getByLabelText('Address of the service'), { target: { value: 'ntfy://ntfy.sh/real' } })
    fireEvent.submit(form)
    await waitFor(() => expect(calls.some((c) => c.startsWith('POST /api/v1/notification-channels'))).toBe(true))
    const body = JSON.parse(calls.find((c) => c.startsWith('POST /api/v1/notification-channels'))!.split(' ').slice(2).join(' '))
    expect(body).toMatchObject({ url: 'ntfy://ntfy.sh/real', sendEnded: true })
  })

  it('shows the reason and the spam-folder hint of a mail test', async () => {
    withChannels([], { 'POST /api/v1/notification-tests': json(200, { ok: true, message: 'The test message was handed to smtp.', hint: 'If the mail does not arrive in the inbox, check the spam or junk folder.' }) })
    render(<App />)
    fireEvent.click(await screen.findByRole('button', { name: 'Add channel' }))
    const form = await screen.findByRole('form', { name: 'Add channel' })
    expect((within(form).getByRole('button', { name: 'Send test message' }) as HTMLButtonElement).disabled).toBe(true)
    fireEvent.input(within(form).getByLabelText('Address of the service'), { target: { value: 'smtp://u:p@h/?to=a@b' } })
    fireEvent.click(within(form).getByRole('button', { name: 'Send test message' }))
    expect(await screen.findByText(/check the spam or junk folder/)).toBeTruthy()
  })

  it('keeps the saved address when a channel is edited without a new one', async () => {
    const calls = withChannels([channel], { 'PATCH /api/v1/notification-channels/3': json(200, { channel }) })
    render(<App />)
    await screen.findByText(/connection refused/) // the channel list has loaded
    fireEvent.click(screen.getAllByRole('button', { name: 'Edit' })[1] as HTMLElement) // the first Edit belongs to the rule
    const form = await screen.findByRole('form', { name: 'Edit channel' })
    fireEvent.submit(form)
    await waitFor(() => expect(calls.some((c) => c.startsWith('PATCH /api/v1/notification-channels/3'))).toBe(true))
    const body = JSON.parse(calls.find((c) => c.startsWith('PATCH /api/v1/notification-channels/3'))!.split(' ').slice(2).join(' '))
    expect(body.url).toBeUndefined()
  })

  it('shows the readable reason when an address is refused', async () => {
    withChannels([], { 'POST /api/v1/notification-channels': json(422, { error: { code: 'channel_service_unknown', message: 'The service "gopher" is not supported.', hint: 'Use one of these: ntfy, smtp.' } }) })
    render(<App />)
    fireEvent.click(await screen.findByRole('button', { name: 'Add channel' }))
    const form = await screen.findByRole('form', { name: 'Add channel' })
    fireEvent.input(within(form).getByLabelText('Address of the service'), { target: { value: 'gopher://x' } })
    fireEvent.submit(form)
    expect((await screen.findByRole('alert')).textContent).toContain('Use one of these');
  })
})
