import { t } from '../i18n'
import { Icon } from './Icon'

/**
 * Says that the page could not be refreshed and since when it shows an old state. It stays in view while the
 * page scrolls, on a phone below the top bar, because everything under it may be out of date.
 */
export function StaleNotice({ error, since, onRetry }: { error: unknown; since: number | null; onRetry: () => void }) {
  if (!error) return null
  const message = error instanceof Error ? error.message : String(error)
  return (
    <div class="sticky top-14 z-10 border-b border-bad/25 bg-bad-soft px-4 py-2.5 text-[13px] text-bad short:top-0 sm:px-6 lg:top-0" role="alert">
      <div class="mx-auto flex max-w-(--page-max-wide) flex-wrap items-center gap-x-1.5 gap-y-1">
        <Icon name="alert" class="mr-1 shrink-0" />
        <strong class="font-semibold">{message}</strong>
        <span>
          {since === null
            ? t('Nothing could be loaded yet. The page fills as soon as the server answers.')
            : t('This page shows the state of {time}. It refreshes as soon as the server answers.', { time: new Date(since).toLocaleTimeString() })}
        </span>
        <button type="button" class="ml-auto rounded-sm font-medium underline underline-offset-2" onClick={onRetry}>{t('Try now')}</button>
      </div>
    </div>
  )
}
