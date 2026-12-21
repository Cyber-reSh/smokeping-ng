// A fake Smokeping-ng server for the tests of the host page: it answers the requests of the application and
// remembers every call, so a test can look at what the interface sent.
import { vi } from 'vitest'

export interface Call { method: string; url: string; body: any }

export const host = [{ id: 2, parentId: 0, kind: 'host', name: 'router', address: '192.0.2.1' }]

export const globalSettings = [
  { key: 'check.step_seconds', value: '30' },
  { key: 'probe.icmp.count', value: '20' },
  { key: 'probe.icmp.packet_size', value: '56' },
  { key: 'probe.icmp.ip_version', value: 'auto' },
  { key: 'probe.icmp.source_address', value: '' },
  { key: 'probe.tcp.count', value: '5' },
  { key: 'probe.tcp.lookup', value: 'include' },
  { key: 'probe.pop3.tls', value: 'implicit' },
  { key: 'probe.smtp.tls', value: 'starttls' },
  { key: 'probe.ssh.auth', value: 'password' },
  { key: 'probe.redis.tls', value: 'implicit' },
  { key: 'probe.postgres.tls', value: 'starttls' },
  { key: 'probe.postgres.database', value: '' },
  { key: 'probe.postgres.legacy_login', value: 'off' },
  { key: 'probe.mysql.tls', value: 'starttls' },
  { key: 'probe.mysql.legacy_login', value: 'off' },
  { key: 'probe.ldap.tls', value: 'starttls' },
  { key: 'probe.ntp.max_stratum', value: '15' },
  { key: 'probe.ntp.count', value: '3' },
  { key: 'probe.tls.min_version', value: '1.2' },
  { key: 'probe.tls.verify_certificate', value: 'on' },
  { key: 'probe.login.reject_with', value: 'unknown_user' },
  { key: 'probe.login.reject_count', value: '1' },
  { key: 'probe.login.reject_min_interval_seconds', value: '300' },
  { key: 'probe.http.count', value: '3' },
  { key: 'probe.http.ok_status', value: '200-399' },
  { key: 'probe.http.follow_redirects', value: '3' },
  { key: 'probe.http.verify_certificate', value: 'on' },
  { key: 'probe.http.cert_warn_days', value: '14' },
  { key: 'probe.dns.count', value: '5' },
  { key: 'probe.dns.resolver', value: '' },
]

export interface Serve {
  checks: Array<Record<string, unknown>>
  alarms?: unknown[]
  probe?: Record<string, unknown>
  /** The answer of the stages of a check, merged over an empty one. */
  stages?: Record<string, unknown>
  /** Answers a request itself; returning undefined leaves it to the standard answers. */
  respond?: (call: Call) => Response | undefined
}

/** Starts answering fetch with the fake server and returns the list that fills with every call. */
export function serve(o: Serve): Call[] {
  const calls: Call[] = []
  vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
    const url = String(input)
    const method = init?.method ?? 'GET'
    const call: Call = { method, url, body: init?.body ? JSON.parse(String(init.body)) : undefined }
    calls.push(call)
    const own = o.respond?.(call)
    if (own) return own
    const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status })
    if (method === 'PATCH' && /\/checks\/\d+$/.test(url)) return json({ check: o.checks[0] })
    if (method === 'DELETE' && /\/checks\/\d+$/.test(url)) return new Response(null, { status: 204 })
    if (method === 'POST' && /\/targets\/2\/checks$/.test(url)) return json({ check: o.checks[0] }, 201)
    const map: Array<[RegExp, unknown]> = [
      [/\/api\/v1\/status$/, { setupRequired: false, version: '1', language: 'en' }],
      [/\/api\/v1\/session$/, { user: { id: 1, name: 'admin', role: 'admin' } }],
      [/\/api\/v1\/targets$/, { targets: host, checks: o.checks }],
      [/\/api\/v1\/settings$/, { settings: globalSettings, problems: [] }],
      [/\/api\/v1\/health$/, { health: { checks: 1, maxParallel: 100, late: 0, skipping: 0, utilization: 0.1, problems: [] } }],
      [/\/api\/v1\/alerts/, { active: o.alarms ?? [], events: [] }],
      [/\/checks\/\d+\/stages\?/, { checkId: 8, from: '', to: '', bucketSeconds: 0, stages: [], median: {}, rounds: 0, points: [], keepDays: 30, ...o.stages }],
      [/\/series\?/, { targetId: 2, checkId: 7, bucketSeconds: 0, from: '', to: '', lastError: '', points: [], probe: { kind: 'icmp', count: 20, stepSeconds: 30, ...o.probe } }],
    ]
    const hit = map.find(([re]) => re.test(url))
    if (!hit) throw new TypeError(`unexpected request ${method} ${url}`)
    return json(hit[1])
  })
  return calls
}

export class FakeResizeObserver { observe() {} disconnect() {} unobserve() {} }

/** What every test of the host page needs around it. */
export function prepare(path = '/targets/2'): void {
  vi.stubGlobal('ResizeObserver', FakeResizeObserver)
  vi.stubGlobal('matchMedia', () => ({ matches: false, addEventListener() {}, removeEventListener() {} }))
  // jsdom has no modal dialogs; these stand in for the browser's.
  if (typeof HTMLDialogElement.prototype.showModal !== 'function') HTMLDialogElement.prototype.showModal = function () { this.setAttribute('open', '') }
  if (typeof HTMLDialogElement.prototype.close !== 'function') HTMLDialogElement.prototype.close = function () { this.removeAttribute('open') }
  history.pushState(null, '', path)
}

export const ping = { id: 7, targetId: 2, kind: 'icmp', stepSeconds: 0, enabled: true, label: 'Ping' }
export const tcp = { id: 8, targetId: 2, kind: 'tcp', stepSeconds: 0, enabled: true, label: 'TCP 22', settings: { port: 22 } }
export const https = { id: 9, targetId: 2, kind: 'http', stepSeconds: 0, enabled: true, label: 'HTTPS /health', settings: { scheme: 'https', path: '/health' } }

/** Opens the menu with the given label and runs the item with the given name. */
export async function pick(menu: string | RegExp, item: string | RegExp): Promise<void> {
  const { fireEvent, screen } = await import('@testing-library/preact')
  fireEvent.click(await screen.findByRole('button', { name: menu }))
  fireEvent.click(await screen.findByRole('menuitem', { name: item }))
}

/** Answers the open confirmation: yes presses its action, no presses Cancel. Types the name first when asked. */
export async function answer(yes: boolean): Promise<void> {
  const { fireEvent, screen, within } = await import('@testing-library/preact')
  const dialog = await screen.findByRole('dialog')
  const box = within(dialog).queryByRole('textbox')
  const name = dialog.textContent?.match(/Type (.+) to confirm\./)?.[1]
  if (box && name) fireEvent.input(box, { target: { value: name } })
  const buttons = within(dialog).getAllByRole('button').filter((b) => b.getAttribute('aria-label') !== 'Close')
  fireEvent.click(yes ? buttons.at(-1)! : within(dialog).getByRole('button', { name: 'Cancel' }))
}
