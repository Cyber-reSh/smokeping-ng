import { useEffect, useState } from 'preact/hooks'
import { api, type Check, type SeriesResponse, type Target } from '../api'
import { labelOf } from '../checks'
import { CARD_GRAPH_POINTS } from '../defaults'
import { estimateStepSeconds } from '../graph/math'
import { t } from '../i18n'
import { useApp } from '../state'
import { Alert } from './Alert'
import { SmokeGraph } from './SmokeGraph'

interface Props {
  check: Check
  target: Target
  /** The range of the small graph, in epoch milliseconds. */
  from: number
  to: number
  /** This check has the big graph. */
  selected: boolean
  /** Days before the expiry of a certificate from which the date is shown as a warning. */
  certWarnDays: number
  onSelect: () => void
  onEdit: () => void
  onClone: () => void
}

/** One check of a host: the name, how it is doing, a small smoke graph and the actions. */
export function CheckCard({ check, target, from, to, selected, certWarnDays, onSelect, onEdit, onClone }: Props) {
  const app = useApp()
  const [data, setData] = useState<SeriesResponse | null>(null)
  const [error, setError] = useState<unknown>(null)
  const label = labelOf(check)

  useEffect(() => {
    let current = true
    api.series(target.id, new Date(from).toISOString(), new Date(to).toISOString(), CARD_GRAPH_POINTS, check.id)
      .then((r) => { if (current) setData(r) })
      .catch(() => { if (current) setData(null) })
    return () => { current = false }
  }, [target.id, check.id, from, to])

  const alarm = app.alarms.some((a) => a.checkId === check.id)
  const problem = check.lastError || check.note || ''
  const state = !check.enabled
    ? { cls: 'off', text: t('Switched off') }
    : alarm
      ? { cls: 'bad', text: t('Alarm') }
      : problem
        ? { cls: 'bad', text: problem }
        : { cls: 'ok', text: t('Running') }

  const expires = check.certExpires ? Date.parse(check.certExpires) : NaN
  const daysLeft = Number.isFinite(expires) ? (expires - Date.now()) / 86400e3 : NaN
  const near = daysLeft < certWarnDays

  const act = async (work: () => Promise<unknown>) => {
    setError(null)
    try { await work(); await app.reload() } catch (e) { setError(e) }
  }
  const toggle = () => act(() => api.patchCheck(check.id, { enabled: !check.enabled }))
  const remove = () => {
    if (!confirm(t('Delete the check "{label}"? Its measurements are deleted with it. This cannot be undone.', { label }))) return
    void act(() => api.deleteCheck(check.id))
  }

  const stepSeconds = estimateStepSeconds(data?.points ?? [], data?.bucketSeconds || check.stepSeconds || 30)
  return (
    <article class={`check-card${selected ? ' selected' : ''}`} aria-label={label}>
      <header>
        <button type="button" class="check-title" aria-label={t('Show the graph of {label}', { label })} onClick={onSelect}>{label}</button>
        {selected && <span class="badge">{t('Shown below')}</span>}
      </header>
      <p class="check-state"><span class={`state-dot ${state.cls}`} aria-hidden="true" /><span class="state-text">{state.text}</span></p>
      <div class="check-graph" onClick={onSelect}>
        <SmokeGraph
          compact
          title={label}
          rangeText=""
          points={data?.points ?? []}
          from={from}
          to={to}
          stepSeconds={stepSeconds}
          lossSteps={app.lossSteps}
        />
      </div>
      {Number.isFinite(expires) && (
        <p class={`cert small${near ? ' warn' : ' muted'}`}>{t('Certificate expires {date}', { date: new Date(expires).toLocaleDateString() })}</p>
      )}
      <div class="check-actions">
        <label class="toggle"><input type="checkbox" checked={check.enabled} onChange={toggle} /> {t('Active')}</label>
        <button type="button" onClick={onEdit}>{t('Edit')}</button>
        <button type="button" onClick={onClone}>{t('Clone')}</button>
        <button type="button" class="danger" onClick={remove}>{t('Delete')}</button>
      </div>
      <Alert error={error} />
    </article>
  )
}

