// What the form of a check needs to know about the kinds: which fields a kind has, how the fields turn into the
// own settings of a check and back, and how the answer of a test round reads.
import type { Check, CheckSettings, CheckTestResult } from './api'
import { t } from './i18n'
import { BODY_METHODS } from './request'

export type Fields = Record<string, string>

/** The fields of each kind, in the order of the form. */
export const KIND_FIELDS: Record<string, string[]> = {
  icmp: ['count', 'packetSize', 'ipVersion', 'sourceAddress'],
  tcp: ['port', 'lookup', 'count', 'ipVersion', 'sourceAddress'],
  http: ['scheme', 'port', 'serverName', 'method', 'path', 'headers', 'bodyType', 'body', 'okStatus', 'expectText', 'expectRegex', 'expectJson', 'expectHeader', 'followRedirects', 'httpVersion', 'verifyCertificate', 'lookup', 'count', 'ipVersion', 'sourceAddress'],
  dns: ['name', 'type', 'server', 'expect', 'count', 'ipVersion', 'sourceAddress'],
  imap: ['depth', 'tls', 'port', 'rejectWith', 'invalidUsername', 'username', 'password', 'openMailbox', 'serverName', 'verifyCertificate', 'lookup', 'count', 'ipVersion', 'sourceAddress'],
  jmap: ['depth', 'auth', 'port', 'path', 'rejectWith', 'invalidUsername', 'username', 'password', 'openMailbox', 'serverName', 'followRedirects', 'verifyCertificate', 'lookup', 'count', 'ipVersion', 'sourceAddress'],
  pop3: ['depth', 'tls', 'port', 'rejectWith', 'invalidUsername', 'username', 'password', 'openMailbox', 'serverName', 'verifyCertificate', 'lookup', 'count', 'ipVersion', 'sourceAddress'],
  smtp: ['depth', 'tls', 'port', 'rejectWith', 'invalidUsername', 'username', 'password', 'serverName', 'verifyCertificate', 'lookup', 'count', 'ipVersion', 'sourceAddress'],
  ftp: ['depth', 'tls', 'port', 'rejectWith', 'invalidUsername', 'username', 'password', 'openMailbox', 'serverName', 'verifyCertificate', 'lookup', 'count', 'ipVersion', 'sourceAddress'],
  ssh: ['depth', 'auth', 'port', 'hostKey', 'rejectWith', 'invalidUsername', 'username', 'password', 'lookup', 'count', 'ipVersion', 'sourceAddress'],
  sftp: ['depth', 'auth', 'port', 'hostKey', 'rejectWith', 'invalidUsername', 'username', 'password', 'openMailbox', 'lookup', 'count', 'ipVersion', 'sourceAddress'],
  redis: ['depth', 'tls', 'port', 'rejectWith', 'invalidUsername', 'username', 'password', 'openMailbox', 'serverName', 'verifyCertificate', 'lookup', 'count', 'ipVersion', 'sourceAddress'],
  postgres: ['depth', 'tls', 'port', 'database', 'legacyLogin', 'rejectWith', 'invalidUsername', 'username', 'password', 'openMailbox', 'serverName', 'verifyCertificate', 'lookup', 'count', 'ipVersion', 'sourceAddress'],
  mysql: ['depth', 'tls', 'port', 'database', 'legacyLogin', 'rejectWith', 'invalidUsername', 'username', 'password', 'openMailbox', 'serverName', 'verifyCertificate', 'lookup', 'count', 'ipVersion', 'sourceAddress'],
  ldap: ['depth', 'tls', 'port', 'rejectWith', 'invalidUsername', 'username', 'password', 'openMailbox', 'serverName', 'verifyCertificate', 'lookup', 'count', 'ipVersion', 'sourceAddress'],
  ntp: ['port', 'maxStratum', 'lookup', 'count', 'ipVersion', 'sourceAddress'],
  tls: ['port', 'starttls', 'serverName', 'minVersion', 'alpn', 'verifyCertificate', 'lookup', 'count', 'ipVersion', 'sourceAddress'],
  socket: ['protocol', 'port', 'send', 'expect', 'lookup', 'count', 'ipVersion', 'sourceAddress'],
}

/** The kinds that sign in to a service. A check of these kinds goes as far as its depth says. */
export const LOGIN_KINDS = new Set(['imap', 'jmap', 'pop3', 'smtp', 'ftp', 'ssh', 'sftp', 'redis', 'postgres', 'mysql', 'ldap'])

/** The depths of a sign-in check: how far it goes. The empty one is what every check was before depths existed. */
export type Depth = '' | 'ready' | 'reject'

/**
 * The kinds that have no depth ready. A MySQL server counts a connection that ends before the sign-in as a connection
 * error and blocks the machine after max_connect_errors of them, so the check always goes as far as a sign-in.
 */
export const NO_READY_KINDS = new Set(['mysql'])

/** What the depth ready does in a kind: PostgreSQL has to name a user in its start-up message. */
export function readyHelp(kind: string): string {
  return kind === 'postgres'
    ? 'Agrees on TLS and starts the sign-in with a name that is no account, then stops when the server asks for the password. No password is sent.'
    : 'Encryption, greeting and capabilities. Sends no user name and no password.'
}

/** The kinds that open a database after the sign-in. */
export const DATABASE_KINDS = new Set(['postgres', 'mysql'])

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
  if (depth === 'ready') ['auth', 'username', 'password', 'openMailbox', 'rejectWith', 'invalidUsername', 'database', 'legacyLogin'].forEach((k) => drop.add(k))
  else if (depth === 'reject') {
    drop.add('password')
    drop.add('openMailbox')
    drop.add('database')
    drop.add(way === 'wrong_password' ? 'invalidUsername' : 'username')
  } else ['rejectWith', 'invalidUsername'].forEach((k) => drop.add(k))
  return all.filter((k) => !drop.has(k))
}

/** Fields that hold whole numbers. */
const NUMBERS = new Set(['count', 'packetSize', 'port', 'followRedirects', 'maxStratum'])

/** Fields that hold one entry per line and are sent as a list. */
const LINES = new Set(['headers', 'expectJson', 'expectHeader'])

/** What a field shows when nothing was typed and the kind needs a value; the server uses the same defaults. */
export function defaultFields(kind: string): Fields {
  if (kind === 'http') return { scheme: 'https', method: 'GET', bodyType: 'raw' }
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
export function settingsOf(kind: string, f: Fields, only?: string[]): CheckSettings {
  const out: CheckSettings = {}
  for (const key of only ?? KIND_FIELDS[kind] ?? []) {
    const text = (f[key] ?? '').trim()
    if (LINES.has(key)) {
      const lines = (f[key] ?? '').split('\n').map((l) => l.trim()).filter(Boolean)
      if (lines.length) out[key] = lines
      continue
    }
    if (kind === 'http' && (key === 'body' || key === 'bodyType') && !BODY_METHODS.includes(f.method || 'GET')) continue
    if (kind === 'http' && key === 'bodyType' && (!(f.body ?? '').trim() || text === 'raw')) continue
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

/** The sections of the form, in order: each has the fields it shows, as far as the kind has them. */
export const SECTIONS: Array<{ id: string; title: string; keys: string[] }> = [
  { id: 'question', title: 'The question', keys: ['name', 'type', 'server'] },
  { id: 'where', title: 'Where it connects', keys: ['scheme', 'tls', 'starttls', 'protocol', 'port', 'serverName', 'hostKey', 'minVersion', 'alpn'] },
  { id: 'signin', title: 'Sign-in', keys: ['depth', 'auth', 'username', 'password', 'database', 'legacyLogin', 'rejectWith', 'invalidUsername', 'openMailbox'] },
  { id: 'request', title: 'Request', keys: ['method', 'path', 'headers', 'bodyType', 'body', 'send'] },
  { id: 'answer', title: 'A good answer', keys: ['okStatus', 'expectText', 'expectRegex', 'expectJson', 'expectHeader', 'expect'] },
  { id: 'measuring', title: 'Measuring', keys: ['maxStratum', 'count', 'packetSize', 'lookup', 'ipVersion', 'sourceAddress', 'httpVersion', 'verifyCertificate', 'followRedirects'] },
]

/** The step of a check that goes with one rung of the ladder of a service. */
export type RungId = 'ping' | 'port' | 'ready' | 'login' | 'reject' | 'main'

export interface Rung {
  id: RungId
  label: string
  help: string
}

/**
 * The rungs of the ladder of a service: from the simplest question to the deepest, every one a check of its own, so a
 * graph shows where the time gets lost. A kind without a ladder returns an empty list.
 */
export function rungsOf(kind: string): Rung[] {
  const ping: Rung = { id: 'ping', label: 'Ping', help: 'Does the host answer at all?' }
  const port: Rung = { id: 'port', label: 'Port is open', help: 'How long does the connection to the port take?' }
  if (LOGIN_KINDS.has(kind)) {
    // A MySQL server counts a connection that ends before the sign-in as an error and blocks the machine after a
    // number of them: its ladder starts the sign-in on every rung that connects.
    const noReady = NO_READY_KINDS.has(kind)
    return [
      ping,
      ...(noReady ? [] : [port, { id: 'ready' as const, label: 'Server is ready', help: readyHelp(kind) }]),
      { id: 'login', label: 'Sign-in works', help: 'Signs in with the user name and password below.' },
      { id: 'reject', label: 'Wrong sign-in is refused', help: 'Measures how long the server needs to refuse. Every round is a failed sign-in in the log of the server.' },
    ]
  }
  if (kind === 'ntp') return [ping, { id: 'main', label: 'Time request', help: 'Asks the server for the time and measures the answer; a server without a time source of its own counts as lost.' }]
  if (kind === 'http') return [ping, port, { id: 'main', label: 'The request below', help: 'The request, with the answer it must get.' }]
  if (kind === 'tls') return [ping, port, { id: 'main', label: 'TLS handshake and certificate', help: 'Handshake time and the end of the certificate.' }]
  if (kind === 'socket') return [ping, { id: 'main', label: 'Request and answer on the port', help: 'The text below and the answer it must get.' }]
  return []
}

/** The rungs ticked at first: the one check every kind made before. The others are one click away. */
export function defaultRungs(kind: string): RungId[] {
  if (LOGIN_KINDS.has(kind)) return ['login']
  return rungsOf(kind).some((r) => r.id === 'main') ? ['main'] : []
}

/** What one rung creates: the kind and the own settings of its check. */
export interface RungCheck {
  rung: RungId
  kind: string
  settings: CheckSettings
  /** The check needs the step to be at least the one of wrong sign-ins. */
  wrongLogin?: boolean
}

/**
 * The checks the ticked rungs create. port is the port of the service (the one of the form or the usual one) and
 * rejectWith the global way of wrong sign-ins. Ready and wrong sign-in carry no secrets they do not need.
 */
export function ladderChecks(kind: string, f: Fields, ticked: RungId[], port: number, rejectWith = ''): RungCheck[] {
  const out: RungCheck[] = []
  const depths = ticked.filter((r) => r === 'ready' || r === 'login' || r === 'reject').length
  for (const r of rungsOf(kind)) {
    if (!ticked.includes(r.id)) continue
    switch (r.id) {
      case 'ping': out.push({ rung: 'ping', kind: 'icmp', settings: {} }); break
      case 'port': out.push({ rung: 'port', kind: 'tcp', settings: { port } }); break
      case 'main': out.push({ rung: 'main', kind, settings: settingsOf(kind, f) }); break
      default: {
        const depth = r.id === 'login' ? '' : r.id
        const own = { ...f, depth }
        // A wrong sign-in takes at most a few attempts: the count of the form goes to the other rungs, unless this is the only one.
        const keep = r.id === 'reject' && depths > 1 ? (k: string) => k !== 'count' : () => true
        out.push({ rung: r.id, kind, settings: settingsOf(kind, own, visibleFields(kind, own, rejectWith).filter(keep)), wrongLogin: r.id === 'reject' })
      }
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
