import { describe, expect, it } from 'vitest'
import { KIND_FIELDS, visibleFields } from './checks'

describe('the fields a sign-in check shows for its depth', () => {
  const names = (kind: string, f: Record<string, string>, global = '') => visibleFields(kind, f, global)
  it('signs in by default and asks for the credentials', () => {
    const list = names('pop3', {})
    expect(list).toContain('username')
    expect(list).toContain('password')
    expect(list).toContain('openMailbox')
    expect(list).not.toContain('rejectWith')
    expect(list).not.toContain('invalidUsername')
  })
  it('stops at ready without credentials', () => {
    const list = names('imap', { depth: 'ready' })
    for (const gone of ['auth', 'username', 'password', 'openMailbox', 'rejectWith', 'invalidUsername']) expect(list).not.toContain(gone)
    expect(list).toContain('tls')
  })
  it('signs in with wrong credentials: an unknown user, or the real user with a wrong password', () => {
    const unknown = names('ftp', { depth: 'reject' })
    expect(unknown).toContain('invalidUsername')
    expect(unknown).not.toContain('username')
    expect(unknown).not.toContain('password')
    const real = names('ftp', { depth: 'reject', rejectWith: 'wrong_password' })
    expect(real).toContain('username')
    expect(real).not.toContain('invalidUsername')
    expect(names('ftp', { depth: 'reject' }, 'wrong_password')).toContain('username') // the setting decides when the check does not
  })
  it('leaves the other kinds alone', () => {
    expect(names('http', { depth: 'reject' })).toEqual(KIND_FIELDS.http)
  })
})
