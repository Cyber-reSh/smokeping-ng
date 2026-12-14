import { useEffect, useState } from 'preact/hooks'

const EVENT = 'spng:navigate'

/** Moves to another page of the interface without reloading. */
export function navigate(path: string, replace = false): void {
  if (path === location.pathname + location.search) return
  if (replace) history.replaceState(null, '', path)
  else history.pushState(null, '', path)
  window.dispatchEvent(new Event(EVENT))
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
