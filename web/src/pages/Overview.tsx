import { useState } from 'preact/hooks'
import { FALLBACK_OVERVIEW_HOURS, OVERVIEW_COMPACT_BELOW_PX, OVERVIEW_PROBLEMS_MAX, OVERVIEW_VIEW_KEY, RANGES } from '../defaults'
import { t, tn } from '../i18n'
import { linkClick, navigate, useSearch } from '../router'
import { childrenOf, useApp } from '../state'
import { summarize, type HostState } from '../status'
import { FolderCard, HostTiles } from '../components/Overview'
import { Icon } from '../components/Icon'
import { buttonClass, Button, cn } from '../ui/Button'
import { Dot, Segmented, Skeleton, type Tone } from '../ui/Controls'
import { Page, PageHeader, SectionTitle } from '../ui/Page'

/** The buckets of the state filter, each with the host states it holds. */
const BUCKETS: Array<{ id: string; label: string; tone: Tone; states: HostState[] }> = [
  { id: 'down', label: 'Down', tone: 'bad', states: ['down', 'error'] },
  { id: 'degraded', label: 'Degraded', tone: 'warn', states: ['degraded'] },
  { id: 'ok', label: 'Answer cleanly', tone: 'ok', states: ['ok'] },
  { id: 'quiet', label: 'No data or off', tone: 'none', states: ['nodata', 'off'] },
]

/** Chip colours by tone while a chip is not chosen: problems stand out, the rest stays quiet. */
const CHIP: Record<Tone, string> = {
  bad: 'border-bad/25 bg-bad-soft text-bad hover:border-bad/50',
  warn: 'border-warn/25 bg-warn-soft text-warn hover:border-warn/50',
  ok: 'text-muted-foreground hover:text-foreground',
  none: 'text-muted-foreground hover:text-foreground',
  neutral: 'text-muted-foreground hover:text-foreground',
}

/** Changes one value in the address of the page and keeps the others. */
function setParam(key: string, value: string | null) {
  const q = new URLSearchParams(location.search)
  if (value === null) q.delete(key)
  else q.set(key, value)
  const s = q.toString()
  navigate(`${location.pathname}${s ? `?${s}` : ''}`, true)
}

type HostView = 'graphs' | 'compact'

/** The view of the hosts without a problem: the stored choice, else short rows on a narrow screen and cards with
 * a graph on a wide one. */
function startView(): HostView {
  try {
    const stored = localStorage.getItem(OVERVIEW_VIEW_KEY)
    if (stored === 'graphs' || stored === 'compact') return stored
  } catch { /* private mode: the width decides */ }
  return typeof matchMedia === 'function' && matchMedia(`(max-width: ${OVERVIEW_COMPACT_BELOW_PX - 1}px)`).matches ? 'compact' : 'graphs'
}

/** The start page: what needs attention now, then the folders, then every other host as a card or a short row. */
export function Overview() {
  const app = useApp()
  const params = new URLSearchParams(useSearch())
  const [view, setView] = useState<HostView>(startView)
  const chooseView = (next: string) => {
    const v: HostView = next === 'compact' ? 'compact' : 'graphs'
    setView(v)
    try { localStorage.setItem(OVERVIEW_VIEW_KEY, v) } catch { /* private mode keeps it for this page */ }
  }
  if (!app.loaded) {
    return (
      <Page wide>
        <PageHeader title={t('Overview')} />
        <div class="grid gap-4 md:grid-cols-3" aria-busy="true">{[0, 1, 2].map((i) => <Skeleton key={i} class="h-44 rounded-xl" />)}</div>
      </Page>
    )
  }
  if (app.targets.length === 0) {
    return (
      <Page wide>
        <PageHeader title={t('Welcome')} />
        <div class="mx-auto mt-10 flex max-w-xl flex-col items-center gap-3 rounded-xl border border-dashed px-8 py-12 text-center">
          <span class="grid size-11 place-items-center rounded-full bg-muted"><Icon name="overview" /></span>
          <h2 class="text-lg font-semibold">{t('Add your first endpoint')}</h2>
          <p class="text-muted-foreground">{t('Every endpoint you add gets a smoke graph: the median round trip time as a line, the spread of all pings as smoke around it.')}</p>
          <p class="text-muted-foreground">{t('Paste a host name, an IP address or a URL. Smokeping-ng resolves it, tests it and starts measuring.')}</p>
          <div class="mt-3 flex flex-wrap justify-center gap-2">
            <Button variant="default" onClick={() => app.openAdd(0)}><Icon name="plus" />{t('Add endpoint')}</Button>
            <a class={buttonClass('outline')} href="/import" onClick={linkClick}><Icon name="import" />{t('Import many hosts')}</a>
          </div>
        </div>
      </Page>
    )
  }

  const range = RANGES.find((r) => r.id === params.get('range'))
  const hours = range?.hours ?? (app.overviewHours || FALLBACK_OVERVIEW_HOURS)
  const preset = range?.id ?? RANGES.find((r) => r.hours === hours)?.id ?? null
  const hosts = app.targets.filter((x) => x.kind === 'host')
  const state = new Map(hosts.map((h) => [h.id, summarize(app.checks, h.id).state]))
  const alarmed = new Set(app.alarms.map((a) => a.targetId))
  const bucket = BUCKETS.find((b) => b.id === params.get('state'))
  const inBucket = (b: (typeof BUCKETS)[number]) => hosts.filter((h) => b.states.includes(state.get(h.id)!))
  const problems = hosts.filter((h) => alarmed.has(h.id) || ['down', 'error', 'degraded'].includes(state.get(h.id)!))
  const fine = hosts.filter((h) => !problems.includes(h) && state.get(h.id) === 'ok')
  const quiet = hosts.filter((h) => !problems.includes(h) && state.get(h.id) !== 'ok')
  const folders = childrenOf(app.targets, 0).filter((x) => x.kind === 'folder')

  const chips = (
    <div role="group" aria-label={t('Show hosts by state')} class="flex flex-wrap items-center gap-2">
      <button type="button" aria-pressed={!bucket} onClick={() => setParam('state', null)}
        class={cn('inline-flex h-7 items-center gap-1.5 rounded-full border px-3 text-xs font-medium', !bucket ? 'border-foreground bg-foreground text-background' : 'text-muted-foreground hover:text-foreground')}>
        {t('All')} <span class="num opacity-80">{hosts.length}</span>
      </button>
      {BUCKETS.map((b) => {
        const n = inBucket(b).length
        if (n === 0 && bucket?.id !== b.id) return null
        const on = bucket?.id === b.id
        return (
          <button key={b.id} type="button" aria-pressed={on} onClick={() => setParam('state', on ? null : b.id)}
            class={cn('inline-flex h-7 items-center gap-1.5 rounded-full border px-3 text-xs font-medium transition-colors', on ? 'border-foreground bg-foreground text-background' : CHIP[b.tone])}>
            <Dot tone={b.tone} />{t(b.label)} <span class="num opacity-80">{n}</span>
          </button>
        )
      })}
    </div>
  )

  const folderSection = folders.length > 0 && (
    <section aria-labelledby="folders-title">
      <SectionTitle id="folders-title">{t('Folders')}</SectionTitle>
      <ul class="grid gap-3 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4">{folders.map((f) => <FolderCard key={f.id} folder={f} />)}</ul>
    </section>
  )

  return (
    <Page wide>
      <PageHeader title={t('Overview')}
        description={tn(hosts.length, '{n} host is monitored.', '{n} hosts are monitored.', { n: hosts.length })}
        actions={<>
          <Segmented label={t('Time range')} value={preset} onChange={(id) => setParam('range', id)}
            options={RANGES.map((r) => ({ id: r.id, label: t(r.label), short: t(r.short) }))} compact />
          <Button variant="default" onClick={() => app.openAdd(0)}><Icon name="plus" /><span class="hidden sm:inline">{t('Add endpoint')}</span><span class="sr-only sm:hidden">{t('Add endpoint')}</span></Button>
        </>} />
      <div class="mb-6 flex flex-wrap items-center gap-x-4 gap-y-2">
        {chips}
        <p class="text-xs text-muted-foreground">{preset ? t('Last {range}', { range: t(RANGES.find((r) => r.id === preset)!.label) }) : tn(hours, 'Last {n} hour', 'Last {n} hours', { n: hours })}</p>
        {fine.length + quiet.length > 0 && (
          <Segmented class="ml-auto" label={t('View of the hosts without a problem')} value={view} onChange={chooseView}
            options={[{ id: 'graphs', label: t('Graphs'), title: t('Every host as a card with its graph') }, { id: 'compact', label: t('Compact'), title: t('Every host as a short row, for long lists') }]} />
        )}
      </div>
      <div class="space-y-8">

      {bucket ? (
        <>
          <section aria-labelledby="bucket-title">
            <SectionTitle id="bucket-title">{t(bucket.label)}</SectionTitle>
            {inBucket(bucket).length
              ? <HostTiles hosts={inBucket(bucket)} label={t(bucket.label)} showPath hours={hours} large={bucket.id === 'down' || bucket.id === 'degraded'} compact={view === 'compact' && (bucket.id === 'ok' || bucket.id === 'quiet')} />
              : <p class="text-muted-foreground">{t('No host is in this state now.')}</p>}
          </section>
          {folderSection}
        </>
      ) : (
        <>
          <section aria-labelledby="problems-title">
            <SectionTitle id="problems-title">{t('Problems now')}</SectionTitle>
            {problems.length === 0 ? (
              <p class="flex items-center gap-2 rounded-xl border bg-ok-soft px-4 py-3 text-ok">
                <Dot tone="ok" />{t('Every host answers within the limits.')}
                {quiet.length > 0 && <span class="text-muted-foreground">{tn(quiet.length, '{n} host has no recent measurements.', '{n} hosts have no recent measurements.', { n: quiet.length })}</span>}
              </p>
            ) : (
              <>
                <HostTiles hosts={problems.slice(0, OVERVIEW_PROBLEMS_MAX)} label={t('Problems now')} showPath hours={hours} large />
                {problems.length > OVERVIEW_PROBLEMS_MAX && <p class="mt-2 text-xs text-muted-foreground">{t('{n} more hosts have problems. Choose Down or Degraded above to see all of them.', { n: problems.length - OVERVIEW_PROBLEMS_MAX })}</p>}
              </>
            )}
          </section>
          {folderSection}
          {fine.length > 0 && (
            <section aria-labelledby="fine-title">
              <SectionTitle id="fine-title">{t('Answer cleanly')}</SectionTitle>
              <HostTiles hosts={fine} label={t('Answer cleanly')} showPath hours={hours} compact={view === 'compact'} />
            </section>
          )}
          {quiet.length > 0 && (
            <section aria-labelledby="quiet-title">
              <SectionTitle id="quiet-title">{t('No data or off')}</SectionTitle>
              <HostTiles hosts={quiet} label={t('No data or off')} showPath hours={hours} compact={view === 'compact'} />
            </section>
          )}
        </>
      )}
      </div>
    </Page>
  )
}
