import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/preact'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { App } from './App'
import { ping, prepare, serve, tcp, type Call } from './test-api'

beforeEach(() => prepare('/targets/2?tab=checks'))
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  history.pushState(null, '', '/')
})

const plain = ping
/** Opens the form that edits the check with this label. */
const edit = async (label = 'Ping') => {
  fireEvent.click(within(await screen.findByRole('article', { name: label })).getByRole('button', { name: 'Edit' }))
  return screen.findByRole('form', { name: 'Check settings' })
}
/** Opens the form for a new check. */
const add = async () => {
  fireEvent.click(await screen.findByRole('button', { name: 'Add check' }))
  return screen.findByRole('form', { name: 'Check settings' })
}
const field = (label: RegExp) => screen.getByLabelText(label) as HTMLInputElement
/** The checkbox of one rung of the ladder of a service. */
const rung = (name: RegExp) => screen.getByRole('checkbox', { name })
/** Ticks the rungs of a depth and unticks the sign-in: the form of a check that stops there. */
const only = (name: RegExp) => { fireEvent.click(rung(name)); fireEvent.click(rung(/Sign-in works/)) }
const saved = (calls: Call[]) => calls.filter((c) => c.method === 'PATCH' || (c.method === 'POST' && /\/checks$/.test(c.url))).map((c) => c.body)

describe('ping settings of a check', () => {
  it('starts empty and names the global setting each field follows', async () => {
    serve({ checks: [plain] })
    render(<App />)
    await edit()
    expect(field(/Pings per round/).value).toBe('')
    expect(await screen.findByText('empty: 20')).toBeTruthy()
    expect(screen.getByText('empty: 56')).toBeTruthy()
    expect(screen.getByText('empty: 30 s')).toBeTruthy()
    expect(screen.getByText('empty: auto')).toBeTruthy()
    expect(screen.getByText('empty: let the system choose')).toBeTruthy()
  })

  it('shows the own values of a customized check', async () => {
    serve({ checks: [{ ...plain, stepSeconds: 60, settings: { count: 10, packetSize: 1200, ipVersion: '6', sourceAddress: '2001:db8::5' } }] })
    render(<App />)
    await edit()
    expect(field(/Pings per round/).value).toBe('10')
    expect(field(/Packet size/).value).toBe('1200')
    expect((screen.getByLabelText(/IP version/) as HTMLSelectElement).value).toBe('6')
    expect(field(/Source address/).value).toBe('2001:db8::5')
    expect(field(/Step in seconds/).value).toBe('60')
  })

  it('saves only what was filled in', async () => {
    const calls = serve({ checks: [plain] })
    render(<App />)
    await edit()
    fireEvent.input(field(/Packet size/), { target: { value: '900' } })
    fireEvent.change(screen.getByLabelText(/IP version/), { target: { value: '4' } })
    fireEvent.input(field(/Source address/), { target: { value: ' 192.0.2.10 ' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save check' }))
    await waitFor(() => expect(saved(calls)).toEqual([{ stepSeconds: 0, settings: { packetSize: 900, ipVersion: '4', sourceAddress: '192.0.2.10' } }]))
    await waitFor(() => expect(screen.queryByRole('form', { name: 'Check settings' })).toBeNull())
  })

  it('follows the global settings again with one click', async () => {
    const calls = serve({ checks: [{ ...plain, stepSeconds: 60, settings: { count: 10 } }] })
    render(<App />)
    await edit()
    fireEvent.click(screen.getByRole('button', { name: 'Follow the global settings' }))
    await waitFor(() => expect(saved(calls)).toEqual([{ stepSeconds: 0, settings: {} }]))
  })

  it('shows the reason when the server refuses a value and keeps the input', async () => {
    serve({
      checks: [plain],
      respond: (c) => c.method === 'PATCH'
        ? new Response(JSON.stringify({ error: { code: 'invalid_setting', message: 'The number of pings must be between 3 and 100, got 2.', hint: 'Choose a value in that range. The default is 20.' } }), { status: 422 })
        : undefined,
    })
    render(<App />)
    await edit()
    const count = field(/Pings per round/)
    fireEvent.input(count, { target: { value: '2' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save check' }))
    expect(await screen.findByText(/The number of pings must be between 3 and 100, got 2/)).toBeTruthy()
    expect(count.value).toBe('2')
  })

  it('names what the graph measures: size, IP version and source address', async () => {
    prepare('/targets/2')
    serve({ checks: [plain], probe: { packetSize: 900, ipVersion: '6', sourceAddress: '2001:db8::5' } })
    render(<App />)
    expect(await screen.findByText(/20 ICMP echo pings every 30 s, 900 bytes each, IPv6 only, from 2001:db8::5/)).toBeTruthy()
  })
})

describe('the form of a check', () => {
  it('the fields follow the kind', async () => {
    serve({ checks: [plain] })
    render(<App />)
    const form = within(await add())
    const kind = form.getByLabelText('Kind') as HTMLSelectElement
    fireEvent.change(kind, { target: { value: 'tcp' } })
    expect(form.getByLabelText(/^Port/)).toBeTruthy()
    expect(form.queryByLabelText(/Path/)).toBeNull()
    fireEvent.change(kind, { target: { value: 'http' } })
    expect(form.getByLabelText(/^Path/)).toBeTruthy()
    expect(form.queryByLabelText(/Packet size/)).toBeNull()
    fireEvent.change(kind, { target: { value: 'dns' } })
    expect(form.getByLabelText(/^Name/)).toBeTruthy()
    expect(form.getByLabelText(/Record type/)).toBeTruthy()
    expect(form.queryByLabelText(/^Port/)).toBeNull()
  })

  it('a preset fills the fields', async () => {
    serve({ checks: [plain] })
    render(<App />)
    await add()
    fireEvent.click(screen.getByRole('button', { name: 'MCP server' }))
    expect((screen.getByLabelText('Kind') as HTMLSelectElement).value).toBe('http')
    expect((screen.getByLabelText(/Method/) as HTMLSelectElement).value).toBe('POST')
    expect(field(/^Header: name 1/).value).toBe('Content-Type')
    expect(field(/^Header: value 1/).value).toBe('application/json')
    expect(field(/^Header: name 2/).value).toBe('Accept')
    expect(field(/^Header: value 2/).value).toBe('application/json, text/event-stream')
    expect(field(/Accepted statuses/).value).toBe('200')
    expect(field(/Expected text/).value).toBe('"result"')
    expect((screen.getByLabelText('Body') as HTMLTextAreaElement).value).toContain('"method":"initialize"')
  })

  it('the API preset reads with GET and accepts 200 only', async () => {
    serve({ checks: [plain] })
    render(<App />)
    await add()
    fireEvent.click(screen.getByRole('button', { name: 'API endpoint' }))
    expect((screen.getByLabelText(/Method/) as HTMLSelectElement).value).toBe('GET')
    expect(field(/Accepted statuses/).value).toBe('200')
    expect(field(/Expected text/).value).toBe('')
  })

  it('saves a new check with the settings of its kind', async () => {
    const calls = serve({ checks: [plain] })
    render(<App />)
    await add()
    fireEvent.change(screen.getByLabelText('Kind'), { target: { value: 'tcp' } })
    fireEvent.input(field(/^Port/), { target: { value: '5432' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save check' }))
    await waitFor(() => expect(saved(calls)).toEqual([{ kind: 'tcp', stepSeconds: 0, settings: { port: 5432 } }]))
    expect(calls.find((c) => c.method === 'POST' && /\/checks$/.test(c.url))?.url).toMatch(/\/targets\/2\/checks$/)
  })

  it('sends the lines of the headers as a list', async () => {
    const calls = serve({ checks: [plain] })
    render(<App />)
    await add()
    fireEvent.click(screen.getByRole('button', { name: 'Website' }))
    fireEvent.click(screen.getByRole('button', { name: 'Add header' }))
    fireEvent.input(field(/^Header: name 1/), { target: { value: 'Authorization' } })
    fireEvent.input(field(/^Header: value 1/), { target: { value: 'Bearer abc' } })
    fireEvent.click(screen.getByRole('button', { name: 'Add header' }))
    fireEvent.click(screen.getByRole('button', { name: 'Add header' }))
    fireEvent.input(field(/^Header: name 3/), { target: { value: 'Accept' } })
    fireEvent.input(field(/^Header: value 3/), { target: { value: '*/*' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save check' }))
    await waitFor(() => expect(saved(calls)).toHaveLength(1))
    // the empty row in the middle is left out
    expect((saved(calls)[0] as any).settings.headers).toEqual(['Authorization: Bearer abc', 'Accept: */*'])
  })

  it('masked headers stay masked and are sent unchanged', async () => {
    const withHeaders = { id: 9, targetId: 2, kind: 'http', stepSeconds: 0, enabled: true, label: 'HTTPS /', settings: { scheme: 'https', headers: ['Authorization: ••••••', 'Accept: */*'] } }
    const calls = serve({ checks: [plain, withHeaders] })
    render(<App />)
    await edit('HTTPS /')
    expect(field(/^Header: value 1/).value).toBe('••••••')
    expect(field(/^Header: name 2/).value).toBe('Accept')
    fireEvent.click(screen.getByRole('button', { name: 'Save check' }))
    await waitFor(() => expect(saved(calls)).toHaveLength(1))
    expect((saved(calls)[0] as any).settings.headers).toEqual(['Authorization: ••••••', 'Accept: */*'])
  })

  it('the test button shows the result', async () => {
    const calls = serve({
      checks: [plain],
      respond: (c) => c.method === 'POST' && /checks\/test$/.test(c.url)
        ? new Response(JSON.stringify({ result: { sent: 3, rtts: [10, 20, 30], lossPercent: 0, note: '' } }), { status: 200 }) : undefined,
    })
    render(<App />)
    await add()
    fireEvent.change(screen.getByLabelText('Kind'), { target: { value: 'tcp' } })
    fireEvent.input(field(/^Port/), { target: { value: '22' } })
    fireEvent.click(screen.getByRole('button', { name: 'Test now' }))
    expect(await screen.findByText(/3 of 3 answered, median 20\.0 ms/)).toBeTruthy()
    expect(calls.find((c) => /checks\/test$/.test(c.url))?.body).toEqual({ targetId: 2, kind: 'tcp', settings: { port: 22 } })
    expect(saved(calls)).toEqual([])
  })

  it('the test button shows the reason of a lost round', async () => {
    serve({
      checks: [plain],
      respond: (c) => /checks\/test$/.test(c.url)
        ? new Response(JSON.stringify({ result: { sent: 3, rtts: [], lossPercent: 100, note: 'Connection refused: nothing listens on port 22.' } }), { status: 200 }) : undefined,
    })
    render(<App />)
    await add()
    fireEvent.change(screen.getByLabelText('Kind'), { target: { value: 'tcp' } })
    fireEvent.input(field(/^Port/), { target: { value: '22' } })
    fireEvent.click(screen.getByRole('button', { name: 'Test now' }))
    expect(await screen.findByText(/0 of 3 answered/)).toBeTruthy()
    expect(screen.getByText(/Connection refused: nothing listens on port 22\./)).toBeTruthy()
  })

  it('testing a saved check names it, so masked headers stay usable', async () => {
    const calls = serve({
      checks: [plain, tcp],
      respond: (c) => /checks\/test$/.test(c.url) ? new Response(JSON.stringify({ result: { sent: 1, rtts: [5], lossPercent: 0, note: '' } }), { status: 200 }) : undefined,
    })
    render(<App />)
    await edit('TCP 22')
    fireEvent.click(screen.getByRole('button', { name: 'Test now' }))
    await screen.findByText(/1 of 1 answered/)
    expect(calls.find((c) => /checks\/test$/.test(c.url))?.body).toEqual({ targetId: 2, checkId: 8, kind: 'tcp', settings: { port: 22 } })
  })

  it('shows the readable error of the server', async () => {
    serve({
      checks: [plain],
      respond: (c) => c.method === 'POST' && /\/checks$/.test(c.url)
        ? new Response(JSON.stringify({ error: { code: 'invalid_port', message: 'The port 70000 is not valid.', hint: 'Use a port from 1 to 65535.' } }), { status: 400 }) : undefined,
    })
    render(<App />)
    await add()
    fireEvent.change(screen.getByLabelText('Kind'), { target: { value: 'tcp' } })
    fireEvent.input(field(/^Port/), { target: { value: '70000' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save check' }))
    expect(await screen.findByText(/Use a port from 1 to 65535\./)).toBeTruthy()
  })

  it('cancel closes the form without saving', async () => {
    const calls = serve({ checks: [plain] })
    render(<App />)
    await add()
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(screen.queryByRole('form', { name: 'Check settings' })).toBeNull()
    expect(saved(calls)).toEqual([])
  })
})

describe('the form of a mail sign-in check', () => {
  it('IMAP and JMAP have their own fields', async () => {
    serve({ checks: [plain] })
    render(<App />)
    const form = within(await add())
    const kind = form.getByLabelText('Kind') as HTMLSelectElement
    fireEvent.change(kind, { target: { value: 'imap' } })
    expect((form.getByLabelText(/^Encryption/) as HTMLSelectElement).value).toBe('')
    expect(form.getByLabelText(/^User name/)).toBeTruthy()
    expect((form.getByLabelText(/^Password/) as HTMLInputElement).type).toBe('password')
    expect(form.getByLabelText(/Open INBOX/)).toBeTruthy()
    expect(form.getByLabelText(/Sign-ins per round/)).toBeTruthy()
    expect(form.queryByLabelText(/^Path/)).toBeNull()
    fireEvent.change(kind, { target: { value: 'jmap' } })
    expect((form.getByLabelText(/^Sign-in method/) as HTMLSelectElement).value).toBe('basic')
    expect(form.getByLabelText(/^Path/)).toBeTruthy()
    expect(form.queryByLabelText(/^Encryption/)).toBeNull()
  })

  it('saves the password as typed, spaces included', async () => {
    const calls = serve({ checks: [plain] })
    render(<App />)
    await add()
    fireEvent.change(screen.getByLabelText('Kind'), { target: { value: 'imap' } })
    fireEvent.change(screen.getByLabelText(/^Encryption/), { target: { value: 'starttls' } })
    fireEvent.input(field(/^Port/), { target: { value: '143' } })
    fireEvent.input(field(/^User name/), { target: { value: ' probe@example.org ' } })
    fireEvent.input(field(/^Password/), { target: { value: ' pass word ' } })
    fireEvent.change(screen.getByLabelText(/Open INBOX/), { target: { value: 'on' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save check' }))
    await waitFor(() => expect(saved(calls)).toEqual([{ kind: 'imap', stepSeconds: 0, settings: { port: 143, tls: 'starttls', username: 'probe@example.org', password: ' pass word ', openMailbox: 'on' } }]))
  })

  it('a saved password stays masked and is sent unchanged', async () => {
    const mail = { id: 9, targetId: 2, kind: 'jmap', stepSeconds: 0, enabled: true, label: 'JMAP probe@example.org', settings: { username: 'probe@example.org', password: '••••••' } }
    const calls = serve({ checks: [plain, mail] })
    render(<App />)
    await edit('JMAP probe@example.org')
    expect(field(/^Password/).value).toBe('••••••')
    fireEvent.click(screen.getByRole('button', { name: 'Save check' }))
    await waitFor(() => expect(saved(calls)).toHaveLength(1))
    expect((saved(calls)[0] as any).settings.password).toBe('••••••')
  })
})

describe('the depth of a sign-in check', () => {
  const open = async (kind: string) => {
    render(<App />)
    const form = within(await add())
    fireEvent.change(form.getByLabelText('Kind'), { target: { value: kind } })
    return form
  }

  it('POP3, SMTP and FTP offer the encryption that fits, with the port of each', async () => {
    serve({ checks: [plain] })
    const form = await open('smtp')
    const options = (name: RegExp) => Array.from((form.getByLabelText(name) as HTMLSelectElement).options).map((o) => o.text)
    expect(options(/^Encryption/)).toEqual(['Follow the setting', 'TLS from the start (port 465)', 'STARTTLS (ports 587 and 25)', 'None (no password is sent)'])
    expect(await form.findByText('empty: starttls')).toBeTruthy()
    expect(field(/^Port/).placeholder).toBe('587')
    expect(form.queryByLabelText(/Open INBOX|STAT|folder/)).toBeNull() // an SMTP check has no step after the sign-in
    fireEvent.change(form.getByLabelText('Kind'), { target: { value: 'ftp' } })
    expect(options(/^Encryption/)[1]).toBe('FTPS from the start (port 990)')
    expect(form.getByLabelText(/Ask for the folder/)).toBeTruthy()
    fireEvent.change(form.getByLabelText('Kind'), { target: { value: 'pop3' } })
    expect(form.getByLabelText(/Read the mailbox size/)).toBeTruthy()
  })

  it('stopping at ready asks for no credentials', async () => {
    const calls = serve({ checks: [plain] })
    const form = await open('pop3')
    expect(form.getByLabelText(/^User name/)).toBeTruthy()
    expect(form.queryByLabelText(/How far the check goes/)).toBeNull() // a new check chooses its rungs instead
    only(/Server is ready/)
    expect(form.queryByLabelText(/^User name/)).toBeNull()
    expect(form.queryByLabelText(/^Password/)).toBeNull()
    expect(form.getByLabelText(/Connections per round/)).toBeTruthy()
    expect(form.getByText(/Sends no user name and no password/)).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Save check' }))
    await waitFor(() => expect(saved(calls)).toEqual([{ kind: 'pop3', stepSeconds: 0, settings: { depth: 'ready' } }]))
  })

  it('a wrong sign-in uses an unknown user and warns about the step', async () => {
    const calls = serve({ checks: [plain] })
    const form = await open('ftp')
    only(/Wrong sign-in is refused/)
    expect(form.queryByLabelText(/^Password/)).toBeNull()
    expect(form.queryByLabelText(/^User name/)).toBeNull()
    expect(form.getByLabelText(/Name of the unknown user/)).toBeTruthy()
    expect(form.getByLabelText(/Wrong sign-ins per round/)).toBeTruthy()
    expect(await form.findByText('empty: 1')).toBeTruthy()
    const warning = form.getAllByRole('note').find((n) => /failed sign-in/.test(n.textContent ?? ''))!
    expect(warning.textContent).toContain('at least 300 seconds')
    expect(warning.textContent).not.toContain('lock that account')
    fireEvent.input(form.getByLabelText(/Step in seconds/), { target: { value: '600' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save check' }))
    await waitFor(() => expect(saved(calls)).toEqual([{ kind: 'ftp', stepSeconds: 600, settings: { depth: 'reject' } }]))
  })

  it('a wrong password for the real user needs the user name and warns about a lock', async () => {
    const form = await (async () => { serve({ checks: [plain] }); return open('imap') })()
    only(/Wrong sign-in is refused/)
    fireEvent.change(form.getByLabelText(/^Wrong credentials/), { target: { value: 'wrong_password' } })
    expect(form.getByLabelText(/^User name/)).toBeTruthy()
    expect(form.queryByLabelText(/Name of the unknown user/)).toBeNull()
    expect(form.getAllByRole('note').some((n) => /lock that account/.test(n.textContent ?? ''))).toBe(true)
  })

  it('says that a password is never sent without encryption', async () => {
    serve({ checks: [plain] })
    const form = await open('smtp')
    fireEvent.change(form.getByLabelText(/^Encryption/), { target: { value: 'none' } })
    expect(form.getByRole('alert').textContent).toContain('never sent without encryption')
    only(/Server is ready/)
    expect(form.queryByText(/never sent without encryption/)).toBeNull()
  })

  it('an older check without a depth shows the sign-in and keeps its settings on save', async () => {
    const mail = { id: 9, targetId: 2, kind: 'imap', stepSeconds: 0, enabled: true, label: 'IMAP probe', settings: { username: 'probe', password: '••••••' } }
    const calls = serve({ checks: [plain, mail] })
    render(<App />)
    await edit('IMAP probe')
    expect((screen.getByLabelText(/How far the check goes/) as HTMLSelectElement).value).toBe('')
    fireEvent.click(screen.getByRole('button', { name: 'Save check' }))
    await waitFor(() => expect(saved(calls)).toEqual([{ stepSeconds: 0, settings: { username: 'probe', password: '••••••' } }]))
  })
})

describe('the forms of SSH, SFTP, TLS and socket checks', () => {
  const open = async (kind: string) => {
    serve({ checks: [plain] })
    render(<App />)
    const form = within(await add())
    fireEvent.change(form.getByLabelText('Kind'), { target: { value: kind } })
    return form
  }

  it('an SSH check has no encryption choice and offers the methods and the host key', async () => {
    const form = await open('ssh')
    expect(form.queryByLabelText(/^Encryption/)).toBeNull()
    expect(form.queryByLabelText(/Certificate check/)).toBeNull()
    expect(form.queryByLabelText(/After the sign-in|Ask for the folder|STAT/)).toBeNull()
    const methods = Array.from((form.getByLabelText(/^Sign-in method/) as HTMLSelectElement).options).map((o) => o.text)
    expect(methods).toEqual(['Follow the setting', 'Password', 'Keyboard-interactive', 'Both (a refusal counts as two failed logins)'])
    expect(await form.findByText('empty: password')).toBeTruthy()
    expect(field(/^Port/).placeholder).toBe('22')
    expect(form.getByLabelText(/Fingerprint of the host key/)).toBeTruthy()
  })

  it('an SSH check that stops at ready needs no credentials and keeps the host key', async () => {
    const calls = serve({ checks: [plain] })
    render(<App />)
    const form = within(await add())
    fireEvent.change(form.getByLabelText('Kind'), { target: { value: 'ssh' } })
    only(/Server is ready/)
    expect(form.queryByLabelText(/^Password/)).toBeNull()
    expect(form.queryByLabelText(/^Sign-in method/)).toBeNull()
    expect(form.getByText(/Sends no user name and no password/)).toBeTruthy()
    fireEvent.input(form.getByLabelText(/Fingerprint of the host key/), { target: { value: ' SHA256:abc ' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save check' }))
    await waitFor(() => expect(saved(calls)).toEqual([{ kind: 'ssh', stepSeconds: 0, settings: { depth: 'ready', hostKey: 'SHA256:abc' } }]))
  })

  it('an SFTP check offers the start folder', async () => {
    const form = await open('sftp')
    expect(form.getByLabelText(/After the sign-in/)).toBeTruthy()
  })

  it('a TLS check shows the port of the protocol that starts TLS', async () => {
    const form = await open('tls')
    expect(field(/^Port/).placeholder).toBe('443')
    fireEvent.change(form.getByLabelText(/^Start TLS/), { target: { value: 'imap' } })
    expect(field(/^Port/).placeholder).toBe('143')
    expect(form.queryByLabelText(/^User name/)).toBeNull()
    expect(form.getByLabelText(/Handshakes per round/)).toBeTruthy()
    expect((form.getByLabelText(/Oldest TLS version/) as HTMLSelectElement).options.length).toBe(5)
    expect(await form.findByText('empty: 1.2')).toBeTruthy()
  })

  it('a TLS check saves what was filled in', async () => {
    const calls = serve({ checks: [plain] })
    render(<App />)
    const form = within(await add())
    fireEvent.change(form.getByLabelText('Kind'), { target: { value: 'tls' } })
    fireEvent.change(form.getByLabelText(/^Start TLS/), { target: { value: 'smtp' } })
    fireEvent.change(form.getByLabelText(/Oldest TLS version/), { target: { value: '1.3' } })
    fireEvent.input(form.getByLabelText(/Protocols offered/), { target: { value: 'h2, http/1.1' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save check' }))
    await waitFor(() => expect(saved(calls)).toEqual([{ kind: 'tls', stepSeconds: 0, settings: { starttls: 'smtp', minVersion: '1.3', alpn: 'h2, http/1.1' } }]))
  })

  it('a socket check starts with TCP and keeps the text to send as typed', async () => {
    const calls = serve({ checks: [plain] })
    render(<App />)
    const form = within(await add())
    fireEvent.change(form.getByLabelText('Kind'), { target: { value: 'socket' } })
    expect((form.getByLabelText(/^Protocol/) as HTMLSelectElement).value).toBe('tcp')
    expect(form.getByLabelText(/Exchanges per round/)).toBeTruthy()
    fireEvent.input(field(/^Port/), { target: { value: '6379' } })
    fireEvent.input(form.getByLabelText(/Text to send/), { target: { value: 'PING\\r\\n ' } })
    fireEvent.input(form.getByLabelText(/Expected in the answer/), { target: { value: ' +PONG' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save check' }))
    await waitFor(() => expect(saved(calls)).toEqual([{ kind: 'socket', stepSeconds: 0, settings: { protocol: 'tcp', port: 6379, send: 'PING\\r\\n ', expect: ' +PONG' } }]))
  })
})
