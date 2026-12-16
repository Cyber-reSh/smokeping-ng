import type { PathSelection, Target } from './api'

/** The path Server alone: what a host measures over when nobody chose anything. */
export const SERVER_ONLY: PathSelection = { paths: [1], groups: [] }

/** The selection that holds from target id upwards: the first one set on it or a folder above, else the path Server. */
export function selectionFrom(targets: Target[], id: number): PathSelection {
  const seen = new Set<number>()
  for (let cur = id; cur !== 0 && !seen.has(cur);) {
    seen.add(cur)
    const t = targets.find((x) => x.id === cur)
    if (!t) break
    if (t.selection) return t.selection
    cur = t.parentId
  }
  return SERVER_ONLY
}
