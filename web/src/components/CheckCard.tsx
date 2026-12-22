import { useEffect, useState } from 'preact/hooks'
import { api, type Check, type PathState, type SeriesResponse, type Target } from '../api'
import { labelOf } from '../checks'
import { CARD_GRAPH_POINTS } from '../defaults'
import { hostsBelow } from '../graph/compare'
import { estimateStepSeconds } from '../graph/math'
import { t } from '../i18n'
import { linkClick } from '../router'
import { targetPathOf, useApp } from '../state'
import { Alert } from './Alert'
import { SmokeGraph } from './SmokeGraph'
import { Button, cn } from '../ui/Button'
import { Dot, Switch, TONE_TEXT } from '../ui/Controls'
import { confirmAction } from '../ui/Feedback'
import { Menu } from '../ui/Menu'
import { toneOf } from './Tree'
import { detailUnderGraph, emptyGraphText, stateName, stateOfRow, type HostState, type Row } from '../status'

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
    if (app.alarms.some((a) => a.checkId === r.checkId)) return { cls: 'down', badge: t('Alarm'), text: detailUnderGraph(s, r, step) }
    // A row that answers within the limits keeps the reason of a single lost packet out of the way.
    const note = s !== 'ok' && s !== 'error' && r.problem ? r.problem : ''
    return { cls: s, badge: stateName(s), text: detailUnderGraph(s, r, step), note }
  }
  const stateLine = (s: ReturnType<typeof stateOf>, name?: string) => (
    <>
      {name && <span class="font-medium text-foreground">{name}</span>}
      <span class={cn('inline-flex items-center gap-1.5 font-medium', TONE_TEXT[toneOf(s.cls)])}><Dot tone={toneOf(s.cls)} state={s.cls} />{s.badge}</span>
      {s.text && <span>{s.text}</span>}
      {s.note ? <span class="text-bad">{s.note}</span> : null}
    </>
  )
  const noticeLine = (notice?: string) => (check.enabled && notice ? <span class="basis-full text-warn">{notice}</span> : null)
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
  const remove = async () => {
    const ok = await confirmAction({
      title: t('Delete the check "{label}"?', { label }),
      body: onFolder
        ? t('The check goes to the trash, and the hosts inside stop measuring it. You can restore it there.')
        : t('It goes to the trash and is no longer measured. You can restore it with its measurements.'),
      action: t('Move to trash'),
    })
    if (ok) await act(() => api.deleteCheck(check.id))
  }
  const reach = onFolder ? hostsBelow(app.targets, target.id).length : 0

  const stepSeconds = estimateStepSeconds(data?.points ?? [], data?.bucketSeconds || check.stepSeconds || 30)
  const line = 'flex flex-wrap items-center gap-x-2 gap-y-0.5 text-xs text-muted-foreground'
  return (
    <article aria-label={label} aria-current={selected ? 'true' : undefined}
      class={cn('grid gap-x-5 gap-y-3 rounded-xl border bg-card p-4 shadow-xs md:items-center',
        onFolder ? 'md:grid-cols-[minmax(0,1fr)_auto]' : 'md:grid-cols-[minmax(0,18rem)_minmax(0,1fr)_auto]',
        selected && 'border-brand/50 ring-1 ring-brand/25')}>
      <div class="min-w-0 space-y-1">
        <p class="flex flex-wrap items-center gap-2">
          <button type="button" class="truncate text-left font-medium hover:underline" aria-label={t('Show the graph of {label}', { label })} onClick={onSelect}>{label}</button>
          {selected && <span class="rounded bg-brand-soft px-1.5 text-xs font-medium text-brand">{t('Shown in the graph')}</span>}
        </p>
        {from_ && !ended && <p class="text-xs"><a class="text-brand hover:underline" href={targetPathOf(app.targets, from_.targetId)} onClick={linkClick}>{t('From folder {name}', { name: from_.name })}</a></p>}
        {ended && <p class="text-xs text-muted-foreground">{t('No longer inherited from the folder. Its measurements stay until you delete it.')}</p>}
        {onFolder ? (
          <p class={line}><Dot tone={check.enabled ? 'ok' : 'none'} state={check.enabled ? 'ok' : 'off'} /><span>{check.enabled ? t('Measures on every host in this folder: {count}.', { count: reach }) : t('Switched off')}</span></p>
        ) : paths.length > 1 ? (
          <ul class="space-y-0.5" aria-label={t('Measured from')}>
            {rows.map((r, i) => <li key={paths[i]!.pathId} class={line}>{stateLine(stateOf(r), r.name)}{noticeLine(paths[i]!.notice)}</li>)}
          </ul>
        ) : (
          <p class={line}>{stateLine(state)}{noticeLine(first.notice || check.notice)}</p>
        )}
        {Number.isFinite(expires) && (
          <p class={cn('text-xs', near ? 'font-medium text-warn' : 'text-muted-foreground')}>{t('Certificate expires {date}', { date: new Date(expires).toLocaleDateString() })}</p>
        )}
      </div>
      {!onFolder && (
        <div class="min-w-0 cursor-pointer" onClick={onSelect} aria-hidden="true">
          <SmokeGraph compact height="h-12" title={label} rangeText="" empty={emptyGraphText(rows[0]?.status ?? check.status)} points={data?.points ?? []} from={from} to={to} stepSeconds={stepSeconds} lossSteps={app.lossSteps} />
        </div>
      )}
      <div class="flex flex-wrap items-center gap-2 md:justify-end">
        {ended ? (
          <Button variant="outline" size="sm" class="text-bad" onClick={() => void remove()}>{t('Delete')}</Button>
        ) : inherited ? (
          <Switch label={t('Active on this host')} checked={!check.optOut} onChange={() => void toggleHere()} />
        ) : (
          <>
            <Switch label={t('Active')} checked={check.enabled} onChange={() => void toggle()} />
            <Button variant="outline" size="sm" onClick={onEdit}>{t('Edit')}</Button>
            <Menu label={t('More actions for {label}', { label })} size="icon-sm" align="end" items={[
              !onFolder && { label: t('Clone'), icon: 'copy', onSelect: onClone },
              'separator',
              { label: t('Delete'), icon: 'trash', danger: true, onSelect: () => void remove() },
            ]} />
          </>
        )}
      </div>
      {check.warning && <div class="md:col-span-full"><Alert error={check.warning} kind="warning" /></div>}
      {error ? <div class="md:col-span-full"><Alert error={error} /></div> : null}
    </article>
  )
}

