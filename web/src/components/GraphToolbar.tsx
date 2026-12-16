import { useEffect, useRef, useState } from 'preact/hooks'
import { MAX_SPAN_HOURS, MIN_SPAN_SECONDS, NARROW_QUERY, PAN_BUTTON_SHARE, RANGES, ZOOM_FACTOR } from '../defaults'
import type { GraphView } from '../graph/useGraphView'
import { DEFAULT_RANGE } from '../graph/useGraphView'
import { t } from '../i18n'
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

/** Range presets, custom range, move and zoom buttons, scale and smoke switches and the link of the view. */
export function GraphToolbar({ gv, smokeSwitch = true, children }: { gv: GraphView; smokeSwitch?: boolean; children?: preact.ComponentChildren }) {
  const [custom, setCustom] = useState(false)
  const [note, setNote] = useState('')
  const { view, bounds, live, log, smoke, minMs, maxMs, show } = gv
  const narrow = useNarrow()
  const options = useRef<HTMLDetailsElement>(null)
  // Closes the options menu before its action runs.
  const pick = (action: () => void) => () => { if (options.current) options.current.open = false; action() }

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

  const moveZoom = (
    <>
          <button type="button" class="icon" aria-label={t('Earlier')} title={t('Earlier (arrow left on the graph)')} onClick={() => gv.pan(-PAN_BUTTON_SHARE)}><Icon name="earlier" /></button>
          <button type="button" class="icon" aria-label={t('Later')} title={t('Later (arrow right on the graph)')} onClick={() => gv.pan(PAN_BUTTON_SHARE)} disabled={live || bounds.to >= Date.now()}><Icon name="later" /></button>
          <button type="button" class="icon" aria-label={t('Zoom in')} title={t('Zoom in (+ on the graph)')} onClick={() => gv.zoomBy(1 / ZOOM_FACTOR, 0.5)} disabled={bounds.to - bounds.from <= minMs}><Icon name="plus" /></button>
          <button type="button" class="icon" aria-label={t('Zoom out')} title={t('Zoom out (− on the graph)')} onClick={() => gv.zoomBy(ZOOM_FACTOR, 0.5)} disabled={bounds.to - bounds.from >= maxMs}><Icon name="minus" /></button>
    </>
  )
  const presets = RANGES.map((r) => (
    <button key={r.id} type="button" aria-pressed={'preset' in view && view.preset === r.id} aria-label={narrow ? t(r.label) : undefined} onClick={() => show({ preset: r.id })}>{narrow ? t(r.short) : t(r.label)}</button>
  ))

  return (
    <>
      {narrow ? (
        <div class="graph-tools narrow">
          <div class="ranges segmented" role="group" aria-label={t('Time range')}>{presets}</div>
          <div class="tool-group" role="group" aria-label={t('Move and zoom')}>
            {moveZoom}
            {smokeSwitch && <button type="button" aria-pressed={smoke} onClick={() => show(view, { smoke: !smoke }, true)}>{t('Smoke')}</button>}
            <details class="menu down" ref={options}>
              <summary aria-label={t('Graph options')} title={t('Graph options')}><Icon name="more" /></summary>
              <div class="menu-items">
                <button type="button" aria-pressed={custom || !live} onClick={pick(() => setCustom(!custom))}>{t('Custom range')}</button>
                <button type="button" aria-pressed={log} onClick={pick(() => show(view, { log: !log }, true))}>{t('Logarithmic scale')}</button>
                <button type="button" onClick={pick(() => void copyLink())}>{t('Copy link')}</button>
              </div>
            </details>
          </div>
          {!live && <button type="button" onClick={() => show({ preset: DEFAULT_RANGE })}>{t('Back to live')}</button>}
          {children}
        </div>
      ) : (
      <div class="graph-tools">
        <div class="ranges segmented" role="group" aria-label={t('Time range')}>
          {presets}
          <button type="button" aria-pressed={custom || !live} onClick={() => setCustom(!custom)}>{t('Custom range')}</button>
        </div>
        <div class="tool-group" role="group" aria-label={t('Move and zoom')}>
          {moveZoom}
          {!live && <button type="button" onClick={() => show({ preset: DEFAULT_RANGE })}>{t('Back to live')}</button>}
        </div>
        <div class="tool-group" role="group" aria-label={t('Display')}>
          <button type="button" aria-pressed={log} title={t('Logarithmic scale')} onClick={() => show(view, { log: !log }, true)}>{t('Logarithmic scale')}</button>
          {smokeSwitch && <button type="button" aria-pressed={smoke} onClick={() => show(view, { smoke: !smoke }, true)}>{t('Smoke')}</button>}
          {children}
          <button type="button" onClick={copyLink}>{t('Copy link')}</button>
        </div>
      </div>
      )}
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
