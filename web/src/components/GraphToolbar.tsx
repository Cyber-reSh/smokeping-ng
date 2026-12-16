import { useState } from 'preact/hooks'
import { MAX_SPAN_HOURS, MIN_SPAN_SECONDS, PAN_BUTTON_SHARE, RANGES, ZOOM_FACTOR } from '../defaults'
import type { GraphView } from '../graph/useGraphView'
import { DEFAULT_RANGE } from '../graph/useGraphView'
import { t } from '../i18n'
import { Icon } from './Icon'

/** The value of an <input type="datetime-local"> for a time: local time without seconds. */
function localInput(ms: number): string {
  const d = new Date(ms - new Date(ms).getTimezoneOffset() * 60e3)
  return d.toISOString().slice(0, 16)
}

/** Range presets, custom range, move and zoom buttons, scale and smoke switches and the link of the view. */
export function GraphToolbar({ gv, smokeSwitch = true, children }: { gv: GraphView; smokeSwitch?: boolean; children?: preact.ComponentChildren }) {
  const [custom, setCustom] = useState(false)
  const [note, setNote] = useState('')
  const { view, bounds, live, log, smoke, minMs, maxMs, show } = gv

  const applyCustom = (e: Event) => {
    e.preventDefault()
    const form = e.currentTarget as HTMLFormElement
    const from = new Date((form.elements.namedItem('from') as HTMLInputElement).value).getTime()
    const to = new Date((form.elements.namedItem('to') as HTMLInputElement).value).getTime()
    if (!Number.isFinite(from) || !Number.isFinite(to)) return setNote(t('Enter both a start and an end time.'))
    if (from >= to) return setNote(t('The start must lie before the end. Swap the two times or choose a later end.'))
    if (to - from > maxMs) return setNote(t('The longest range is {days} days. Choose a shorter one.', { days: Math.round(MAX_SPAN_HOURS / 24) }))
    if (to - from < minMs) return setNote(t('The shortest range is {seconds} seconds. Choose a longer one.', { seconds: MIN_SPAN_SECONDS }))
    setNote('')
    setCustom(false)
    show({ from, to })
  }

  const copyLink = async () => {
    try {
      await navigator.clipboard.writeText(location.href)
      setNote(t('The link to this graph is copied. It opens exactly this range.'))
    } catch {
      prompt(t('Copy the link to this graph'), location.href)
    }
  }

  return (
    <>
      <div class="graph-tools">
        <div class="ranges segmented" role="group" aria-label={t('Time range')}>
          {RANGES.map((r) => (
            <button key={r.id} type="button" aria-pressed={'preset' in view && view.preset === r.id} onClick={() => show({ preset: r.id })}>{t(r.label)}</button>
          ))}
          <button type="button" aria-pressed={custom || !live} onClick={() => setCustom(!custom)}>{t('Custom range')}</button>
        </div>
        <div class="tool-group" role="group" aria-label={t('Move and zoom')}>
          <button type="button" class="icon" aria-label={t('Earlier')} title={t('Earlier (arrow left on the graph)')} onClick={() => gv.pan(-PAN_BUTTON_SHARE)}><Icon name="earlier" /></button>
          <button type="button" class="icon" aria-label={t('Later')} title={t('Later (arrow right on the graph)')} onClick={() => gv.pan(PAN_BUTTON_SHARE)} disabled={live || bounds.to >= Date.now()}><Icon name="later" /></button>
          <button type="button" class="icon" aria-label={t('Zoom in')} title={t('Zoom in (+ on the graph)')} onClick={() => gv.zoomBy(1 / ZOOM_FACTOR, 0.5)} disabled={bounds.to - bounds.from <= minMs}><Icon name="plus" /></button>
          <button type="button" class="icon" aria-label={t('Zoom out')} title={t('Zoom out (− on the graph)')} onClick={() => gv.zoomBy(ZOOM_FACTOR, 0.5)} disabled={bounds.to - bounds.from >= maxMs}><Icon name="minus" /></button>
          {!live && <button type="button" onClick={() => show({ preset: DEFAULT_RANGE })}>{t('Back to live')}</button>}
        </div>
        <div class="tool-group" role="group" aria-label={t('Display')}>
          <button type="button" aria-pressed={log} title={t('Logarithmic scale')} onClick={() => show(view, { log: !log }, true)}>{t('Logarithmic scale')}</button>
          {smokeSwitch && <button type="button" aria-pressed={smoke} onClick={() => show(view, { smoke: !smoke }, true)}>{t('Smoke')}</button>}
          {children}
          <button type="button" onClick={copyLink}>{t('Copy link')}</button>
        </div>
      </div>
      {custom && (
        <form class="custom-range" onSubmit={applyCustom} aria-label={t('Custom range')}>
          <label>{t('From')}<input name="from" type="datetime-local" defaultValue={localInput(bounds.from)} /></label>
          <label>{t('To')}<input name="to" type="datetime-local" defaultValue={localInput(bounds.to)} /></label>
          <button type="submit" class="primary">{t('Show range')}</button>
        </form>
      )}
      {note && <p class="muted" role="status">{note}</p>}
    </>
  )
}
