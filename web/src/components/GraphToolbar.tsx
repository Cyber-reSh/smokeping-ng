import { useEffect, useState } from 'preact/hooks'
import type { ComponentChildren } from 'preact'
import { MAX_SPAN_HOURS, MIN_SPAN_SECONDS, NARROW_QUERY, PAN_BUTTON_SHARE, RANGES, ZOOM_FACTOR } from '../defaults'
import type { GraphView } from '../graph/useGraphView'
import { DEFAULT_RANGE } from '../graph/useGraphView'
import { t } from '../i18n'
import { Button, buttonClass, cn } from '../ui/Button'
import { Segmented, Switch } from '../ui/Controls'
import { inputClass, toast } from '../ui/Feedback'
import { Menu, Popover } from '../ui/Menu'
import { Icon } from './Icon'

/** The value of an <input type="datetime-local"> for a time: local time without seconds. */
function localInput(ms: number): string {
  const d = new Date(ms - new Date(ms).getTimezoneOffset() * 60e3)
  return d.toISOString().slice(0, 16)
}

/** True while the screen is narrow; follows changes of the window size. */
function useNarrow(): boolean {
  const query = () => (typeof window.matchMedia === 'function' ? window.matchMedia(NARROW_QUERY) : null)
  const [narrow, setNarrow] = useState(() => Boolean(query()?.matches))
  useEffect(() => {
    const mq = query()
    if (!mq) return
    const update = () => setNarrow(mq.matches)
    mq.addEventListener('change', update)
    return () => mq.removeEventListener('change', update)
  }, [])
  return narrow
}

/** The form of a custom range inside its popover; explains a wrong range next to the fields. */
function CustomRange({ gv, onDone }: { gv: GraphView; onDone: () => void }) {
  const [note, setNote] = useState('')
  const { bounds, minMs, maxMs, show } = gv
  const apply = (e: Event) => {
    e.preventDefault()
    const form = e.currentTarget as HTMLFormElement
    const from = new Date((form.elements.namedItem('from') as HTMLInputElement).value).getTime()
    const to = new Date((form.elements.namedItem('to') as HTMLInputElement).value).getTime()
    if (!Number.isFinite(from) || !Number.isFinite(to)) return setNote(t('Enter both a start and an end time.'))
    if (from >= to) return setNote(t('The start must lie before the end. Swap the two times or choose a later end.'))
    if (to - from > maxMs) return setNote(t('The longest range is {days} days. Choose a shorter one.', { days: Math.round(MAX_SPAN_HOURS / 24) }))
    if (to - from < minMs) return setNote(t('The shortest range is {seconds} seconds. Choose a longer one.', { seconds: MIN_SPAN_SECONDS }))
    setNote('')
    show({ from, to })
    onDone()
  }
  return (
    <form onSubmit={apply} aria-label={t('Custom range')} class="grid w-72 gap-3">
      <label class="grid gap-1.5 text-sm font-medium">{t('From')}<input class={inputClass} name="from" type="datetime-local" defaultValue={localInput(bounds.from)} /></label>
      <label class="grid gap-1.5 text-sm font-medium">{t('To')}<input class={inputClass} name="to" type="datetime-local" defaultValue={localInput(bounds.to)} /></label>
      {note && <p role="alert" class="text-xs text-bad">{note}</p>}
      <Button type="submit" variant="default">{t('Show range')}</Button>
    </form>
  )
}

/**
 * The tools of a graph in one row: range presets, a custom range, earlier and later, zoom, back to live,
 * the switches for scale and smoke and the link of the view. `heading` names the shown range.
 */
export function GraphToolbar({ gv, smokeSwitch = true, heading, children }: { gv: GraphView; smokeSwitch?: boolean; heading?: string; children?: ComponentChildren }) {
  const { view, bounds, live, log, smoke, minMs, maxMs, show } = gv
  const narrow = useNarrow()

  const copyLink = async () => {
    try {
      await navigator.clipboard.writeText(location.href)
      toast(t('The link to this graph is copied. It opens exactly this range.'), { kind: 'ok' })
    } catch {
      toast(t('The browser did not allow copying. Select the address in the address bar and copy it there.'), { kind: 'error', detail: location.href })
    }
  }
  const icon = buttonClass('ghost', 'icon-sm')
  return (
    <div class="flex flex-wrap items-center gap-2 border-b px-3 py-2.5">
      <Segmented label={t('Time range')} value={'preset' in view ? view.preset : null} onChange={(id) => show({ preset: id })} compact={narrow}
        options={RANGES.map((r) => ({ id: r.id, label: t(r.label), short: t(r.short) }))} />
      <Popover label={t('Custom range')} trigger={(open, toggle) => (
        <button type="button" aria-pressed={open || !live} aria-haspopup="dialog" onClick={toggle}
          class={cn(buttonClass('ghost', 'sm'), (open || !live) && 'bg-muted text-foreground')}>
          <Icon name="calendar" /><span class={narrow ? 'sr-only' : ''}>{t('Custom range')}</span>
        </button>
      )}>
        {(close) => <CustomRange gv={gv} onDone={close} />}
      </Popover>
      <div role="group" aria-label={t('Move and zoom')} class="flex items-center rounded-md border">
        <button type="button" class={icon} aria-label={t('Earlier')} title={t('Earlier (arrow left on the graph)')} onClick={() => gv.pan(-PAN_BUTTON_SHARE)}><Icon name="earlier" /></button>
        <button type="button" class={icon} aria-label={t('Later')} title={t('Later (arrow right on the graph)')} onClick={() => gv.pan(PAN_BUTTON_SHARE)} disabled={live || bounds.to >= Date.now()}><Icon name="later" /></button>
        <button type="button" class={icon} aria-label={t('Zoom in')} title={t('Zoom in (+ on the graph)')} onClick={() => gv.zoomBy(1 / ZOOM_FACTOR, 0.5)} disabled={bounds.to - bounds.from <= minMs}><Icon name="plus" /></button>
        <button type="button" class={icon} aria-label={t('Zoom out')} title={t('Zoom out (− on the graph)')} onClick={() => gv.zoomBy(ZOOM_FACTOR, 0.5)} disabled={bounds.to - bounds.from >= maxMs}><Icon name="minus" /></button>
      </div>
      {!live && (
        <button type="button" onClick={() => show({ preset: DEFAULT_RANGE })}
          class="inline-flex h-7 items-center gap-1.5 rounded-full bg-brand-soft px-3 text-xs font-medium text-brand hover:underline">
          {t('Back to live')}
        </button>
      )}
      {heading && <h2 class={cn('min-w-0 truncate text-[13px] font-normal text-muted-foreground', narrow && live && 'sr-only')}>{heading}</h2>}
      <div class="ml-auto flex flex-wrap items-center gap-x-4 gap-y-2">
        {children}
        {narrow ? (
          // On a narrow screen the switches would take a row of their own and push the graph down.
          <Menu label={t('Display of the graph')} icon="settings" size="icon-sm" align="end" items={[
            { label: t('Logarithmic scale'), icon: log ? 'check' : undefined, hint: log ? t('on') : t('off'), onSelect: () => show(view, { log: !log }, true) },
            smokeSwitch && { label: t('Smoke'), icon: smoke ? 'check' : undefined, hint: smoke ? t('on') : t('off'), onSelect: () => show(view, { smoke: !smoke }, true) },
            'separator',
            { label: t('Copy link'), icon: 'link', onSelect: () => void copyLink() },
          ]} />
        ) : (
          <>
            <Switch label={t('Logarithmic scale')} checked={log} onChange={(next) => show(view, { log: next }, true)} />
            {smokeSwitch && <Switch label={t('Smoke')} checked={smoke} onChange={(next) => show(view, { smoke: next }, true)} />}
            <button type="button" class={icon} aria-label={t('Copy link')} title={t('Copy the link to exactly this view')} onClick={() => void copyLink()}><Icon name="link" /></button>
          </>
        )}
      </div>
    </div>
  )
}
