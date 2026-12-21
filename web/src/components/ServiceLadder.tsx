import { t } from '../i18n'
import { NO_READY_KINDS, rungsOf, type RungId } from '../checks'

interface Props {
  kind: string
  ticked: RungId[]
  onToggle: (id: RungId) => void
  /** The shortest step of a check with wrong sign-ins, in seconds. */
  rejectMin: number
}

/**
 * The checks of one service as a ladder from the simplest question to the deepest. Every rung becomes a check of its
 * own with its own graph and alarm, so a drop shows the rung where the time gets lost.
 */
export function ServiceLadder({ kind, ticked, onToggle, rejectMin }: Props) {
  const rungs = rungsOf(kind)
  if (!rungs.length) return null
  return (
    <fieldset class="space-y-2 rounded-lg border bg-muted/30 p-3">
      <legend class="px-1 text-sm font-medium">{t('Checks to add for this service')}</legend>
      <p class="text-xs text-muted-foreground">{t('Every rung is a check of its own, from the simplest question to the deepest. When the time grows, the graphs show on which rung.')}</p>
      {NO_READY_KINDS.has(kind) && (
        <p class="text-xs text-muted-foreground">{t('This server counts a connection that ends before the sign-in as an error and blocks the machine after a number of them. For that reason there is no rung for the open port and none for a ready server: every rung below signs in.')}</p>
      )}
      <ol class="space-y-2">
        {rungs.map((r, i) => (
          <li key={r.id}>
            <label class="flex items-start gap-3 text-sm">
              <input class="mt-1 size-4 shrink-0" type="checkbox" checked={ticked.includes(r.id)} onChange={() => onToggle(r.id)} />
              <span class="grid gap-0.5">
                <span class="font-medium"><span class="mr-1.5 text-muted-foreground tabular-nums">{i + 1}.</span>{t(r.label)}</span>
                <span class="text-xs text-muted-foreground">{t(r.help)}{r.id === 'reject' ? ' ' + t('Its step is at least {seconds} seconds.', { seconds: rejectMin }) : ''}</span>
              </span>
            </label>
          </li>
        ))}
      </ol>
    </fieldset>
  )
}
