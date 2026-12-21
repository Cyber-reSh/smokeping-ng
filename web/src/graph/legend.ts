// The numbers under a graph, as plain data: the HTML legend and the exported image show the same text.
import { LOGIN_KINDS } from '../checks'
import type { Stats } from './math'

export interface Probe {
  kind: string
  count: number
  stepSeconds: number
  /** What a person calls the check: "TCP 22", "HTTPS /health". */
  label?: string
  packetSize?: number
  ipVersion?: string
  sourceAddress?: string
  /** A sign-in check: how far it goes (ready, login or reject). */
  depth?: string
}

export interface LegendRow {
  label: string
  items: Array<{ name: string; value: string }>
}

export const fmtMs = (v: number | null): string => (v === null ? '–' : `${v.toFixed(v < 10 ? 2 : 1)} ms`)
export const fmtLoss = (v: number | null): string => (v === null ? '–' : `${Number((v * 100).toFixed(2))} %`)

/** The rows "Median round trip time" and "Packet loss", with the words translated by `t`. Other kinds of check say "response time" and "failed attempts". */
export function legendRows(s: Stats, t: (text: string) => string, kind = 'icmp'): LegendRow[] {
  const ping = kind === 'icmp'
  return [
    {
      label: ping ? t('Median round trip time') : t('Median response time'),
      items: [
        { name: t('average'), value: fmtMs(s.avg) },
        { name: t('highest'), value: fmtMs(s.medianMax) },
        { name: t('lowest'), value: fmtMs(s.medianMin) },
        { name: t('now'), value: fmtMs(s.current) },
        { name: t('standard deviation'), value: fmtMs(s.sd) },
      ],
    },
    {
      label: ping ? t('Packet loss') : t('Failed attempts'),
      items: [
        { name: t('average'), value: fmtLoss(s.loss) },
        { name: t('highest'), value: fmtLoss(s.lossMax) },
        { name: t('lowest'), value: fmtLoss(s.lossMin) },
        { name: t('now'), value: fmtLoss(s.lossNow) },
      ],
    },
  ]
}

/** "20 ICMP echo pings every 30 s". */
export function probeText(p: Probe | undefined, t: (text: string, vars?: Record<string, string | number>) => string): string {
  if (!p) return ''
  if (p.kind === 'icmp') {
    const parts = [t('{count} ICMP echo pings every {seconds} s', { count: p.count, seconds: p.stepSeconds })]
    if (p.packetSize) parts.push(t('{bytes} bytes each', { bytes: p.packetSize }))
    if (p.ipVersion === '4' || p.ipVersion === '6') parts.push(t('IPv{version} only', { version: p.ipVersion }))
    if (p.sourceAddress) parts.push(t('from {address}', { address: p.sourceAddress }))
    return parts.join(', ')
  }
  const v = { label: p.label ?? '', count: p.count, seconds: p.stepSeconds }
  if (p.label) {
    if (p.kind === 'tcp') return t('{label}: {count} connections every {seconds} s', v)
    if (p.kind === 'http') return t('{label}: {count} requests every {seconds} s', v)
    if (p.kind === 'dns') return t('{label}: {count} queries every {seconds} s', v)
    if (p.kind === 'tls') return t('{label}: {count} handshakes every {seconds} s', v)
    if (p.kind === 'socket') return t('{label}: {count} exchanges every {seconds} s', v)
    if (LOGIN_KINDS.has(p.kind ?? '')) {
      if (p.depth === 'ready') return t('{label}: {count} connections every {seconds} s', v)
      if (p.depth === 'reject') return t('{label}: {count} wrong sign-ins every {seconds} s', v)
      return t('{label}: {count} sign-ins every {seconds} s', v)
    }
  }
  return t('{kind} check every {seconds} s', { kind: p.kind, seconds: p.stepSeconds })
}

/** One entry of the loss color legend: the color and what share of lost packets it stands for. */
export function lossLegend(steps: Array<[number, string]>, t: (text: string, vars?: Record<string, string | number>) => string): Array<{ color: string; label: string }> {
  return steps.map(([share, color], i) => ({
    color,
    label: i === 0 && share === 0 ? t('no loss') : t('up to {percent} %', { percent: Number((share * 100).toFixed(1)) }),
  }))
}

/** A file name for the saved image: "router_2026-12-14_1000-1300.png". */
export function imageFileName(host: string, from: number, to: number): string {
  const safe = host.normalize('NFKD').replace(/[^\w.-]+/g, '_').replace(/^_+|_+$/g, '') || 'graph'
  const day = (ms: number) => new Date(ms).toISOString().slice(0, 10)
  const clock = (ms: number) => new Date(ms).toISOString().slice(11, 16).replace(':', '')
  return `${safe}_${day(from)}_${clock(from)}-${clock(to)}.png`
}
