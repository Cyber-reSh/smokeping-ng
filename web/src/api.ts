// Typed access to the Smokeping-ng API. Every failure becomes an ApiError with a message people can act on,
// including answers that are not JSON at all (proxy error pages, timeouts, a stopped server).
import type { Point } from './graph/math'
import { REQUEST_TIMEOUT_MS, TRACE_TIMEOUT_MS, UPLOAD_TIMEOUT_MS } from './defaults'

export class ApiError extends Error {
  code: string
  hint: string
  status: number
  constructor(code: string, message: string, hint: string, status: number) {
    super(message)
    this.code = code
    this.hint = hint
    this.status = status
  }
}

export interface Target {
  id: number
  /** Short random ID for the address of the page; missing on an older server. */
  publicId?: string
  parentId: number
  kind: 'folder' | 'host'
  name: string
  address: string
  /** The place among the items of its folder, counted from 0. */
  position?: number
  /** The paths the checks of a host, or of every host in a folder, measure over; missing follows the folder above. */
  selection?: PathSelection | null
}
/** A remark on something that was saved: what is wrong with it for now and what to do. */
export interface Notice {
  message: string
  hint: string
}
export interface Check {
  /** The own source address does not belong to the machine of the server at the moment. */
  warning?: Notice
  id: number
  targetId: number
  kind: string
  stepSeconds: number
  enabled: boolean
  /** What a person sees: "Ping", "TCP 22", "HTTPS /health", "DNS A example.org". Empty from an older server. */
  label: string
  /** The own settings of the check; a missing key follows the global setting. Header values arrive masked. */
  settings?: CheckSettings
  /** Why the latest measuring round could not run at all. */
  lastError?: string
  /** The reason of the latest lost packet or request; empty when nothing was lost. */
  note?: string
  /** What is wrong around the latest round although it ran, for example a name server without an answer. */
  notice?: string
  /** When the certificate of an HTTPS check expires (ISO time). */
  certExpires?: string
  /** The own choice of paths and groups; missing follows the host and its folders. */
  selection?: PathSelection | null
  /** The paths and groups the check measures over, own or followed. */
  effectiveSelection?: PathSelection
  /** The paths the check measures over with the row of each, the path Server first. Empty on a folder. */
  paths?: PathState[]
  /** The folder check this check of a host is inherited from. */
  sourceId?: number
  inheritedFrom?: { checkId: number; targetId: number; name: string }
  /** The folder check is gone or the host left the folder: the check keeps its measurements and measures no more. */
  inheritedEnded?: boolean
  /** The host switched the inherited check off. */
  optOut?: boolean
  /** How the check's own row is doing right now; only checks of hosts in the list of targets carry it. */
  status?: RowStatus
}
/** The state of a measured row, derived by the server from its newest rounds (settings status.*). */
export type StatusState = 'ok' | 'degraded' | 'down' | 'nodata' | 'off'
export interface RowStatus {
  state: StatusState
  /** Lost packets over the newest rounds, in percent. */
  loss?: number
  /** Median round trip time over these rounds, in milliseconds. */
  medianMs?: number
  /** Time of the newest round (ISO). */
  at?: string
  rounds: number
}
export interface PathSelection {
  paths: number[]
  groups: number[]
}
export interface PathState {
  pathId: number
  name: string
  /** The row that holds the measurements of this path; for the path Server the check itself. */
  checkId: number
  enabled: boolean
  /** Why the latest round over this path could not run or lost packets. */
  note?: string
  /** What is wrong around the latest round although it ran, for example a name server without an answer. */
  notice?: string
  status?: RowStatus
}
/** A way a check measures its host: from the server, over its own source address, or from an agent. */
export interface Path {
  id: number
  name: string
  kind: 'server' | 'agent'
  sourceAddress: string
  /** The source address does not belong to the machine of the server at the moment. */
  warning?: Notice
  /** How many checks measure over the path. */
  usage: number
  /** The fields below belong to agents. */
  hasToken?: boolean
  allowCredentials?: boolean
  lastSeen?: string
  agentVersion?: string
  agentProblem?: string
  offline?: boolean
}
/** One deleted folder, host or check, as the trash lists it. */
export interface TrashEntry {
  kind: 'folder' | 'host' | 'check'
  id: number
  name: string
  address?: string
  deletedAt: string
  /** The folders, and for a check the host, it lies in; empty at the top level. */
  location: string[]
  folders?: number
  hosts?: number
  checks?: number
  /** The folder or host around it that is in the trash too and has to be restored first. */
  blockedBy?: string
}
/** The commands that set up an agent with its token; the server shows them once. */
export interface AgentSetup {
  /** The address the agent reaches this server at. */
  server: string
  /** Installs the service when the program file is already on the machine. */
  install: string
  docker: string
  /** Download and install in one, per system (linux, darwin, windows) and processor; empty for a development build. */
  downloads: Array<{ os: string; arch: string; command: string }>
}
export interface IssuedToken { path: Path; token: string; setup: AgentSetup }
export interface PathGroup {
  id: number
  name: string
  members: number[]
}
/** The own settings of a check; the keys depend on the kind (see docs/checks.md). */
export type CheckSettings = Record<string, unknown>
export interface CheckProposal {
  kind: string
  stepSeconds?: number
  count?: number
  label?: string
  settings?: CheckSettings
}
export interface CheckInput {
  kind?: string
  stepSeconds?: number
  enabled?: boolean
  settings?: CheckSettings
  /** A check whose saved header values fill in the masked ones of a copy. */
  copyFrom?: number
  selection?: PathSelection | null
}
/** One trial round of a check that is not saved. */
export interface CheckTestResult {
  sent: number
  rtts: number[]
  lossPercent: number
  note: string
  certExpires?: string
  /** Milliseconds per stage of the time; absent for a ping and a DNS check. */
  stages?: Record<string, number>
  /** What the last answer of an HTTP check looked like. */
  answer?: { protocol: string; status: number; contentType: string; size: number; snippet: string }
}
/** Where the time of a check went over a range. */
export interface StageSeriesResponse {
  checkId: number
  from: string
  to: string
  bucketSeconds: number
  /** The stages that occur, in the order they happen. */
  stages: string[]
  /** The median of every stage over the range, in milliseconds. */
  median: Record<string, number>
  rounds: number
  points: Array<{ at: string; values: Record<string, number> }>
  /** Days a breakdown is kept. */
  keepDays: number
}
export interface ImportEntry {
  line: number
  path: string[]
  name: string
  address: string
  status: 'new' | 'name_taken' | 'address_known'
  /** The existing host with the same address, with its folders. */
  knownAs?: string
}
export interface ImportPreview {
  format: 'list' | 'smokeping'
  entries: ImportEntry[]
  issues: Array<{ line: number; level: 'error' | 'warning'; text: string }>
  notes: string[]
  counts: { new: number; name_taken: number; address_known: number }
}
export interface ImportResult {
  createdHosts: number
  createdFolders: number
  failed: Array<{ name: string; message: string }>
}
export interface RRDMatch {
  path: string
  /** 0 when no single host fits the path of the file. */
  targetId: number
  hostPath?: string
}
export interface RRDLevelResult {
  bucketSeconds: number
  found: number
  added: number
  from: string
  to: string
}
export interface RRDResult {
  targetId: number
  pings: number
  levels: RRDLevelResult[]
  /** When Smokeping-ng began to measure the host itself; null when it has not yet. */
  ownSince: string | null
}
export interface Suggestion {
  name: string
  host: string
  addresses: string[]
  reachable: boolean
  checks: CheckProposal[]
  notes: string[]
}
export interface SettingItem {
  key: string
  value: string
  default: string
  saved: boolean
  type: 'text' | 'number' | 'list'
  unit?: string
  min?: number
  max?: number
  help: string
  options?: string[]
  allowEmpty?: boolean
  restart?: boolean
  /** set in the configuration file or the environment only */
  fixed?: boolean
  /** The saved value is an address that does not belong to the machine of the server at the moment. */
  warning?: Notice
}
export interface User {
  id: number
  name: string
  role: string
}
/** Two-step sign-in of the own account. */
export interface TwoFactor {
  enabled: boolean
  algorithm?: string
  digits?: number
  period?: number
  recoveryCodesLeft: number
}
/** A new authenticator app that waits for its first code. */
export interface TotpSetup {
  secret: string
  uri: string
  /** data: URL of the QR code with the uri. */
  qr: string
  algorithm: string
  digits: number
  period: number
  expiresAt: string
}
export interface SeriesResponse {
  targetId: number
  checkId: number
  bucketSeconds: number
  from: string
  to: string
  points: Point[]
  lastError: string
  /** What is wrong around the latest round although it ran; missing from an older server. */
  notice?: string
  /** The path the measurements came over. */
  path?: string
  /** What the check measures; absent when talking to an older server. */
  probe?: { kind: string; count: number; stepSeconds: number; label?: string; packetSize?: number; ipVersion?: string; sourceAddress?: string; depth?: string }
}
/** The measurements of one check in the answer for several checks. */
export interface CardSeries {
  checkId: number
  targetId: number
  bucketSeconds: number
  points: Point[]
}
export interface Health {
  checks: number
  maxParallel: number
  late: number
  skipping: number
  utilization: number
  problems: string[]
}
export interface AlertRule {
  id: number
  name: string
  targetId: number
  metric: 'loss' | 'median'
  raiseAbove: number
  raiseRounds: number
  clearBelow: number
  clearRounds: number
  enabled: boolean
  sentence: string
  /** The kind of check the rule applies to; empty for every kind. */
  checkKind: string
}
export interface AlertRuleInput {
  name?: string
  targetId?: number
  metric?: 'loss' | 'median'
  raiseAbove?: number
  raiseRounds?: number
  clearBelow?: number
  clearRounds?: number
  enabled?: boolean
  checkKind?: string
}
export interface ActiveAlert {
  ruleId: number
  checkId: number
  ruleName: string
  targetId: number
  targetName: string
  since: string
  value: number
  message: string
}
export interface AlertEvent {
  id: number
  at: string
  kind: 'raised' | 'cleared'
  ruleId: number
  ruleName: string
  targetId: number
  targetName: string
  value: number
  message: string
  /** Number of the path trace that started with this alarm; 0 when there is none. */
  traceId: number
}
export interface TraceHop {
  ttl: number
  address: string
  name: string
  sent: number
  received: number
  lossPercent: number
  minMs: number
  avgMs: number
  maxMs: number
  notable?: boolean
  /** Explanation of a hop that matters; the server leaves it out when there is none. */
  note?: string
}
export interface TraceRecord {
  id: number
  targetId: number
  alertEventId: number
  at: string
  source: 'alarm' | 'manual'
  address: string
  status: 'done' | 'failed'
  error: string
  reached: boolean
  hops: TraceHop[]
}
export interface AlertRuleDefaults {
  raiseRounds: number
  clearRounds: number
  maxRounds: number
  /** The kind a new rule starts with (setting alerts.default_check_kind); empty for every kind. */
  checkKind?: string
}
export interface Channel {
  id: number
  name: string
  scheme: string
  address: string
  enabled: boolean
  sendEnded: boolean
  lastAt: string | null
  lastOk: boolean | null
  lastError: string
  /** Messages that have not reached the channel yet and are tried again; missing on an older server. */
  waiting?: number
}
export interface ChannelInput {
  name?: string
  url?: string
  enabled?: boolean
  sendEnded?: boolean
}
export interface TestResult {
  ok: boolean
  message: string
  hint: string
}
export interface Status {
  setupRequired: boolean
  /** The shortest password the server accepts (setting auth.password_min_length); missing on an older server. */
  passwordMinLength?: number
  version: string
  language: string
}

/** Turns anything that went wrong into an ApiError with a readable explanation. */
export function failureFor(status: number, body: unknown, rawText = ''): ApiError {
  const e = (body as { error?: { code?: string; message?: string; hint?: string } } | null)?.error
  if (e?.message) return new ApiError(e.code ?? 'error', e.message, e.hint ?? '', status)
  const html = /<html|<!doctype/i.test(rawText)
  const tail = ` (status ${status})`
  switch (status) {
    case 401:
      return new ApiError('unauthenticated', 'Your session has ended.', 'Sign in again.', status)
    case 413:
      return new ApiError('too_large', 'The request is too large for the server.' + tail, 'Send less data at once.', status)
    case 429:
      return new ApiError('rate_limited', 'Too many requests in a short time.' + tail, 'Wait a moment and try again.', status)
    case 502:
    case 503:
    case 504:
      return new ApiError(
        'unavailable',
        'Smokeping-ng does not answer at the moment.' + tail,
        'Wait a little and reload the page. If it stays this way, check that the spng service is running.',
        status,
      )
  }
  if (status >= 500) {
    return new ApiError('server_error', 'The server reported a problem.' + tail, 'Try again in a moment. If it keeps happening, look at the server log.', status)
  }
  if (html) {
    return new ApiError('unexpected_page', 'A web page arrived where data was expected.' + tail, 'A proxy or firewall in front of Smokeping-ng may be answering. Check its settings.', status)
  }
  return new ApiError('request_failed', 'The request was not accepted.' + tail, 'Reload the page and try again.', status)
}

export function networkFailure(err: unknown): ApiError {
  if (err instanceof DOMException && err.name === 'AbortError') {
    return new ApiError('timeout', 'The server took too long to answer.', 'Try again. If it keeps happening, the server may be overloaded or unreachable.', 0)
  }
  return new ApiError('network', 'Smokeping-ng cannot be reached.', 'Check your network connection and whether the server is running, then reload the page.', 0)
}

type Listener = () => void
const unauthenticatedListeners = new Set<Listener>()
/** Called when the server says the session has ended, so the app can show the sign-in page. */
export function onUnauthenticated(fn: Listener): () => void {
  unauthenticatedListeners.add(fn)
  return () => unauthenticatedListeners.delete(fn)
}

async function request<T>(method: string, path: string, body?: unknown, timeoutMs?: number): Promise<T> {
  const controller = new AbortController()
  // A file is sent as it is; everything else is JSON. The server asks for the type on every change, also on one
  // without a body, which keeps forms of other sites out.
  const changes = method === 'POST' || method === 'PUT' || method === 'PATCH'
  const upload = typeof Blob !== 'undefined' && body instanceof Blob
  const timer = setTimeout(() => controller.abort(), timeoutMs ?? (upload ? UPLOAD_TIMEOUT_MS : REQUEST_TIMEOUT_MS))
  let resp: Response
  try {
    resp = await fetch(path, {
      method,
      credentials: 'same-origin',
      headers: body === undefined && !changes ? undefined : { 'Content-Type': upload ? 'application/octet-stream' : 'application/json' },
      body: body === undefined ? undefined : upload ? (body as Blob) : JSON.stringify(body),
      signal: controller.signal,
    })
  } catch (err) {
    clearTimeout(timer)
    throw networkFailure(err)
  }
  // The limit stays in force until the body is here: an answer can stop halfway.
  let text: string
  try {
    text = await resp.text()
  } catch (err) {
    throw networkFailure(err)
  } finally {
    clearTimeout(timer)
  }
  let parsed: unknown = null
  try {
    parsed = text ? JSON.parse(text) : null
  } catch {
    parsed = null
  }
  if (!resp.ok) {
    const err = failureFor(resp.status, parsed, text)
    if (err.code === 'unauthenticated' && path !== '/api/v1/session') unauthenticatedListeners.forEach((fn) => fn())
    throw err
  }
  if (resp.status !== 204 && parsed === null && text) throw failureFor(resp.status, null, text)
  return parsed as T
}

const base = '/api/v1'
export const api = {
  status: () => request<Status>('GET', `${base}/status`),
  setup: (code: string, username: string, password: string) => request<{ user: User }>('POST', `${base}/setup`, { code, username, password }),
  /** Signs in. With two-step sign-in on, the first try without code answers the error code totp_required. */
  login: (username: string, password: string, code?: string) =>
    request<{ user: User }>('POST', `${base}/session`, code === undefined ? { username, password } : { username, password, code }),
  totp: () => request<{ totp: TwoFactor }>('GET', `${base}/account/totp`),
  totpSetup: (password: string) => request<{ setup: TotpSetup }>('POST', `${base}/account/totp/setup`, { password }),
  totpEnable: (code: string) => request<{ recoveryCodes: string[] }>('POST', `${base}/account/totp/enable`, { code }),
  totpDisable: (password: string, code: string) => request<void>('POST', `${base}/account/totp/disable`, { password, code }),
  totpRecoveryCodes: (password: string, code: string) => request<{ recoveryCodes: string[] }>('POST', `${base}/account/totp/recovery-codes`, { password, code }),
  logout: () => request<void>('DELETE', `${base}/session`),
  me: () => request<{ user: User }>('GET', `${base}/session`),
  targets: () => request<{ targets: Target[]; checks: Check[] }>('GET', `${base}/targets`),
  health: async () => {
    const r = await request<{ health: Health }>('GET', `${base}/health`)
    // The server leaves out nothing here, but an older server may send no list.
    return { ...r.health, problems: r.health.problems ?? [] }
  },
  createTarget: (body: { parentId?: number; kind: string; name?: string; address?: string; checks?: CheckProposal[] }) =>
    request<{ target: Target; checks: Check[] }>('POST', `${base}/targets`, body),
  patchTarget: (id: number, body: { name?: string; parentId?: number; index?: number; selection?: PathSelection | null }) => request<{ target: Target }>('PATCH', `${base}/targets/${id}`, body),
  deleteTarget: (id: number) => request<void>('DELETE', `${base}/targets/${id}`),
  /** Creates a host from another one with copies of its checks and alert rules; measurements stay with the source. */
  cloneTarget: (id: number, body: { name?: string; address: string; parentId?: number }) =>
    request<{ target: Target; checks: Check[]; rules: AlertRule[] }>('POST', `${base}/targets/${id}/clone`, body),
  importPreview: async (text: string, format: string, parentId: number) => {
    const r = await request<ImportPreview>('POST', `${base}/imports/preview`, { text, format, parentId })
    // The server sends empty lists as lists; an older proxy may turn them into null.
    return { ...r, entries: r.entries ?? [], issues: r.issues ?? [], notes: r.notes ?? [] }
  },
  runImport: async (parentId: number, entries: Array<Pick<ImportEntry, 'path' | 'name' | 'address'>>) => {
    const r = await request<ImportResult>('POST', `${base}/imports`, { parentId, entries })
    return { ...r, failed: r.failed ?? [] }
  },
  matchRRD: async (paths: string[]) => {
    const r = await request<{ matches: RRDMatch[] | null }>('POST', `${base}/imports/rrd/match`, { paths })
    return r.matches ?? []
  },
  importRRD: async (targetId: number, file: string, content: Blob) => {
    const r = await request<RRDResult>('POST', `${base}/imports/rrd?target=${targetId}&file=${encodeURIComponent(file)}`, content)
    return { ...r, levels: r.levels ?? [] }
  },
  patchCheck: (id: number, body: { stepSeconds?: number; enabled?: boolean; settings?: CheckSettings; selection?: PathSelection | null }) =>
    request<{ check: Check }>('PATCH', `${base}/checks/${id}`, body),
  createCheck: (targetId: number, body: CheckInput) => request<{ check: Check }>('POST', `${base}/targets/${targetId}/checks`, body),
  deleteCheck: (id: number) => request<void>('DELETE', `${base}/checks/${id}`),
  /** Measures one round of a check as typed in the form; nothing is saved. checkId keeps masked header values of a saved check. */
  testCheck: async (body: { targetId: number; checkId?: number; kind: string; settings: CheckSettings }) => {
    const r = await request<{ result: CheckTestResult }>('POST', `${base}/checks/test`, body)
    return { ...r.result, rtts: r.result.rtts ?? [] }
  },
  checkStages: async (checkId: number, from: string, to: string, maxPoints: number) => {
    const r = await request<StageSeriesResponse>('GET', `${base}/checks/${checkId}/stages?from=${encodeURIComponent(from)}&to=${encodeURIComponent(to)}&max_points=${maxPoints}`)
    // The server leaves out empty lists; the interface works with real ones.
    return { ...r, stages: r.stages ?? [], median: r.median ?? {}, points: r.points ?? [] }
  },
  detect: async (input: string) => {
    const r = await request<Suggestion>('POST', `${base}/detect`, { input })
    // The server leaves out empty lists; the interface works with real lists.
    return { ...r, addresses: r.addresses ?? [], checks: r.checks ?? [], notes: r.notes ?? [] }
  },
  series: async (id: number, from: string, to: string, maxPoints: number, checkId?: number) => {
    const check = checkId ? `&check=${checkId}` : ''
    const r = await request<SeriesResponse>('GET', `${base}/targets/${id}/series?from=${encodeURIComponent(from)}&to=${encodeURIComponent(to)}&max_points=${maxPoints}${check}`)
    // A round without answers has no rank list; the graph code works with an empty list.
    r.points = (r.points ?? []).map((p) => ({ ...p, ranks: p.ranks ?? [] }))
    return r
  },
  /** The graphs of several checks in one answer; a check the server does not know is left out. */
  seriesMany: async (checkIds: number[], from: string, to: string, maxPoints: number) => {
    const r = await request<{ from: string; to: string; series: CardSeries[] | null }>('GET', `${base}/series?checks=${checkIds.join(',')}&from=${encodeURIComponent(from)}&to=${encodeURIComponent(to)}&max_points=${maxPoints}`)
    return { ...r, series: (r.series ?? []).map((s) => ({ ...s, points: (s.points ?? []).map((p) => ({ ...p, ranks: p.ranks ?? [] })) })) }
  },
  alerts: async (limit?: number) => {
    const r = await request<{ active: ActiveAlert[] | null; events: AlertEvent[] | null }>('GET', `${base}/alerts${limit ? `?limit=${limit}` : ''}`)
    // An empty list may arrive as null from an older server.
    return { active: r.active ?? [], events: (r.events ?? []).map((e) => ({ ...e, traceId: e.traceId ?? 0 })) }
  },
  /** Measures the path to a host now. The answer comes when the trace is over. */
  traceTarget: (targetId: number) => request<{ trace: TraceRecord }>('POST', `${base}/targets/${targetId}/traces`, undefined, TRACE_TIMEOUT_MS),
  traces: async (targetId: number, limit?: number) => {
    const r = await request<{ traces: TraceRecord[] | null }>('GET', `${base}/targets/${targetId}/traces${limit ? `?limit=${limit}` : ''}`)
    return (r.traces ?? []).map((tr) => ({ ...tr, hops: tr.hops ?? [] }))
  },
  trace: async (id: number) => {
    const r = await request<{ trace: TraceRecord }>('GET', `${base}/traces/${id}`)
    return { trace: { ...r.trace, hops: r.trace.hops ?? [] } }
  },
  alertRules: async () => {
    const r = await request<{ rules: AlertRule[] | null; defaults: AlertRuleDefaults }>('GET', `${base}/alert-rules`)
    return { rules: r.rules ?? [], defaults: r.defaults }
  },
  createAlertRule: (body: AlertRuleInput) => request<{ rule: AlertRule }>('POST', `${base}/alert-rules`, body),
  patchAlertRule: (id: number, body: AlertRuleInput) => request<{ rule: AlertRule }>('PATCH', `${base}/alert-rules/${id}`, body),
  deleteAlertRule: (id: number) => request<void>('DELETE', `${base}/alert-rules/${id}`),
  channels: async () => {
    const r = await request<{ channels: Channel[] | null; services: string[] | null }>('GET', `${base}/notification-channels`)
    return { channels: r.channels ?? [], services: r.services ?? [] }
  },
  createChannel: (body: ChannelInput) => request<{ channel: Channel }>('POST', `${base}/notification-channels`, body),
  patchChannel: (id: number, body: ChannelInput) => request<{ channel: Channel }>('PATCH', `${base}/notification-channels/${id}`, body),
  deleteChannel: (id: number) => request<void>('DELETE', `${base}/notification-channels/${id}`),
  testChannel: (body: { id?: number; url?: string }) => request<TestResult>('POST', `${base}/notification-tests`, body),
  paths: async () => {
    const r = await request<{ paths: Path[] | null; groups: PathGroup[] | null }>('GET', `${base}/paths`)
    return { paths: r.paths ?? [], groups: (r.groups ?? []).map((g) => ({ ...g, members: g.members ?? [] })) }
  },
  createPath: (body: { name: string; sourceAddress?: string; kind?: 'server' | 'agent' }) => request<{ path: Path; token?: string; setup?: AgentSetup }>('POST', `${base}/paths`, body),
  patchPath: (id: number, body: { name?: string; sourceAddress?: string; allowCredentials?: boolean }) => request<{ path: Path }>('PATCH', `${base}/paths/${id}`, body),
  issueToken: (id: number) => request<IssuedToken>('POST', `${base}/paths/${id}/token`),
  revokeToken: (id: number) => request<void>('DELETE', `${base}/paths/${id}/token`),
  /** Deletes a path; confirm also deletes the measurements of the checks that measure over it. */
  trash: async () => {
    const r = await request<{ entries: TrashEntry[] | null; keepDays: number }>('GET', `${base}/trash`)
    return { entries: r.entries ?? [], keepDays: r.keepDays }
  },
  restoreTarget: (id: number) => request<{ target: Target }>('POST', `${base}/trash/targets/${id}/restore`, {}),
  restoreCheck: (id: number) => request<unknown>('POST', `${base}/trash/checks/${id}/restore`, {}),
  /** Deletes one entry of the trash for good, with its measurements. */
  purge: (kind: TrashEntry['kind'], id: number) => request<void>('DELETE', `${base}/trash/${kind === 'check' ? 'checks' : 'targets'}/${id}`),
  emptyTrash: () => request<{ removed: number }>('DELETE', `${base}/trash`),
  deletePath: (id: number, confirm = false) => request<void>('DELETE', `${base}/paths/${id}${confirm ? '?confirm=true' : ''}`),
  /** Measures one ping round from a source address; without an address the server uses the setting uplink.test_address. */
  testPath: async (body: { sourceAddress: string; address?: string }) => {
    const r = await request<{ result: CheckTestResult & { address: string } }>('POST', `${base}/paths/test`, body)
    return { ...r.result, rtts: r.result.rtts ?? [] }
  },
  createPathGroup: (body: { name: string; members: number[] }) => request<{ group: PathGroup }>('POST', `${base}/path-groups`, body),
  patchPathGroup: (id: number, body: { name?: string; members?: number[] }) => request<{ group: PathGroup }>('PATCH', `${base}/path-groups/${id}`, body),
  deletePathGroup: (id: number) => request<void>('DELETE', `${base}/path-groups/${id}`),
  settings: () => request<{ settings: SettingItem[]; problems: string[] }>('GET', `${base}/settings`),
  putSetting: (key: string, value: string) => request<SettingItem>('PUT', `${base}/settings/${encodeURIComponent(key)}`, { value }),
  resetSetting: (key: string) => request<SettingItem>('DELETE', `${base}/settings/${encodeURIComponent(key)}`),
}
