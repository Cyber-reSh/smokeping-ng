import type { ActiveAlert } from '../api'
import { ALARM_NOTICE_NAMES } from '../defaults'
import { t } from '../i18n'
import { linkClick } from '../router'

/** Names the alarms that are active now, above every page. Shows nothing while all is well. */
export function AlarmNotice({ alarms }: { alarms: ActiveAlert[] }) {
  if (!alarms.length) return null
  const shown = alarms.slice(0, ALARM_NOTICE_NAMES)
  const more = alarms.length - shown.length
  return (
    <div class="notices">
      <div class="alert alert-error" role="status">
        <strong>{alarms.length === 1 ? t('1 alarm is active.') : t('{count} alarms are active.', { count: alarms.length })}</strong>{' '}
        {shown.map((a, i) => (
          <span key={`${a.ruleId}-${a.checkId}`}>
            {i > 0 && ', '}
            <a href={`/targets/${a.targetId}`} onClick={linkClick}>{a.targetName}</a>
          </span>
        ))}
        {more > 0 && ' ' + t('and {count} more', { count: more })}
        {' · '}
        <a href="/alerts" onClick={linkClick}>{t('Open alarms')}</a>
      </div>
    </div>
  )
}
