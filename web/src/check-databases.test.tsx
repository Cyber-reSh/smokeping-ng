import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/preact'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { App } from './App'
import { ladderChecks, rungsOf, visibleFields } from './checks'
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
const options = (el: HTMLElement) => Array.from((el as HTMLSelectElement).options).map((o) => o.text)

describe('the forms of the database, directory and time checks', () => {
  const open = async (kind: string) => {
    serve({ checks: [ping] })
    render(<App />)
    const form = await add()
    fireEvent.change(form.getByLabelText('Kind'), { target: { value: kind } })
    return form
  }

  it('Redis offers TLS from the start or none, and the port of Redis', async () => {
    const form = await open('redis')
    expect(options(form.getByLabelText(/^Encryption/))).toEqual(['Follow the setting', 'TLS from the start (port 6379 or 6380)', 'None (no password is sent)'])
    await form.findByText('empty: implicit') // the global settings have arrived
    expect(field(/^Port/).placeholder).toBe('6379')
    expect(form.getByLabelText(/User name \(empty: the default user\)/)).toBeTruthy()
    expect(form.queryByLabelText(/^Database/)).toBeNull()
    expect(form.getByLabelText(/Ask PING after the sign-in/)).toBeTruthy()
  })

  it('PostgreSQL names a database, which follows the user name when empty', async () => {
    const form = await open('postgres')
    expect(options(form.getByLabelText(/^Encryption/))).toEqual(['Follow the setting', 'TLS on request (port 5432)', 'None (no password is sent)'])
    await form.findByText('empty: starttls') // the global settings have arrived
    expect(field(/^Port/).placeholder).toBe('5432')
    expect(field(/^Database/).placeholder).toBe('the user name')
  })

  it('LDAP asks for a bind name and has all three modes', async () => {
    const form = await open('ldap')
    expect(options(form.getByLabelText(/^Encryption/))).toHaveLength(4)
    expect(field(/^Bind name/).placeholder).toBe('uid=probe,ou=people,dc=example,dc=org')
    fireEvent.change(form.getByLabelText(/^Encryption/), { target: { value: 'implicit' } })
    expect(field(/^Port/).placeholder).toBe('636')
  })

  it('MySQL has no depth ready, and its ladder signs in on every rung', async () => {
    const form = await open('mysql')
    expect(rungsOf('mysql').map((r) => r.id)).toEqual(['ping', 'login', 'reject'])
    expect(screen.queryByRole('checkbox', { name: /Server is ready/ })).toBeNull()
    expect(screen.queryByRole('checkbox', { name: /Port is open/ })).toBeNull()
    expect(screen.getByText(/blocks the machine after a number of them/)).toBeTruthy()
    expect((rung(/Sign-in works/) as HTMLInputElement).checked).toBe(true)
    expect(form.getByLabelText(/^Database/)).toBeTruthy()
    expect(form.getByLabelText(/^Port/)).toBeTruthy()
  })

  it('MySQL offers no depth ready when a single check is edited', async () => {
    serve({ checks: [{ ...ping, id: 9, kind: 'mysql', label: 'MySQL', settings: { username: 'probe', password: '••••••' } }] })
    render(<App />)
    fireEvent.click(within(await screen.findByRole('article', { name: 'MySQL' })).getByRole('button', { name: 'Edit' }))
    const form = within(await screen.findByRole('form', { name: 'Check settings' }))
    expect(options(form.getByLabelText(/How far the check goes/))).toEqual(['Sign in with the credentials below', 'Sign in with wrong credentials'])
  })

  it('an NTP check has the highest stratum and a port, and no sign-in', async () => {
    const form = await open('ntp')
    expect(field(/^Highest stratum accepted/).max).toBe('15')
    expect(await form.findByText('empty: 15')).toBeTruthy()
    expect(field(/^Port/).placeholder).toBe('123')
    expect(form.getByLabelText(/Requests per round/)).toBeTruthy()
    expect(form.queryByLabelText(/^Password/)).toBeNull()
    expect(form.queryByLabelText(/^Encryption/)).toBeNull()
    expect(rungsOf('ntp').map((r) => r.id)).toEqual(['ping', 'main'])
  })

  it('a PostgreSQL ladder adds the checks with the database only where it is opened', async () => {
    const calls = serve({ checks: [ping] })
    render(<App />)
    const form = await add()
    fireEvent.change(form.getByLabelText('Kind'), { target: { value: 'postgres' } })
    await screen.findByText(/Its step is at least 300 seconds/)
    fireEvent.click(rung(/Server is ready/))
    fireEvent.click(rung(/Wrong sign-in is refused/))
    fireEvent.input(field(/^Database/), { target: { value: 'app' } })
    fireEvent.input(field(/^User name/), { target: { value: 'probe' } })
    fireEvent.input(field(/^Password/), { target: { value: 'secret' } })
    fireEvent.click(screen.getByRole('button', { name: 'Add 3 checks' }))
    await waitFor(() => expect(created(calls)).toHaveLength(3))
    expect(created(calls)).toEqual([
      { kind: 'postgres', stepSeconds: 0, settings: { depth: 'ready' } },
      { kind: 'postgres', stepSeconds: 0, settings: { username: 'probe', password: 'secret', database: 'app' } },
      { kind: 'postgres', stepSeconds: 300, settings: { depth: 'reject' } },
    ])
  })

  it('the old sign-in method follows the setting and a check can allow it', async () => {
    const calls = serve({ checks: [ping] })
    render(<App />)
    const form = await add()
    fireEvent.change(form.getByLabelText('Kind'), { target: { value: 'mysql' } })
    await form.findByText('empty: off')
    expect(options(form.getByLabelText(/^Old sign-in method/))).toEqual(['Follow the setting', 'Refuse mysql_native_password (SHA-1)', 'Allow mysql_native_password (MariaDB needs it)'])
    fireEvent.click(rung(/^1\.\s*Ping/))
    fireEvent.change(form.getByLabelText(/^Old sign-in method/), { target: { value: 'on' } })
    fireEvent.input(field(/^User name/), { target: { value: 'probe' } })
    fireEvent.input(field(/^Password/), { target: { value: 'secret' } })
    fireEvent.click(screen.getByRole('button', { name: 'Add 2 checks' }))
    await waitFor(() => expect(created(calls)).toHaveLength(2))
    expect(created(calls).find((c) => (c as { kind: string }).kind === 'mysql')).toMatchObject({ settings: { legacyLogin: 'on', username: 'probe' } })
    cleanup()
    const pg = await open('postgres')
    expect(options(pg.getByLabelText(/^Old sign-in method/))).toEqual(['Follow the setting', 'Refuse the md5 password (MD5)', 'Allow the md5 password'])
    for (const kind of ['redis', 'ldap', 'imap']) expect(visibleFields(kind, { depth: '' })).not.toContain('legacyLogin')
  })

  it('an NTP check saves its own limit', async () => {
    const calls = serve({ checks: [ping] })
    render(<App />)
    const form = await add()
    fireEvent.change(form.getByLabelText('Kind'), { target: { value: 'ntp' } })
    fireEvent.click(rung(/^1\.\s*Ping/))
    fireEvent.input(field(/^Highest stratum accepted/), { target: { value: '3' } })
    fireEvent.click(screen.getByRole('button', { name: 'Add 2 checks' }))
    await waitFor(() => expect(created(calls)).toHaveLength(2))
    expect(created(calls)[1]).toEqual({ kind: 'ntp', stepSeconds: 0, settings: { maxStratum: 3 } })
  })
})

describe('the fields of the new kinds by depth', () => {
  it('the database goes only where the sign-in opens it', () => {
    expect(visibleFields('postgres', { depth: '' })).toContain('database')
    expect(visibleFields('postgres', { depth: 'ready' })).not.toContain('database')
    expect(visibleFields('mysql', { depth: 'reject' })).not.toContain('database')
    expect(visibleFields('redis', { depth: '' })).not.toContain('database')
  })

  it('the old sign-in method matters wherever a password is answered, not at ready', () => {
    expect(visibleFields('postgres', { depth: '' })).toContain('legacyLogin')
    expect(visibleFields('mysql', { depth: 'reject' })).toContain('legacyLogin')
    expect(visibleFields('postgres', { depth: 'ready' })).not.toContain('legacyLogin')
  })

  it('the MySQL ladder never makes a check that stops at ready', () => {
    const checks = ladderChecks('mysql', { username: 'probe', password: 'pw' }, ['ping', 'login', 'reject'], 3306)
    expect(checks.map((c) => `${c.kind}:${c.settings.depth ?? ''}`)).toEqual(['icmp:', 'mysql:', 'mysql:reject'])
  })
})
