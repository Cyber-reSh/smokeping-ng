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
  signOut: () => void
}

export const AppContext = createContext<AppState | null>(null)

export function useApp(): AppState {
  const v = useContext(AppContext)
  if (!v) throw new Error('useApp must be used inside the signed-in application')
  return v
}

/** The folder path of a target, for example "Berlin / Core". */
export function pathOf(targets: Target[], id: number): string {
  const byId = new Map(targets.map((x) => [x.id, x]))
  const parts: string[] = []
  for (let cur = byId.get(id); cur; cur = cur.parentId ? byId.get(cur.parentId) : undefined) parts.unshift(cur.name)
  return parts.join(' / ')
}
