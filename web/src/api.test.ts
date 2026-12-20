import { afterEach, describe, expect, it, vi } from 'vitest'
import { api, ApiError, failureFor, networkFailure, onUnauthenticated } from './api'

afterEach(() => vi.restoreAllMocks())

describe('failureFor', () => {
  it('uses the message and hint of the server', () => {
    const e = failureFor(409, { error: { code: 'duplicate_name', message: 'The name exists.', hint: 'Pick another.' } })
    expect(e).toMatchObject({ code: 'duplicate_name', message: 'The name exists.', hint: 'Pick another.', status: 409 })
  })
  it('explains proxy errors in plain words and keeps the status as a note', () => {
    const e = failureFor(502, null, '<html>Bad gateway</html>')
    expect(e.message).toContain('does not answer')
    expect(e.message).toContain('502')
    expect(e.hint).toContain('spng service')
  })
  it('explains HTML pages that arrive in place of data', () => {
    const e = failureFor(200, null, '<!doctype html><title>Login</title>')
    expect(e.code).toBe('unexpected_page')
    expect(e.hint).toContain('proxy')
  })
  it('never returns a bare status code', () => {
    for (const s of [400, 401, 403, 404, 413, 429, 500, 503]) {
      const e = failureFor(s, null, '')
      expect(e.message.length).toBeGreaterThan(15)
      expect(e.message).not.toBe(String(s))
    }
  })
})

describe('networkFailure', () => {
  it('names a timeout', () => {
    expect(networkFailure(new DOMException('x', 'AbortError')).code).toBe('timeout')
  })
  it('names an unreachable server', () => {
    const e = networkFailure(new TypeError('Failed to fetch'))
    expect(e.code).toBe('network')
    expect(e.message).toContain('cannot be reached')
  })
})

function mockFetch(status: number, body: string) {
  return vi.spyOn(globalThis, 'fetch').mockImplementation(async () => new Response(status === 204 ? null : body, { status }))
}

describe('request', () => {
  it('returns parsed JSON', async () => {
    mockFetch(200, '{"setupRequired":false,"version":"1","language":"en"}')
    expect((await api.status()).version).toBe('1')
  })
  it('throws an ApiError with the server message', async () => {
    mockFetch(422, '{"error":{"code":"validation","message":"Bad value.","hint":"Fix it."}}')
    await expect(api.detect('x')).rejects.toMatchObject({ message: 'Bad value.', hint: 'Fix it.' })
  })
  it('turns a network failure into a readable error', async () => {
    vi.spyOn(globalThis, 'fetch').mockRejectedValue(new TypeError('Failed to fetch'))
    await expect(api.targets()).rejects.toBeInstanceOf(ApiError)
  })
  it('tells listeners when the session has ended, except for the session call itself', async () => {
    const seen = vi.fn()
    const off = onUnauthenticated(seen)
    mockFetch(401, '{"error":{"code":"unauthenticated","message":"Sign in.","hint":""}}')
    await expect(api.targets()).rejects.toBeInstanceOf(ApiError)
    expect(seen).toHaveBeenCalledTimes(1)
    await expect(api.me()).rejects.toBeInstanceOf(ApiError)
    expect(seen).toHaveBeenCalledTimes(1)
    off()
  })
  it('gives detect answers real lists even when the server leaves them out', async () => {
    mockFetch(200, '{"name":"a","host":"a","reachable":true}')
    const r = await api.detect('a')
    expect(r.notes).toEqual([])
    expect(r.checks).toEqual([])
    expect(r.addresses).toEqual([])
  })
  it('accepts 204 without a body', async () => {
    mockFetch(204, '')
    await expect(api.deleteTarget(3)).resolves.toBeNull()
  })
  it('sends JSON with the right header', async () => {
    const spy = mockFetch(200, '{}')
    await api.login('a', 'b')
    const init = spy.mock.calls[0]![1]!
    expect(init.method).toBe('POST')
    expect((init.headers as Record<string, string>)['Content-Type']).toBe('application/json')
    expect(init.body).toBe('{"username":"a","password":"b"}')
  })
  it('names the JSON type on a change without a body, which the server asks for', async () => {
    const spy = mockFetch(200, '{}')
    await api.issueToken(3)
    const init = spy.mock.calls[0]![1]!
    expect((init.headers as Record<string, string>)['Content-Type']).toBe('application/json')
    expect(init.body).toBeUndefined()
  })
})

describe('an answer that stops halfway', () => {
  it('ends as a readable error', async () => {
    const resp = new Response('{}', { status: 200 })
    vi.spyOn(resp, 'text').mockRejectedValue(new DOMException('stopped', 'AbortError'))
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(resp)
    await expect(api.status()).rejects.toMatchObject({ code: 'timeout' })
  })
})
