import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/preact'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { Login } from './pages/Auth'
import { Account } from './pages/Account'
import { AppContext, type AppState } from './state'

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

interface Call { key: string; body: any }

/** Answers fetch from a list of handlers per "METHOD path"; each handler may look at the body. */
function routes(map: Record<string, (body: any) => [number, unknown]>): Call[] {
  const calls: Call[] = []
  vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
    const key = `${init?.method ?? 'GET'} ${String(input)}`
    const body = init?.body ? JSON.parse(String(init.body)) : undefined
    calls.push({ key, body })
    const handler = map[key]
    if (!handler) throw new TypeError(`unexpected request ${key}`)
    const [status, out] = handler(body)
    return new Response(status === 204 ? null : JSON.stringify(out), { status })
  })
  return calls
}

const required = { error: { code: 'totp_required', message: 'This account uses two-step sign-in, so a code is needed as well.', hint: 'Type the code.' } }
const wrong = { error: { code: 'invalid_totp', message: 'The code is wrong or no longer valid.', hint: 'Set the clock of the phone to automatic time.' } }

describe('sign-in with two-step sign-in', () => {
  it('asks for the code after the password and sends both', async () => {
    const calls = routes({
      'POST /api/v1/session': (b) => (!b.code ? [401, required] : b.code === '123456' ? [200, { user: { id: 1, name: 'admin', role: 'admin' } }] : [401, wrong]),
    })
    const done = vi.fn()
    render(<Login onDone={done} />)
    fireEvent.input(screen.getByLabelText('User name'), { target: { value: 'admin' } })
    fireEvent.input(screen.getByLabelText('Password'), { target: { value: 'correct horse battery' } })
    fireEvent.submit(screen.getByRole('button', { name: 'Sign in' }).closest('form') as HTMLFormElement)

    const field = await screen.findByLabelText('Code from the app')
    expect(screen.getByRole('heading', { name: 'Two-step sign-in' })).toBeTruthy()
    expect(screen.queryByRole('alert')).toBeNull()
    expect(field.getAttribute('autocomplete')).toBe('one-time-code')
    await waitFor(() => expect(document.activeElement).toBe(field))

    fireEvent.input(field, { target: { value: '000000' } })
    fireEvent.submit(field.closest('form') as HTMLFormElement)
    expect(await screen.findByText('The code is wrong or no longer valid.')).toBeTruthy()

    fireEvent.input(screen.getByLabelText('Code from the app'), { target: { value: '123456' } })
    fireEvent.submit(screen.getByLabelText('Code from the app').closest('form') as HTMLFormElement)
    await waitFor(() => expect(done).toHaveBeenCalled())
    expect(calls.at(-1)?.body).toEqual({ username: 'admin', password: 'correct horse battery', code: '123456' })
  })

  it('takes a recovery code and goes back to the password', async () => {
    routes({ 'POST /api/v1/session': () => [401, required] })
    render(<Login onDone={() => {}} />)
    fireEvent.input(screen.getByLabelText('User name'), { target: { value: 'admin' } })
    fireEvent.input(screen.getByLabelText('Password'), { target: { value: 'correct horse battery' } })
    fireEvent.submit(screen.getByRole('button', { name: 'Sign in' }).closest('form') as HTMLFormElement)
    await screen.findByLabelText('Code from the app')
    fireEvent.click(screen.getByRole('button', { name: 'Use a recovery code' }))
    expect(screen.getByLabelText('Recovery code').getAttribute('placeholder')).toBe('ABCD-EFGH-IJKL-MNOP')
    expect(document.activeElement).toBe(screen.getByLabelText('Recovery code'))
    fireEvent.click(screen.getByRole('button', { name: 'Back to the password' }))
    expect((screen.getByLabelText('Password') as HTMLInputElement).value).toBe('')
  })
})

function renderAccount() {
  const app = { user: { id: 1, name: 'admin', role: 'admin' } } as unknown as AppState
  return render(<AppContext.Provider value={app}><Account /></AppContext.Provider>)
}

describe('account page', () => {
  HTMLDialogElement.prototype.showModal ??= function (this: HTMLDialogElement) { this.setAttribute('open', '') }
  it('sets up an app with the QR code and shows the recovery codes once', async () => {
    let enabled = false
    const calls = routes({
      'GET /api/v1/account/totp': () => [200, { totp: enabled ? { enabled: true, algorithm: 'SHA1', digits: 6, period: 30, recoveryCodesLeft: 2 } : { enabled: false, recoveryCodesLeft: 0 } }],
      'POST /api/v1/account/totp/setup': (b) => (b.password === 'correct horse battery'
        ? [200, { setup: { secret: 'JBSWY3DPEHPK3PXP', uri: 'otpauth://totp/x', qr: 'data:image/svg+xml;base64,PHN2Zy8+', algorithm: 'SHA1', digits: 6, period: 30, expiresAt: '' } }]
        : [403, { error: { code: 'wrong_password', message: 'The password is wrong.', hint: '' } }]),
      'POST /api/v1/account/totp/enable': () => { enabled = true; return [200, { recoveryCodes: ['AAAA-BBBB-CCCC-DDDD', 'EEEE-FFFF-GGGG-HHHH'] }] },
    })
    renderAccount()
    fireEvent.click(await screen.findByRole('button', { name: 'Set up authenticator app' }))
    fireEvent.input(screen.getByLabelText('Password'), { target: { value: 'wrong' } })
    fireEvent.submit(screen.getByRole('button', { name: 'Continue' }).closest('form') as HTMLFormElement)
    expect(await screen.findByText('The password is wrong.')).toBeTruthy()
    fireEvent.input(screen.getByLabelText('Password'), { target: { value: 'correct horse battery' } })
    fireEvent.submit(screen.getByRole('button', { name: 'Continue' }).closest('form') as HTMLFormElement)

    const qr = await screen.findByAltText('QR code for the authenticator app')
    expect(qr.getAttribute('src')).toBe('data:image/svg+xml;base64,PHN2Zy8+')
    expect((screen.getByLabelText('Key') as HTMLInputElement).value).toBe('JBSWY3DPEHPK3PXP')
    fireEvent.input(screen.getByLabelText('First code from the app'), { target: { value: '123456' } })
    fireEvent.submit(screen.getByRole('button', { name: 'Turn on' }).closest('form') as HTMLFormElement)

    expect(await screen.findByText('AAAA-BBBB-CCCC-DDDD')).toBeTruthy()
    expect(calls.find((c) => c.key.endsWith('/enable'))?.body).toEqual({ code: '123456' })
    fireEvent.click(screen.getByRole('button', { name: 'Done' }))
    expect(await screen.findByText('2 unused recovery codes left.', { exact: false })).toBeTruthy()
    expect(screen.queryByText('AAAA-BBBB-CCCC-DDDD')).toBeNull()
  })

  it('turns two-step sign-in off with password and code', async () => {
    let enabled = true
    const calls = routes({
      'GET /api/v1/account/totp': () => [200, { totp: enabled ? { enabled: true, algorithm: 'SHA1', digits: 6, period: 30, recoveryCodesLeft: 0 } : { enabled: false, recoveryCodesLeft: 0 } }],
      'POST /api/v1/account/totp/disable': () => { enabled = false; return [204, null] },
    })
    renderAccount()
    expect(await screen.findByText(/No recovery codes are left/)).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Turn off' }))
    fireEvent.input(screen.getByLabelText('Password'), { target: { value: 'correct horse battery' } })
    fireEvent.click(screen.getByRole('button', { name: 'Use a recovery code' }))
    fireEvent.input(screen.getByLabelText('Recovery code'), { target: { value: 'AAAA-BBBB-CCCC-DDDD' } })
    fireEvent.submit(screen.getByLabelText('Recovery code').closest('form') as HTMLFormElement)
    expect(await screen.findByRole('button', { name: 'Set up authenticator app' })).toBeTruthy()
    expect(calls.find((c) => c.key.endsWith('/disable'))?.body).toEqual({ password: 'correct horse battery', code: 'AAAA-BBBB-CCCC-DDDD' })
  })
})
