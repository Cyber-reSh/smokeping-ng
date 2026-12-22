// Pages that are loaded when they are opened, so the first visit loads only the start page and the graph.
import type { ComponentType, FunctionComponent } from 'preact'
import { useEffect, useState } from 'preact/hooks'
import { Alert } from './components/Alert'
import { t } from './i18n'
import { Button } from './ui/Button'
import { Skeleton } from './ui/Controls'
import { Page, PageHeader } from './ui/Page'

export type LazyPage<P> = FunctionComponent<P> & {
  /** Loads the page ahead of time, so opening it later shows it at once. */
  preload: () => Promise<void>
}

/**
 * A page whose code arrives with its first use. Until then it shows its title and a placeholder. When the code
 * cannot be loaded, it says so and offers to try again.
 */
export function lazyPage<P extends object>(title: string, load: () => Promise<ComponentType<P>>): LazyPage<P> {
  let ready: ComponentType<P> | null = null
  let pending: Promise<ComponentType<P>> | null = null
  const fetch = () => {
    pending ??= load().then((c) => (ready = c), (e) => { pending = null; throw e })
    return pending
  }
  const Lazy = ((props: P) => {
    const [, setLoaded] = useState(ready !== null)
    const [failed, setFailed] = useState(false)
    const [attempt, setAttempt] = useState(0)
    useEffect(() => {
      if (ready) return
      let current = true
      fetch().then(() => { if (current) setLoaded(true) }, () => { if (current) setFailed(true) })
      return () => { current = false }
    }, [attempt])
    if (ready) {
      const Ready = ready
      return <Ready {...props} />
    }
    return (
      <Page>
        <PageHeader title={t(title)} />
        {failed ? (
          <div class="flex max-w-2xl flex-col items-start gap-3">
            <Alert error={{
              message: t('The page "{title}" could not be loaded.', { title: t(title) }),
              hint: t('Check the connection to the server and try again. After an update of Smokeping-ng, reload the browser tab.'),
            }} />
            <Button variant="outline" onClick={() => { setFailed(false); setAttempt(attempt + 1) }}>{t('Try again')}</Button>
          </div>
        ) : (
          <div class="grid gap-4" aria-busy="true"><Skeleton class="h-10 max-w-md" /><Skeleton class="h-44 rounded-xl" /></div>
        )}
      </Page>
    )
  }) as LazyPage<P>
  Lazy.preload = () => fetch().then(() => undefined, () => undefined)
  return Lazy
}
