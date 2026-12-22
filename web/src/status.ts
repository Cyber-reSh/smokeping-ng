// The state of hosts and folders as the lists and overviews show it. The server derives the state of each row from
// its newest rounds (settings status.*); this file only combines rows and words them.
import type { Check, RowStatus, StatusState, Target } from './api'
import { t } from './i18n'

/** The states a host can show. "error" is a host whose check cannot run at all and has no fresh rounds. */
export type HostState = StatusState | 'error'

/** From harmless to severe; the worst state of the rows is the state of the host. */
const SEVERITY: Record<HostState, number> = { off: 0, ok: 1, nodata: 2, degraded: 3, error: 4, down: 5 }

/** The order of the legend. */
export const LEGEND_STATES: HostState[] = ['ok', 'degraded', 'down', 'nodata', 'off']

export function worst(states: HostState[]): HostState {
  return states.reduce<HostState>((w, s) => (SEVERITY[s] > SEVERITY[w] ? s : w), states.length ? 'off' : 'nodata')
}

export function severityOf(s: HostState): number {
  return SEVERITY[s]
}

/** One measured row of a check: the check itself or one of its paths. */
export interface Row { checkId: number; name: string; status?: RowStatus; problem: string }

/** The rows of a check of a host: its paths, or the check itself on an older server. */
export function rowsOf(check: Check): Row[] {
  if (check.paths?.length) return check.paths.map((p) => ({ checkId: p.checkId, name: p.name, status: p.status, problem: p.note ?? '' }))
  return [{ checkId: check.id, name: '', status: check.status, problem: check.lastError || check.note || '' }]
}

/** The state of one row. An older server sends no state: then an error means a problem, else the check runs. */
export function stateOfRow(row: Row, enabled: boolean): HostState {
  if (!enabled) return 'off'
  if (!row.status) return row.problem ? 'error' : 'ok'
  if (row.status.state === 'nodata' && row.problem) return 'error'
  return row.status.state
}

export interface HostSummary {
  state: HostState
  /** The row the overview draws and words: the first row of the first active check, ping preferred. */
  main?: { check: Check; row: Row }
  /** Number of rows in each state. */
  rows: number
}

/** The state of a host over all its active checks and paths. */
export function summarize(checks: Check[], targetId: number): HostSummary {
  const own = checks.filter((c) => c.targetId === targetId)
  const active = own.filter((c) => c.enabled)
  const states: HostState[] = []
  for (const c of active) for (const r of rowsOf(c)) states.push(stateOfRow(r, c.enabled))
  const first = active.find((c) => c.kind === 'icmp') ?? active[0]
  const main = first ? { check: first, row: rowsOf(first)[0]! } : undefined
  if (states.length === 0) return { state: own.length ? 'off' : 'nodata', main, rows: 0 }
  return { state: worst(states), main, rows: states.length }
}

/** How many hosts below a folder (or the whole tree for 0) are in each state. */
export function countBelow(targets: Target[], checks: Check[], folderId: number): Record<HostState, number> {
  const counts: Record<HostState, number> = { ok: 0, degraded: 0, down: 0, nodata: 0, off: 0, error: 0 }
  const kids = new Map<number, Target[]>()
  for (const x of targets) kids.set(x.parentId, [...(kids.get(x.parentId) ?? []), x])
  const walk = (id: number, seen: Set<number>) => {
    for (const x of kids.get(id) ?? []) {
      if (seen.has(x.id)) continue
      seen.add(x.id)
      if (x.kind === 'host') counts[summarize(checks, x.id).state]++
      else walk(x.id, seen)
    }
  }
  walk(folderId, new Set())
  return counts
}

/** The short name of a state, for the legend and the marks in the list. */
export function stateName(s: HostState): string {
  switch (s) {
    case 'ok': return t('Answers')
    case 'degraded': return t('Degraded')
    case 'down': return t('Down')
    case 'error': return t('Cannot measure')
    case 'nodata': return t('No data')
    case 'off': return t('Switched off')
  }
}

/** What the state means, for the legend. */
export function stateHelp(s: HostState): string {
  switch (s) {
    case 'ok': return t('Answers within the limits')
    case 'degraded': return t('Loses packets or answers slowly')
    case 'down': return t('Loses (nearly) every packet')
    case 'error': return t('The check cannot run')
    case 'nodata': return t('No recent measurements')
    case 'off': return t('No active check, nothing is measured')
  }
}

// The same number style as the legend of the graph.
const fmt = (n: number, digits: number) => String(Number(n.toFixed(digits)))

/** The numbers of a row in words, for example "median 12 ms, 3 % loss". Empty without numbers. */
export function numbersOf(status?: RowStatus): string {
  if (!status) return ''
  const parts: string[] = []
  if (status.medianMs !== undefined && status.medianMs !== null) parts.push(t('median {ms} ms', { ms: fmt(status.medianMs, status.medianMs < 10 ? 1 : 0) }))
  if (status.loss !== undefined && status.loss !== null) parts.push(status.loss > 0 ? t('{loss} % loss', { loss: fmt(status.loss, 1) }) : t('no loss'))
  return parts.join(', ')
}

/** The numbers or reason next to a state badge, without the state word the badge already says. */
export function detailOf(state: HostState, row: Row, stepSeconds: number): string {
  const numbers = numbersOf(row.status)
  switch (state) {
    case 'ok': return numbers || t('Running')
    case 'degraded': return numbers
    case 'down': return row.status?.medianMs === undefined ? t('no answers') : numbers
    default: return describeRow(state, row, stepSeconds)
  }
}

/** What a small graph says when it has no points to draw. */
export function emptyGraphText(status?: RowStatus): string {
  return status?.at ? t('No measurements in this range.') : t('No measurements yet.')
}

/** detailOf for a line under a small graph that says emptyGraphText already. */
export function detailUnderGraph(state: HostState, row: Row, stepSeconds: number): string {
  return state === 'nodata' && !row.status?.at ? t('The first round arrives within {n} s.', { n: stepSeconds }) : detailOf(state, row, stepSeconds)
}

/** The state of a row in a sentence, for a tooltip or a label read out by screen readers. */
export function describeRow(state: HostState, row: Row, stepSeconds: number): string {
  const numbers = numbersOf(row.status)
  switch (state) {
    case 'off': return t('Switched off')
    case 'error': return row.problem
    case 'nodata':
      return row.status?.at
        ? t('No new measurements since {time}.', { time: new Date(row.status.at).toLocaleString() })
        : t('No measurements yet. The first round arrives within {n} s.', { n: stepSeconds })
    case 'ok': return numbers ? t('Answers: {numbers}', { numbers }) : t('Running')
    case 'degraded': return t('Degraded: {numbers}', { numbers })
    case 'down': return row.status?.medianMs === undefined ? t('Down: no answers') : t('Down: {numbers}', { numbers })
  }
}

/** The state of a host for its mark in the list, as one sentence for screen readers. */
export function hostLabel(summary: HostSummary, stepSeconds: number): string {
  const name = stateName(summary.state)
  if (!summary.main || summary.state === 'off') return name
  const numbers = numbersOf(summary.main.row.status)
  if (summary.state === 'error') return `${name}: ${summary.main.row.problem}`
  if (summary.state === 'nodata') return describeRow('nodata', summary.main.row, stepSeconds)
  return numbers ? `${name}: ${numbers}` : name
}
