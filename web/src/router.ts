import { useEffect, useRef, useState } from 'preact/hooks'

const EVENT = 'spng:navigate'

/** Asked before the interface moves to another page; resolves true when the move may happen. */
type LeaveGuard = () => Promise<boolean>
let leaveGuard: LeaveGuard | null = null
/** The address the question belongs to, so the back button can be undone while the question is open. */
let guardedAt = ''
let asking = false

// The back and forward buttons of the browser have moved already when the page hears of it. While a page holds
// unsaved input, the address is put back first, the question is asked, and a yes repeats the move. This listener
// is registered before any page listens, so the pages hear nothing of a move that is taken back.
if (typeof window !== 'undefined') {
  window.addEventListener('popstate', (e) => {
    const guard = leaveGuard
    if (!guard || location.pathname + location.search === guardedAt) return
    e.stopImmediatePropagation()
    history.pushState(null, '', guardedAt)
    if (asking) return
    asking = true
    void guard().then((ok) => {
      if (!ok) return
      if (leaveGuard === guard) leaveGuard = null
      history.back()
    }).finally(() => { asking = false })
  })
}

/** Moves to another page of the interface without reloading. */
export function navigate(path: string, replace = false): void {
  if (path === location.pathname + location.search) return
  const go = () => {
    if (replace) history.replaceState(null, '', path)
    else history.pushState(null, '', path)
    window.dispatchEvent(new Event(EVENT))
  }
  // A change of the query stays on the page, so it asks nothing.
  const staysOnPage = path.split(/[?#]/)[0] === location.pathname
  if (!leaveGuard || staysOnPage) {
    go()
    if (leaveGuard) guardedAt = location.pathname + location.search
    return
  }
  if (asking) return
  asking = true
  void leaveGuard().then((ok) => { if (ok) go() }).finally(() => { asking = false })
}

/** While active, `ask` runs before a link, a shortcut or the back button leaves the page, and the browser asks
 * before the tab closes or reloads. For pages that hold input that is not saved yet. */
export function useLeaveGuard(active: boolean, ask: LeaveGuard): void {
  const latest = useRef(ask)
  latest.current = ask
  useEffect(() => {
    if (!active) return
    const guard = () => latest.current()
    const warn = (e: BeforeUnloadEvent) => e.preventDefault()
    leaveGuard = guard
    guardedAt = location.pathname + location.search
    window.addEventListener('beforeunload', warn)
    return () => {
      if (leaveGuard === guard) leaveGuard = null
      window.removeEventListener('beforeunload', warn)
    }
  }, [active])
}

/** The current path; the component renders again whenever it changes. */
export function usePath(): string {
  const [path, setPath] = useState(location.pathname)
  useEffect(() => {
    const update = () => setPath(location.pathname)
    window.addEventListener('popstate', update)
    window.addEventListener(EVENT, update)
    update() // the address may have changed between the first render and this moment
    return () => {
      window.removeEventListener('popstate', update)
      window.removeEventListener(EVENT, update)
    }
  }, [])
  return path
}

/** The query of the current address ("?range=30h"); the component renders again whenever it changes. */
export function useSearch(): string {
  const [search, setSearch] = useState(location.search)
  useEffect(() => {
    const update = () => setSearch(location.search)
    window.addEventListener('popstate', update)
    window.addEventListener(EVENT, update)
    update() // the address may have changed between the first render and this moment
    return () => {
      window.removeEventListener('popstate', update)
      window.removeEventListener(EVENT, update)
    }
  }, [])
  return search
}

/** Click handler for links: plain left clicks navigate in place, everything else keeps the browser default. */
export function linkClick(e: MouseEvent): void {
  const a = e.currentTarget as HTMLAnchorElement
  if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || a.target) return
  e.preventDefault()
  navigate(a.getAttribute('href') ?? '/')
}
