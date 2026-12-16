import { useEffect, useState } from 'preact/hooks'
import { api, type Check, type PathState, type SeriesResponse, type Target } from '../api'
import { labelOf } from '../checks'
import { CARD_GRAPH_POINTS } from '../defaults'
import { hostsBelow } from '../graph/compare'
import { estimateStepSeconds } from '../graph/math'
import { t } from '../i18n'
import { linkClick } from '../router'
import { useApp } from '../state'
import { Alert } from './Alert'
import { SmokeGraph } from './SmokeGraph'
import { Icon } from './Icon'
import { detailOf, stateName, stateOfRow, type HostState, type Row } from '../status'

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

/** One check of a host as a row: the name and how it is doing, a small smoke graph, the actions. */
export function CheckCard({ check, target, from, to, selected, certWarnDays, onSelect, onEdit, onClone }: Props) {
  const app = useApp()
  const [data, setData] = useState<SeriesResponse | null>(null)
  const [error, setError] = useState<unknown>(null)
  const label = labelOf(check)
  // The small graph shows the first path: the server when it measures, else the first other path.
  const graphOf = check.paths?.[0]?.checkId ?? check.id
  // A check on a folder is a template for the hosts inside; an inherited check comes from such a template.
  const onFolder = target.kind === 'folder'
  const from_ = check.inheritedFrom
  const inherited = Boolean(check.sourceId)
  const ended = inherited && Boolean(check.inheritedEnded)

  useEffect(() => {
    if (onFolder) return
    let current = true
    api.series(target.id, new Date(from).toISOString(), new Date(to).toISOString(), CARD_GRAPH_POINTS, graphOf)
      .then((r) => { if (current) setData(r) })
      .catch(() => { if (current) setData(null) })
    return () => { current = false }
  }, [target.id, graphOf, from, to, onFolder])

  // Each path has its own row; a check without a list (older server) is its own and only path.
  const own: PathState = { pathId: 1, name: '', checkId: check.id, enabled: check.enabled, note: check.lastError || check.note, status: check.status }
  const paths: PathState[] = check.paths?.length ? check.paths : [own]
  const first = paths[0] ?? own
  // Why an inherited check is off: the host switched it off, the host has its own check of that name, or the folder.
  const offText = () => {
    if (!inherited) return t('Switched off')
    if (ended) return t('Measures no more')
    if (check.optOut) return t('Switched off on this host')
    if (app.checks.some((c) => c.targetId === check.targetId && !c.sourceId && labelOf(c) === label)) return t('Off: this host has its own {label}.', { label })
    return t('Switched off at the folder')
  }
  // The state of a row comes from the server (its newest rounds); an alarm and a switched-off check speak first.
  const step = check.stepSeconds || app.stepSeconds
  const stateOf = (r: Row): { cls: HostState; badge: string; text: string; note?: string } => {
    if (!check.enabled) {
      const text = offText()
      return { cls: 'off', badge: t('Switched off'), text: text === t('Switched off') ? '' : text }
    }
    const s = stateOfRow(r, check.enabled)
    if (app.alarms.some((a) => a.checkId === r.checkId)) return { cls: 'down', badge: t('Alarm'), text: detailOf(s, r, step) }
    // A row that answers within the limits keeps the reason of a single lost packet out of the way.
    const note = s !== 'ok' && s !== 'error' && r.problem ? r.problem : ''
    return { cls: s, badge: stateName(s), text: detailOf(s, r, step), note }
  }
  const stateLine = (s: ReturnType<typeof stateOf>, name?: string) => (
    <>
      {name && <span class="check-path-name">{name}</span>}
      <span class={`state-badge state-${s.cls}`}><span class={`dot dot-${s.cls}`} aria-hidden="true" />{s.badge}</span>
      {s.text && <span class="state-text">{s.text}</span>}
      {s.note ? <span class="state-note">{s.note}</span> : null}
    </>
  )
  const rows: Row[] = paths.map((p) => ({ checkId: p.checkId, name: p.name, status: p.status, problem: p.note ?? '' }))
  const single: Row = { ...rows[0]!, status: rows[0]?.status ?? check.status, problem: paths.length === 1 ? (first.note || check.lastError || check.note || '') : '' }
  const state = stateOf(single)

  const expires = check.certExpires ? Date.parse(check.certExpires) : NaN
  const daysLeft = Number.isFinite(expires) ? (expires - Date.now()) / 86400e3 : NaN
  const near = daysLeft < certWarnDays

  const act = async (work: () => Promise<unknown>) => {
    setError(null)
    try { await work(); await app.reload() } catch (e) { setError(e) }
  }
  const toggle = () => act(() => api.patchCheck(check.id, { enabled: !check.enabled }))
  // An inherited check is switched for this host only; the folder keeps it for the others.
  const toggleHere = () => act(() => api.patchCheck(check.id, { enabled: Boolean(check.optOut) }))
  const remove = () => {
    const question = onFolder
      ? t('Delete the check "{label}" of this folder? The hosts inside stop measuring it; their measurements stay until you delete the check there.', { label })
      : t('Delete the check "{label}"? Its measurements are deleted with it. This cannot be undone.', { label })
    if (!confirm(question)) return
    void act(() => api.deleteCheck(check.id))
  }
  const reach = onFolder ? hostsBelow(app.targets, target.id).length : 0

  const stepSeconds = estimateStepSeconds(data?.points ?? [], data?.bucketSeconds || check.stepSeconds || 30)
  return (
    <article class={`check-row${selected ? ' selected' : ''}${onFolder ? ' on-folder' : ''}`} aria-label={label} aria-current={selected ? 'true' : undefined}>
      <div class="check-main">
      <p class="check-head">
        <button type="button" class="check-title" aria-label={t('Show the graph of {label}', { label })} onClick={onSelect}>{label}</button>
        {selected && <span class="sr-only">{t('Shown in the graph')}</span>}
      </p>
      {from_ && !ended && <p class="small inherited"><a href={`/targets/${from_.targetId}`} onClick={linkClick}>{t('From folder {name}', { name: from_.name })}</a></p>}
      {ended && <p class="small muted">{t('No longer inherited from the folder. Its measurements stay until you delete it.')}</p>}
      {onFolder ? (
        <p class="check-state"><span class={`dot dot-${check.enabled ? 'ok' : 'off'}`} aria-hidden="true" /><span class="state-text">{check.enabled ? t('Measures on every host in this folder: {count}.', { count: reach }) : t('Switched off')}</span></p>
      ) : paths.length > 1 ? (
        <ul class="check-paths" aria-label={t('Paths')}>
          {rows.map((r, i) => {
            const s = stateOf(r)
            return <li key={paths[i]!.pathId} class="check-state">{stateLine(s, r.name)}</li>
          })}
        </ul>
      ) : (
        <p class="check-state">{stateLine(state)}</p>
      )}
      {Number.isFinite(expires) && (
        <p class={`cert small${near ? ' warn' : ' muted'}`}>{t('Certificate expires {date}', { date: new Date(expires).toLocaleDateString() })}</p>
      )}
      </div>
      {!onFolder && (
        <div class="check-graph" onClick={onSelect} aria-hidden="true">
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
      )}
      <div class="check-actions">
        {ended ? (
          <button type="button" class="danger" onClick={remove}>{t('Delete')}</button>
        ) : inherited ? (
          <label class="toggle"><input type="checkbox" checked={!check.optOut} onChange={toggleHere} /> {t('Active on this host')}</label>
        ) : (
          <>
            <label class="toggle"><input type="checkbox" checked={check.enabled} onChange={toggle} /> {t('Active')}</label>
            <button type="button" onClick={onEdit}>{t('Edit')}</button>
            <details class="menu">
              <summary aria-label={t('More actions for {label}', { label })}><Icon name="more" /></summary>
              <div class="menu-items">
                {!onFolder && <button type="button" onClick={onClone}>{t('Clone')}</button>}
                <button type="button" class="danger" onClick={remove}>{t('Delete')}</button>
              </div>
            </details>
          </>
        )}
      </div>
      {error ? <div class="check-error"><Alert error={error} /></div> : null}
    </article>
  )
}

