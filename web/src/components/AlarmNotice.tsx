import type { ActiveAlert, Target } from '../api'
import { ALARM_NOTICE_NAMES } from '../defaults'
import { t } from '../i18n'
import { linkClick } from '../router'
import { targetPathOf } from '../state'
import { Icon } from './Icon'

/** Names the alarms that are active now, above every page. Shows nothing while all is well. */
export function AlarmNotice({ alarms, targets = [] }: { alarms: ActiveAlert[]; targets?: Target[] }) {
  if (!alarms.length) return null
  const shown = alarms.slice(0, ALARM_NOTICE_NAMES)
  const more = alarms.length - shown.length
  return (
    <div class="border-b border-bad/25 bg-bad-soft px-4 py-2.5 text-[13px] text-bad sm:px-6">
      <div class="mx-auto flex max-w-(--page-max-wide) flex-wrap items-center gap-x-1.5" role="status">
        <Icon name="alarms" class="mr-1" />
        <strong>{alarms.length === 1 ? t('1 alarm is active.') : t('{count} alarms are active.', { count: alarms.length })}</strong>{' '}
        {/* On a phone the names would take three more lines on every page; the tree and the alarms page have them. */}
        <span data-names class="max-sm:hidden">
          {shown.map((a, i) => (
            <span key={`${a.ruleId}-${a.checkId}`}>
              {i > 0 && ', '}
              <a class="font-medium underline-offset-2 hover:underline" href={targetPathOf(targets, a.targetId)} onClick={linkClick}>{a.targetName}</a>
            </span>
          ))}
          {more > 0 && ' ' + t('and {count} more', { count: more })}
        </span>
        <a class="touch-area ml-auto font-medium underline underline-offset-2" href="/alerts" onClick={linkClick}>{t('Open alarms')}</a>
      </div>
    </div>
  )
}
