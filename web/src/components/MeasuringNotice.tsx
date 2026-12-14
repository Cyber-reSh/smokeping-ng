import { t } from '../i18n'
import { linkClick } from '../router'

/** Warns that the server cannot keep up with the measurements. Shows nothing while all is well. */
export function MeasuringNotice({ problems }: { problems: string[] }) {
  if (!problems.length) return null
  return (
    <div class="notices">
      {problems.map((p) => (
        <div class="alert alert-warning" role="status" key={p}>
          <strong>{t('Measuring falls behind.')}</strong> {p}{' '}
          <a href="/settings" onClick={linkClick}>{t('Open settings')}</a>
        </div>
      ))}
    </div>
  )
}
