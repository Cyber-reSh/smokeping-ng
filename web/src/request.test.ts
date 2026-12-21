import { describe, expect, it } from 'vitest'
import { authHeader, base64, fmtSize, joinHeaders, joinQuery, parseHeaders, prettyJson, splitQuery } from './request'

describe('the query of a path', () => {
  it('splits into rows and decodes them', () => {
    expect(splitQuery('/search?q=a%20b&page=2&flag')).toEqual({
      base: '/search',
      rows: [{ name: 'q', value: 'a b' }, { name: 'page', value: '2' }, { name: 'flag', value: '' }],
    })
    expect(splitQuery('/health')).toEqual({ base: '/health', rows: [] })
  })
  it('joins rows with encoding and leaves unnamed rows out', () => {
    expect(joinQuery('/x', [{ name: 'q', value: 'a b&c' }, { name: '', value: 'lost' }, { name: 'n', value: '' }])).toBe('/x?q=a%20b%26c&n=')
    expect(joinQuery('/x', [])).toBe('/x')
  })
  it('survives a round trip', () => {
    const path = '/a/b?x=1%2B2&y=%C3%A4'
    const { base, rows } = splitQuery(path)
    expect(joinQuery(base, rows)).toBe(path)
  })
  it('keeps a text that is no valid encoding', () => {
    expect(splitQuery('/x?a=%E0%A4%A').rows[0]?.value).toBe('%E0%A4%A')
  })
})

describe('headers as rows', () => {
  it('parses lines and joins them again', () => {
    const rows = parseHeaders('Accept: application/json\n\n X-Token :  abc:def \nbroken')
    expect(rows).toEqual([{ name: 'Accept', value: 'application/json' }, { name: 'X-Token', value: 'abc:def' }, { name: 'broken', value: '' }])
    expect(joinHeaders(rows.slice(0, 2))).toBe('Accept: application/json\nX-Token: abc:def')
  })
  it('leaves rows without a name out', () => {
    expect(joinHeaders([{ name: ' ', value: 'x' }, { name: 'A', value: 'b' }])).toBe('A: b')
  })
})

describe('the helpers for authorization', () => {
  it('writes a bearer token, a basic authorization and an API key', () => {
    expect(authHeader('bearer', ' tok ', '')).toEqual({ name: 'Authorization', value: 'Bearer tok' })
    expect(authHeader('basic', 'user', 'pa:ss')).toEqual({ name: 'Authorization', value: 'Basic dXNlcjpwYTpzcw==' })
    expect(authHeader('apikey', 'X-Api-Key', 'k')).toEqual({ name: 'X-Api-Key', value: 'k' })
  })
  it('encodes non-ASCII text as UTF-8', () => {
    expect(base64('ä:ö')).toBe('w6Q6w7Y=')
  })
})

describe('small helpers', () => {
  it('formats JSON and refuses what is no JSON', () => {
    expect(prettyJson('{"a":1}')).toBe('{\n  "a": 1\n}')
    expect(prettyJson('{nope')).toBeNull()
  })
  it('writes sizes for people', () => {
    expect([fmtSize(12), fmtSize(1536), fmtSize(3 * 1024 * 1024)]).toEqual(['12 B', '1.5 KB', '3.0 MB'])
  })
})
