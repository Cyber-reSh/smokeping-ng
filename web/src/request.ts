// Helpers of the request editor: the query of a path as rows, the headers as rows, the helpers for authorization.

export interface Row {
  name: string
  value: string
}

/** The text a saved secret is shown as; it stays as it is until a new value is typed. */
export const MASK = '••••••'

/** Splits "/search?q=a%20b&page=2" into the path and the rows of its query; the rows are decoded. */
export function splitQuery(path: string): { base: string; rows: Row[] } {
  const at = path.indexOf('?')
  if (at < 0) return { base: path, rows: [] }
  const rows = path.slice(at + 1).split('&').filter(Boolean).map((part) => {
    const eq = part.indexOf('=')
    const name = eq < 0 ? part : part.slice(0, eq)
    const value = eq < 0 ? '' : part.slice(eq + 1)
    return { name: decode(name), value: decode(value) }
  })
  return { base: path.slice(0, at), rows }
}

/** The path with the rows as its query; rows without a name are left out. */
export function joinQuery(base: string, rows: Row[]): string {
  const query = rows.filter((r) => r.name.trim()).map((r) => `${encodeURIComponent(r.name.trim())}=${encodeURIComponent(r.value)}`).join('&')
  return query ? `${base}?${query}` : base
}

function decode(text: string): string {
  try { return decodeURIComponent(text.replace(/\+/g, ' ')) } catch { return text }
}

/** The headers, one "Name: value" per line, as rows. A line without a colon becomes a name with no value. */
export function parseHeaders(text: string): Row[] {
  return text.split('\n').map((l) => l.trim()).filter(Boolean).map((line) => {
    const at = line.indexOf(':')
    return at < 0 ? { name: line, value: '' } : { name: line.slice(0, at).trim(), value: line.slice(at + 1).trim() }
  })
}

/** The rows as lines "Name: value"; rows without a name are left out. */
export function joinHeaders(rows: Row[]): string {
  return rows.filter((r) => r.name.trim()).map((r) => `${r.name.trim()}: ${r.value.trim()}`).join('\n')
}

export type AuthKind = 'bearer' | 'basic' | 'apikey'

/** The header a helper adds. For basic authorization the user and the password become the base64 text of "user:password". */
export function authHeader(kind: AuthKind, a: string, b: string): Row {
  switch (kind) {
    case 'bearer': return { name: 'Authorization', value: `Bearer ${a.trim()}` }
    case 'basic': return { name: 'Authorization', value: `Basic ${base64(`${a}:${b}`)}` }
    default: return { name: a.trim(), value: b }
  }
}

/** Base64 of a text, with the bytes of UTF-8. */
export function base64(text: string): string {
  const bytes = new TextEncoder().encode(text)
  let bin = ''
  for (const b of bytes) bin += String.fromCharCode(b)
  return btoa(bin)
}

/** The text of a JSON document with indentation, or null when it is no JSON. */
export function prettyJson(text: string): string | null {
  try { return JSON.stringify(JSON.parse(text), null, 2) } catch { return null }
}

/** The methods that can carry a body. */
export const BODY_METHODS = ['POST', 'PUT', 'PATCH', 'DELETE']

/** Bytes written for people: 1.4 KB, 12 B. */
export function fmtSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
  return `${(bytes / 1024 / 1024).toFixed(1)} MB`
}
