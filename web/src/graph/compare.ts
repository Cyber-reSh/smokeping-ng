// Pure helpers for the comparison of several hosts in one graph.
import { logAxis, niceTicks, stepsAt, yMaxFor, type Point } from './math'

/** One host in a comparison. */
export interface CompareSeries {
  id: number
  name: string
  color: string
  points: Point[]
  /** Distance between two measuring rounds of this host in ms; larger distances show as a gap. */
  stepMs: number
  visible: boolean
  /** Where the name in the legend leads; the page of the host with the number id when it is missing. */
  href?: string
}

/** Reads the host keys of ?hosts=k7m2p9xq4t,b3n8r2s6wa: public IDs (or numbers from older links) of lower-case
 * letters and digits, each once, at most `max`. */
export function parseHosts(text: string | null, max: number): string[] {
  const out: string[] = []
  for (const part of (text ?? '').split(',')) {
    const key = part.trim()
    if (/^[a-z0-9]+$/.test(key) && !/^0+$/.test(key) && !out.includes(key)) out.push(key)
    if (out.length >= max) break
  }
  return out
}

/** The color of the host at a position of the list; the colors repeat when the list is longer than the palette. */
export function colorAt(index: number, colors: string[]): string {
  return colors.length ? (colors[index % colors.length] as string) : '#888888'
}

/** Only the median of every round, as a point, so that the axis fits the lines and ignores the smoke. */
function medians(points: Point[]): Point[] {
  return points.filter((p) => p.median !== null).map((p) => ({ ...p, ranks: [p.median as number] }))
}

/** The one line whose smoke is drawn: the only visible one, when the smoke is switched on. */
export function smokeOf(series: CompareSeries[], smoke: boolean | undefined): CompareSeries | undefined {
  const shown = series.filter((s) => s.visible)
  return smoke && shown.length === 1 ? shown[0] : undefined
}

/** The shared value axis of all visible hosts: linear from 0 or logarithmic. The axis of a line with smoke reaches the top of the smoke. */
export function compareAxis(series: CompareSeries[], log: boolean, smoke?: boolean): { ticks: number[]; max: number; min?: number } {
  const withSmoke = smokeOf(series, smoke)
  const all = series.filter((s) => s.visible).flatMap((s) => (s === withSmoke ? s.points : medians(s.points)))
  if (log) {
    const a = logAxis(all)
    return { ticks: a.ticks, max: a.max, min: a.min }
  }
  return niceTicks(yMaxFor(all))
}

/** The time of the point (of any visible host) nearest to `ms`, or null without points. */
export function snapTime(series: CompareSeries[], ms: number): number | null {
  let best: number | null = null
  let dist = Infinity
  for (const s of series) {
    if (!s.visible) continue
    for (const p of s.points) {
      const t = Date.parse(p.at)
      const d = Math.abs(t - ms)
      if (d < dist) {
        dist = d
        best = t
      }
    }
  }
  return best
}

/** The point of every host at (or right next to) a time; null where the host has no round that close. */
export function valuesAt(series: CompareSeries[], ms: number): Array<{ id: number; point: Point | null }> {
  return series.map((s) => {
    const times = s.points.map((p) => Date.parse(p.at))
    let best = -1
    let dist = Infinity
    times.forEach((time, i) => {
      const d = Math.abs(time - ms)
      if (d < dist) {
        dist = d
        best = i
      }
    })
    if (best < 0) return { id: s.id, point: null }
    // The step around the point; a part measured with a longer interval has its rounds further apart. Three
    // distances to each side are all the step at the point and its follower can depend on.
    const start = Math.max(0, best - 4)
    const steps = stepsAt(times.slice(start, best + 6), s.stepMs)
    const step = Math.max(steps[best - start] ?? s.stepMs, steps[best - start + 1] ?? s.stepMs)
    return { id: s.id, point: dist <= step * 1.5 ? s.points[best]! : null }
  })
}

/** The hosts below a folder (all depths) in list order, for the link "Compare all hosts in this folder". */
export function hostsBelow(targets: Array<{ id: number; parentId: number; kind: string }>, folderId: number): number[] {
  const out: number[] = []
  const walk = (parent: number) => {
    for (const x of targets.filter((y) => y.parentId === parent)) {
      if (x.kind === 'host') out.push(x.id)
      else walk(x.id)
    }
  }
  walk(folderId)
  return out
}
