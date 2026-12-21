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
  imap: ['depth', 'tls', 'port', 'rejectWith', 'invalidUsername', 'username', 'password', 'openMailbox', 'serverName', 'verifyCertificate', 'lookup', 'count', 'ipVersion', 'sourceAddress'],
  jmap: ['depth', 'auth', 'port', 'path', 'rejectWith', 'invalidUsername', 'username', 'password', 'openMailbox', 'serverName', 'followRedirects', 'verifyCertificate', 'lookup', 'count', 'ipVersion', 'sourceAddress'],
  pop3: ['depth', 'tls', 'port', 'rejectWith', 'invalidUsername', 'username', 'password', 'openMailbox', 'serverName', 'verifyCertificate', 'lookup', 'count', 'ipVersion', 'sourceAddress'],
  smtp: ['depth', 'tls', 'port', 'rejectWith', 'invalidUsername', 'username', 'password', 'serverName', 'verifyCertificate', 'lookup', 'count', 'ipVersion', 'sourceAddress'],
  ftp: ['depth', 'tls', 'port', 'rejectWith', 'invalidUsername', 'username', 'password', 'openMailbox', 'serverName', 'verifyCertificate', 'lookup', 'count', 'ipVersion', 'sourceAddress'],
  ssh: ['depth', 'auth', 'port', 'hostKey', 'rejectWith', 'invalidUsername', 'username', 'password', 'lookup', 'count', 'ipVersion', 'sourceAddress'],
  sftp: ['depth', 'auth', 'port', 'hostKey', 'rejectWith', 'invalidUsername', 'username', 'password', 'openMailbox', 'lookup', 'count', 'ipVersion', 'sourceAddress'],
  tls: ['port', 'starttls', 'serverName', 'minVersion', 'alpn', 'verifyCertificate', 'lookup', 'count', 'ipVersion', 'sourceAddress'],
  socket: ['protocol', 'port', 'send', 'expect', 'lookup', 'count', 'ipVersion', 'sourceAddress'],
}

/** The kinds that sign in to a service. A check of these kinds goes as far as its depth says. */
export const LOGIN_KINDS = new Set(['imap', 'jmap', 'pop3', 'smtp', 'ftp', 'ssh', 'sftp'])

/** The depths of a sign-in check: how far it goes. The empty one is what every check was before depths existed. */
export type Depth = '' | 'ready' | 'reject'

/**
 * The fields of a kind that make sense for what the check does. A check that stops at ready sends no credentials, one
 * that signs in with wrong credentials needs no password, and a user name only when the wrong password is the one of
 * that user. rejectWith is what the check uses when its own field is empty: the global setting.
 */
export function visibleFields(kind: string, f: Fields, rejectWith = ''): string[] {
  const all = KIND_FIELDS[kind] ?? []
  if (!LOGIN_KINDS.has(kind)) return all
  const depth = (f.depth ?? '') as Depth
  const way = f.rejectWith || rejectWith || 'unknown_user'
  const drop = new Set<string>()
  if (depth === 'ready') ['auth', 'username', 'password', 'openMailbox', 'rejectWith', 'invalidUsername'].forEach((k) => drop.add(k))
  else if (depth === 'reject') {
    drop.add('password')
    drop.add('openMailbox')
    drop.add(way === 'wrong_password' ? 'invalidUsername' : 'username')
  } else ['rejectWith', 'invalidUsername'].forEach((k) => drop.add(k))
  return all.filter((k) => !drop.has(k))
}

/** Fields that hold whole numbers. */
const NUMBERS = new Set(['count', 'packetSize', 'port', 'followRedirects'])

/** What a field shows when nothing was typed and the kind needs a value; the server uses the same defaults. */
export function defaultFields(kind: string): Fields {
  if (kind === 'http') return { scheme: 'https', method: 'GET' }
  if (kind === 'dns') return { type: 'A' }
  if (kind === 'jmap') return { auth: 'basic' }
  if (kind === 'socket') return { protocol: 'tcp' }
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
    if (key === 'body' || key === 'password' || key === 'send' || (kind === 'socket' && key === 'expect')) {
      // Sent as typed: spaces at the ends of a password or of a text to send count.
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
