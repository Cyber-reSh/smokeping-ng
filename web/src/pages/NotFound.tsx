import { linkClick } from '../router'
import { t } from '../i18n'
import { buttonClass } from '../ui/Button'
import { Page, PageHeader } from '../ui/Page'

/** Shown for an address that no page answers to, so a mistyped or outdated link is not taken for the overview. */
export function NotFound({ path }: { path: string }) {
  return (
    <Page>
      <PageHeader title={t('Page not found')} />
      <div class="max-w-prose space-y-4">
        <p>{t('No page answers to the address {path}.', { path })}</p>
        <p class="text-muted-foreground">{t('Check the address for a typing mistake, or find the host or page with the search (Ctrl K).')}</p>
        <a href="/" onClick={linkClick} class={buttonClass('default')}>{t('To the overview')}</a>
      </div>
    </Page>
  )
}
