import { createContext } from 'preact'
import { useContext } from 'preact/hooks'
import type { ActiveAlert, Check, Target, User } from './api'

export interface AppState {
  user: User
  targets: Target[]
  checks: Check[]
  alarms: ActiveAlert[]
  lossSteps: Array<[number, string]>
  /** Seconds between two rounds of a check without its own step (setting check.step_seconds). */
  stepSeconds: number
  /** Hours the small graphs of the overviews show (setting graph.default_range_hours). */
  overviewHours: number
  /** The first list of endpoints has arrived; before that, empty lists mean nothing yet. */
  loaded: boolean
  reload: () => Promise<void>
  openAdd: (parentId?: number) => void
  /** Opens the dialog for a new folder inside parentId (0 for the top level). */
  openNewFolder: (parentId?: number) => void
  signOut: () => void
}

export const AppContext = createContext<AppState | null>(null)

export function useApp(): AppState {
  const v = useContext(AppContext)
  if (!v) throw new Error('useApp must be used inside the signed-in application')
  return v
}

/** The stored order of items in a folder: their place, then folders before hosts and the name for equal places. */
export function treeOrder(a: Target, b: Target): number {
  return (a.position ?? 0) - (b.position ?? 0) || (a.kind === b.kind ? 0 : a.kind === 'folder' ? -1 : 1) || a.name.localeCompare(b.name)
}

/** The items directly inside parentId (0 for the top level), in their stored order. */
export function childrenOf(targets: Target[], parentId: number): Target[] {
  return targets.filter((x) => x.parentId === parentId).sort(treeOrder)
}

/** True when id is folder or lies somewhere below it. */
export function isWithin(targets: Target[], id: number, folder: number): boolean {
  const byId = new Map(targets.map((x) => [x.id, x]))
  for (let cur = byId.get(id); cur; cur = cur.parentId ? byId.get(cur.parentId) : undefined) if (cur.id === folder) return true
  return false
}

/** The folder path of a target, for example "Berlin / Core". */
export function pathOf(targets: Target[], id: number): string {
  const byId = new Map(targets.map((x) => [x.id, x]))
  const parts: string[] = []
  for (let cur = byId.get(id); cur; cur = cur.parentId ? byId.get(cur.parentId) : undefined) parts.unshift(cur.name)
  return parts.join(' / ')
}
