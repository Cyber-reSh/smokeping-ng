/**
 * Runs a refresh every so many seconds while the page is visible. A tab in the background rests; when it is shown again
 * after a missed turn it refreshes once at once. 0 seconds switch refreshing off. Returns the function that ends it.
 */
export function refreshEvery(seconds: number, run: () => void): () => void {
  if (seconds <= 0) return () => undefined
  let missed = false
  const timer = setInterval(() => {
    if (document.hidden) missed = true
    else run()
  }, seconds * 1000)
  const shown = () => {
    if (document.hidden || !missed) return
    missed = false
    run()
  }
  document.addEventListener('visibilitychange', shown)
  return () => {
    clearInterval(timer)
    document.removeEventListener('visibilitychange', shown)
  }
}
