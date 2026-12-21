import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/preact'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { App } from './App'
import { ping, prepare, serve, type Call } from './test-api'

beforeEach(() => prepare('/targets/2?tab=checks'))
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  history.pushState(null, '', '/')
})

const add = async () => {
  fireEvent.click(await screen.findByRole('button', { name: 'Add check' }))
  return within(await screen.findByRole('form', { name: 'Check settings' }))
}
const field = (label: RegExp) => screen.getByLabelText(label) as HTMLInputElement
const rung = (name: RegExp) => screen.getByRole('checkbox', { name })
const created = (calls: Call[]) => calls.filter((c) => c.method === 'POST' && /\/targets\/2\/checks$/.test(c.url)).map((c) => c.body)

describe('the ladder of a service', () => {
  it('adds one check per ticked rung, from the simplest to the deepest', async () => {
    const calls = serve({ checks: [ping] })
    render(<App />)
    const form = await add()
    fireEvent.change(form.getByLabelText('Kind'), { target: { value: 'imap' } })
    expect((rung(/Sign-in works/) as HTMLInputElement).checked).toBe(true) // what every IMAP check did before
    await screen.findByText(/Its step is at least 300 seconds/) // the global settings have arrived
    for (const name of [/^1\.\s*Ping/, /Port is open/, /Server is ready/, /Wrong sign-in is refused/]) fireEvent.click(rung(name))
    fireEvent.change(form.getByLabelText(/^Encryption/), { target: { value: 'starttls' } })
    fireEvent.input(field(/^Port/), { target: { value: '143' } })
    fireEvent.input(field(/^User name/), { target: { value: 'probe' } })
    fireEvent.input(field(/^Password/), { target: { value: 'secret' } })
    expect(screen.getByRole('button', { name: 'Add 5 checks' })).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Add 5 checks' }))
    await waitFor(() => expect(created(calls)).toHaveLength(5))
    const imap = { tls: 'starttls', port: 143 }
    expect(created(calls)).toEqual([
      { kind: 'icmp', stepSeconds: 0, settings: {} },
      { kind: 'tcp', stepSeconds: 0, settings: { port: 143 } },
      { kind: 'imap', stepSeconds: 0, settings: { ...imap, depth: 'ready' } }, // no credentials on the way to ready
      { kind: 'imap', stepSeconds: 0, settings: { ...imap, username: 'probe', password: 'secret' } },
      { kind: 'imap', stepSeconds: 300, settings: { ...imap, depth: 'reject' } }, // the shortest step of wrong sign-ins, and no password
    ])
  })

  it('a website can add the ping and the port in front of the request', async () => {
    const calls = serve({ checks: [ping] })
    render(<App />)
    const form = await add()
    fireEvent.change(form.getByLabelText('Kind'), { target: { value: 'http' } })
    fireEvent.click(rung(/^1\.\s*Ping/))
    fireEvent.click(rung(/Port is open/))
    fireEvent.change(form.getByLabelText(/^Scheme/), { target: { value: 'http' } })
    fireEvent.input(form.getByLabelText(/^Path/), { target: { value: '/health' } })
    fireEvent.click(screen.getByRole('button', { name: 'Add 3 checks' }))
    await waitFor(() => expect(created(calls)).toHaveLength(3))
    expect(created(calls)).toEqual([
      { kind: 'icmp', stepSeconds: 0, settings: {} },
      { kind: 'tcp', stepSeconds: 0, settings: { port: 80 } }, // the usual port of the scheme
      { kind: 'http', stepSeconds: 0, settings: { scheme: 'http', method: 'GET', path: '/health' } },
    ])
  })

  it('a check of one rung keeps the old button and the old body', async () => {
    const calls = serve({ checks: [ping] })
    render(<App />)
    const form = await add()
    fireEvent.change(form.getByLabelText('Kind'), { target: { value: 'tls' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save check' }))
    await waitFor(() => expect(created(calls)).toEqual([{ kind: 'tls', stepSeconds: 0, settings: {} }]))
  })

  it('asks for at least one rung', async () => {
    const calls = serve({ checks: [ping] })
    render(<App />)
    const form = await add()
    fireEvent.change(form.getByLabelText('Kind'), { target: { value: 'ssh' } })
    fireEvent.click(rung(/Sign-in works/))
    fireEvent.click(screen.getByRole('button', { name: 'Save check' }))
    expect(await screen.findByText('Tick at least one check to add.')).toBeTruthy()
    expect(created(calls)).toHaveLength(0)
  })

  it('says how many checks were added when a later one fails', async () => {
    let posts = 0
    const calls = serve({
      checks: [ping],
      respond: (c) => {
        if (c.method === 'POST' && /\/targets\/2\/checks$/.test(c.url) && ++posts === 2) {
          return new Response(JSON.stringify({ error: { code: 'invalid_port', message: 'The port is wrong.', hint: 'Use a port from 1 to 65535.' } }), { status: 400 })
        }
        return undefined
      },
    })
    render(<App />)
    const form = await add()
    fireEvent.change(form.getByLabelText('Kind'), { target: { value: 'ssh' } })
    fireEvent.click(rung(/^1\.\s*Ping/))
    fireEvent.click(rung(/Port is open/))
    fireEvent.click(screen.getByRole('button', { name: 'Add 3 checks' }))
    expect(await screen.findByText(/1 checks were added before the next one failed/)).toBeTruthy()
    expect(screen.getByText(/The port is wrong/)).toBeTruthy()
    expect(created(calls).map((c: any) => c.kind)).toEqual(['icmp', 'tcp'])
  })

  it('editing a check keeps the choice of its depth and shows no ladder', async () => {
    const mail = { id: 9, targetId: 2, kind: 'imap', stepSeconds: 0, enabled: true, label: 'IMAP probe', settings: { username: 'probe', password: '••••••' } }
    serve({ checks: [ping, mail] })
    render(<App />)
    fireEvent.click(within(await screen.findByRole('article', { name: 'IMAP probe' })).getByRole('button', { name: 'Edit' }))
    await screen.findByRole('form', { name: 'Check settings' })
    expect(screen.queryByText('Checks to add for this service')).toBeNull()
    expect(screen.getByLabelText(/How far the check goes/)).toBeTruthy()
  })
})

describe('the editor of a request', () => {
  const open = async () => {
    const calls = serve({ checks: [ping] })
    render(<App />)
    const form = await add()
    fireEvent.change(form.getByLabelText('Kind'), { target: { value: 'http' } })
    return { calls, form }
  }

  it('sends no body with GET and offers the type of the body with POST', async () => {
    const { form } = await open()
    expect(form.getByText(/sends no body/)).toBeTruthy()
    expect(form.queryByLabelText('Body type')).toBeNull()
    fireEvent.change(form.getByLabelText('Method'), { target: { value: 'PUT' } })
    expect(form.queryByText(/sends no body/)).toBeNull()
    expect(Array.from((form.getByLabelText('Body type') as HTMLSelectElement).options).map((o) => o.text)).toEqual(['Text as it is', 'JSON', 'Form (name=value&…)'])
    expect(Array.from((form.getByLabelText('Method') as HTMLSelectElement).options).map((o) => o.value)).toEqual(['GET', 'HEAD', 'POST', 'PUT', 'PATCH', 'DELETE', 'OPTIONS'])
  })

  it('writes the parameters into the path and reads them back from it', async () => {
    const { form } = await open()
    fireEvent.input(form.getByLabelText(/^Path/), { target: { value: '/search?q=a%20b' } })
    expect(field(/^Parameter: name 1/).value).toBe('q')
    expect(field(/^Parameter: value 1/).value).toBe('a b')
    fireEvent.click(form.getByRole('button', { name: 'Add parameter' }))
    fireEvent.input(field(/^Parameter: name 2/), { target: { value: 'page' } })
    fireEvent.input(field(/^Parameter: value 2/), { target: { value: '2&3' } })
    expect(field(/^Path/).value).toBe('/search?q=a%20b&page=2%263')
    fireEvent.click(form.getByRole('button', { name: 'Remove q' }))
    expect(field(/^Path/).value).toBe('/search?page=2%263')
  })

  it('adds an authorization header and keeps its secret out of the page text', async () => {
    const { form } = await open()
    fireEvent.change(form.getByLabelText('Add authorization'), { target: { value: 'basic' } })
    fireEvent.input(form.getByLabelText('User name'), { target: { value: 'api' } })
    fireEvent.input(form.getByLabelText('Password'), { target: { value: 'pa:ss' } })
    fireEvent.click(form.getByRole('button', { name: 'Add the header' }))
    expect(field(/^Header: name 1/).value).toBe('Authorization')
    expect(field(/^Header: value 1/).value).toBe('Basic YXBpOnBhOnNz')
    fireEvent.change(form.getByLabelText('Add authorization'), { target: { value: 'bearer' } })
    expect((form.getByLabelText('Token') as HTMLInputElement).type).toBe('password')
  })

  it('judges the JSON body and formats it', async () => {
    const { form } = await open()
    fireEvent.change(form.getByLabelText('Method'), { target: { value: 'POST' } })
    fireEvent.change(form.getByLabelText('Body type'), { target: { value: 'json' } })
    const body = form.getByLabelText('Body', { selector: 'textarea' }) as HTMLTextAreaElement
    fireEvent.input(body, { target: { value: '{"a":' } })
    expect((await form.findByRole('alert')).textContent).toContain('no valid JSON')
    expect((form.getByRole('button', { name: 'Format the JSON' }) as HTMLButtonElement).disabled).toBe(true)
    fireEvent.input(body, { target: { value: '{"a":1}' } })
    fireEvent.click(form.getByRole('button', { name: 'Format the JSON' }))
    expect((form.getByLabelText('Body', { selector: 'textarea' }) as HTMLTextAreaElement).value).toBe('{\n  "a": 1\n}')
  })

  it('saves the request with the checks of the answer', async () => {
    const { calls, form } = await open()
    fireEvent.change(form.getByLabelText('Method'), { target: { value: 'POST' } })
    fireEvent.change(form.getByLabelText('Body type'), { target: { value: 'json' } })
    fireEvent.input(form.getByLabelText('Body', { selector: 'textarea' }), { target: { value: '{"ping":true}' } })
    fireEvent.input(form.getByLabelText(/Pattern the answer must match/), { target: { value: '"ok":\\s*true' } })
    fireEvent.input(form.getByLabelText(/Fields of a JSON answer/), { target: { value: 'data.status=ok\n\ndata.items[0]\n' } })
    fireEvent.input(form.getByLabelText(/Headers of the answer/), { target: { value: 'X-Api-Version: 2' } })
    fireEvent.change(form.getByLabelText(/^HTTP version/), { target: { value: '2' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save check' }))
    await waitFor(() => expect(created(calls)).toHaveLength(1))
    expect(created(calls)[0]).toEqual({
      kind: 'http',
      stepSeconds: 0,
      settings: {
        scheme: 'https', method: 'POST', bodyType: 'json', body: '{"ping":true}', expectRegex: '"ok":\\s*true',
        expectJson: ['data.status=ok', 'data.items[0]'], expectHeader: ['X-Api-Version: 2'], httpVersion: '2',
      },
    })
  })

  it('drops the body when the method does not carry one', async () => {
    const { calls, form } = await open()
    fireEvent.change(form.getByLabelText('Method'), { target: { value: 'POST' } })
    fireEvent.input(form.getByLabelText('Body', { selector: 'textarea' }), { target: { value: 'x' } })
    fireEvent.change(form.getByLabelText('Method'), { target: { value: 'GET' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save check' }))
    await waitFor(() => expect(created(calls)).toHaveLength(1))
    expect((created(calls)[0] as any).settings.body).toBeUndefined()
  })

  it('shows what the answer of a test looked like', async () => {
    const answer = { protocol: 'HTTP/2.0', status: 200, contentType: 'application/json', size: 2048, snippet: '{"status":"ok"}' }
    const { form } = await (async () => {
      serve({
        checks: [ping],
        respond: (c) => (c.method === 'POST' && /\/checks\/test$/.test(c.url)
          ? new Response(JSON.stringify({ result: { sent: 1, rtts: [20], lossPercent: 0, note: '', stages: { connect: 5, tls: 8, work: 7 }, answer } }))
          : undefined),
      })
      render(<App />)
      const form = await add()
      fireEvent.change(form.getByLabelText('Kind'), { target: { value: 'http' } })
      return { form }
    })()
    fireEvent.click(form.getByRole('button', { name: 'Test now' }))
    const panel = await screen.findByLabelText('The answer of the test')
    expect(panel.textContent).toContain('200')
    expect(panel.textContent).toContain('HTTP/2.0')
    expect(panel.textContent).toContain('2.0 KB')
    expect(panel.textContent).toContain('{"status":"ok"}')
    expect(screen.getByRole('img', { name: /Time per stage/ })).toBeTruthy()
  })
})
