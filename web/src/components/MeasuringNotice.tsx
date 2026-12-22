import { t } from '../i18n'
import { linkClick } from '../router'

/** Warns that the server cannot keep up with the measurements. Shows nothing while all is well. */
export function MeasuringNotice({ problems }: { problems: string[] }) {
  if (!problems.length) return null
  return (
    <div class="border-b border-warn/25 bg-warn-soft px-4 py-2.5 text-[13px] text-warn sm:px-6">
      {problems.map((p) => (
        <div class="mx-auto flex max-w-(--page-max-wide) flex-wrap items-center gap-x-1.5" role="status" key={p}>
          <strong class="font-semibold">{t('The server reports a problem.')}</strong> {p}
          <a class="ml-auto font-medium underline underline-offset-2" href="/settings" onClick={linkClick}>{t('Open settings')}</a>
        </div>
      ))}
    </div>
  )
}
