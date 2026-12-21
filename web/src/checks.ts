// What the form of a check needs to know about the kinds: which fields a kind has, how the fields turn into the
// own settings of a check and back, and how the answer of a test round reads.
import type { Check, CheckSettings, CheckTestResult } from './api'
import { t } from './i18n'

export type Fields = Record<string, string>

/** The fields of each kind, in the order of the form. */
export const KIND_FIELDS: Record<string, string[]> = {
  icmp: ['count', 'packetSize', 'ipVersion', 'sourceAddress'],
  tcp: ['port', 'lookup', 'count', 'ipVersion', 'sourceAddress'],
  http: ['scheme', 'port', 'path', 'method', 'headers', 'body', 'serverName', 'okStatus', 'expectText', 'followRedirects', 'verifyCertificate', 'lookup', 'count', 'ipVersion', 'sourceAddress'],
  dns: ['name', 'type', 'server', 'expect', 'count', 'ipVersion', 'sourceAddress'],
  imap: ['tls', 'port', 'username', 'password', 'openMailbox', 'serverName', 'verifyCertificate', 'lookup', 'count', 'ipVersion', 'sourceAddress'],
  jmap: ['auth', 'port', 'path', 'username', 'password', 'openMailbox', 'serverName', 'followRedirects', 'verifyCertificate', 'lookup', 'count', 'ipVersion', 'sourceAddress'],
}

/** Fields that hold whole numbers. */
const NUMBERS = new Set(['count', 'packetSize', 'port', 'followRedirects'])

/** What a field shows when nothing was typed and the kind needs a value; the server uses the same defaults. */
export function defaultFields(kind: string): Fields {
  if (kind === 'http') return { scheme: 'https', method: 'GET' }
  if (kind === 'dns') return { type: 'A' }
  if (kind === 'jmap') return { auth: 'basic' }
  return {}
}

/** The form values of the own settings of a check. */
export function fieldsOf(kind: string, settings: CheckSettings | undefined): Fields {
  const out = defaultFields(kind)
  for (const key of KIND_FIELDS[kind] ?? []) {
    const v = settings?.[key]
    if (Array.isArray(v)) out[key] = v.map(String).join('\n')
    else if (typeof v === 'number' || typeof v === 'string') out[key] = String(v)
  }
  return out
}

/** The own settings for the server: only what was filled in. Throws a readable error when a number is not one. */
export function settingsOf(kind: string, f: Fields): CheckSettings {
  const out: CheckSettings = {}
  for (const key of KIND_FIELDS[kind] ?? []) {
    const text = (f[key] ?? '').trim()
    if (key === 'headers') {
      const lines = (f[key] ?? '').split('\n').map((l) => l.trim()).filter(Boolean)
      if (lines.length) out[key] = lines
      continue
    }
    if (key === 'body' || key === 'password') {
      // Sent as typed: spaces at the ends of a password count.
      if ((f[key] ?? '').trim()) out[key] = f[key]
      continue
    }
    if (!text) continue
    if (NUMBERS.has(key)) {
      const n = Number(text)
      if (!Number.isInteger(n)) {
        throw new Error(t('Counts, sizes, ports and steps are whole numbers. Enter digits only, or leave the field empty to follow the setting.'))
      }
      out[key] = n
    } else {
      out[key] = text
    }
  }
  return out
}

/** The median of a list of numbers; NaN for an empty list. */
export function median(values: number[]): number {
  if (!values.length) return NaN
  const s = [...values].sort((a, b) => a - b)
  const mid = Math.floor(s.length / 2)
  return s.length % 2 ? (s[mid] as number) : ((s[mid - 1] as number) + (s[mid] as number)) / 2
}

/** "3 of 3 answered, median 20.0 ms" or, when nothing answered, "0 of 3 answered." with the reason after it. */
export function resultText(r: CheckTestResult, fmt: (ms: number) => string): string {
  const answered = r.rtts.length
  const head = answered
    ? t('{answered} of {sent} answered, median {median}', { answered, sent: r.sent, median: fmt(median(r.rtts)) })
    : t('{answered} of {sent} answered.', { answered, sent: r.sent })
  return r.note ? `${head} ${r.note}` : head
}

/** The label of a check; an older server sends none. */
export function labelOf(c: Check): string {
  return c.label || (c.kind === 'icmp' ? 'Ping' : c.kind)
}
