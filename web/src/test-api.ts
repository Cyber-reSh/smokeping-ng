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
  history.pushState(null, '', path)
}

export const ping = { id: 7, targetId: 2, kind: 'icmp', stepSeconds: 0, enabled: true, label: 'Ping' }
export const tcp = { id: 8, targetId: 2, kind: 'tcp', stepSeconds: 0, enabled: true, label: 'TCP 22', settings: { port: 22 } }
export const https = { id: 9, targetId: 2, kind: 'http', stepSeconds: 0, enabled: true, label: 'HTTPS /health', settings: { scheme: 'https', path: '/health' } }
