import { describe, expect, it } from 'vitest'
import { fmtLoss, fmtMs, imageFileName, legendRows, lossLegend, probeText } from './legend'
import { computeStats, type Point } from './math'

const id = (s: string) => s
const fill = (s: string, v?: Record<string, string | number>) => s.replace(/\{(\w+)\}/g, (_, k) => String(v?.[k] ?? ''))
const pt = (sec: number, ranks: number[], loss: number): Point => ({ at: new Date(Date.UTC(2026, 11, 14, 10, 0, sec)).toISOString(), sent: 10, loss, median: ranks.length ? (ranks[0] as number) : null, ranks })

describe('legendRows', () => {
  it('lists average, highest, lowest, now and deviation like the original legend', () => {
    const rows = legendRows(computeStats([pt(0, [10], 0), pt(30, [30], 0.1), pt(60, [20], 0)]), id)
    expect(rows[0]?.label).toBe('Median round trip time')
    expect(rows[0]?.items.map((i) => [i.name, i.value])).toEqual([['average', '20.0 ms'], ['highest', '30.0 ms'], ['lowest', '10.0 ms'], ['now', '20.0 ms'], ['standard deviation', '8.16 ms']])
    expect(rows[1]?.items.map((i) => [i.name, i.value])).toEqual([['average', '3.33 %'], ['highest', '10 %'], ['lowest', '0 %'], ['now', '0 %']])
  })
  it('speaks of response time and failed attempts for the other kinds', () => {
    const rows = legendRows(computeStats([pt(0, [10], 0)]), id, 'http')
    expect(rows.map((r) => r.label)).toEqual(['Median response time', 'Failed attempts'])
  })
  it('shows dashes without data', () => {
    const rows = legendRows(computeStats([]), id)
    expect(rows.every((r) => r.items.every((i) => i.value === '–'))).toBe(true)
  })
})

describe('number formats', () => {
  it('keeps small values readable', () => {
    expect(fmtMs(0.456)).toBe('0.46 ms')
    expect(fmtMs(12.34)).toBe('12.3 ms')
    expect(fmtLoss(0.0018)).toBe('0.18 %')
    expect(fmtLoss(0.5)).toBe('50 %')
    expect(fmtLoss(1)).toBe('100 %')
    expect(fmtLoss(0)).toBe('0 %')
  })
})

describe('probeText and lossLegend', () => {
  it('describes what is measured and how often', () => {
    expect(probeText({ kind: 'icmp', count: 20, stepSeconds: 30 }, fill)).toBe('20 ICMP echo pings every 30 s')
    expect(probeText({ kind: 'http', count: 1, stepSeconds: 60 }, fill)).toBe('http check every 60 s')
    expect(probeText({ kind: 'tcp', count: 5, stepSeconds: 30, label: 'TCP 22' }, fill)).toBe('TCP 22: 5 connections every 30 s')
    expect(probeText({ kind: 'http', count: 3, stepSeconds: 60, label: 'HTTPS /health' }, fill)).toBe('HTTPS /health: 3 requests every 60 s')
    expect(probeText({ kind: 'dns', count: 5, stepSeconds: 30, label: 'DNS A example.org' }, fill)).toBe('DNS A example.org: 5 queries every 30 s')
    expect(probeText({ kind: 'imap', count: 3, stepSeconds: 300, label: 'IMAP probe@example.org' }, fill)).toBe('IMAP probe@example.org: 3 sign-ins every 300 s')
    expect(probeText({ kind: 'jmap', count: 2, stepSeconds: 60, label: 'JMAP' }, fill)).toBe('JMAP: 2 sign-ins every 60 s')
    expect(probeText({ kind: 'pop3', count: 3, stepSeconds: 60, label: 'POP3 u', depth: 'login' }, fill)).toBe('POP3 u: 3 sign-ins every 60 s')
    expect(probeText({ kind: 'smtp', count: 3, stepSeconds: 60, label: 'SMTP ready', depth: 'ready' }, fill)).toBe('SMTP ready: 3 connections every 60 s')
    expect(probeText({ kind: 'ftp', count: 1, stepSeconds: 300, label: 'FTP wrong sign-in', depth: 'reject' }, fill)).toBe('FTP wrong sign-in: 1 wrong sign-ins every 300 s')
    expect(probeText({ kind: 'icmp', count: 20, stepSeconds: 30, packetSize: 56, ipVersion: 'auto', sourceAddress: '' }, fill)).toBe('20 ICMP echo pings every 30 s, 56 bytes each')
    expect(probeText({ kind: 'icmp', count: 5, stepSeconds: 30, packetSize: 1400, ipVersion: '4', sourceAddress: '192.0.2.7' }, fill)).toBe('5 ICMP echo pings every 30 s, 1400 bytes each, IPv4 only, from 192.0.2.7')
    expect(probeText(undefined, fill)).toBe('')
  })
  it('turns the loss steps into a legend', () => {
    expect(lossLegend([[0, '#0f0'], [0.05, '#00f'], [1, '#f00']], fill)).toEqual([
      { color: '#0f0', label: 'no loss' }, { color: '#00f', label: 'up to 5 %' }, { color: '#f00', label: 'up to 100 %' },
    ])
  })
})

describe('imageFileName', () => {
  it('builds a safe name with the day and the times', () => {
    expect(imageFileName('Core / router №1', Date.UTC(2026, 11, 14, 10, 0), Date.UTC(2026, 11, 14, 13, 30))).toBe('Core_router_No1_2026-12-14_1000-1330.png')
    expect(imageFileName('///', 0, 1)).toMatch(/^graph_1970-01-01_0000-0000\.png$/)
  })
})
