import { useMemo, useRef, useState } from 'preact/hooks'
import { api, ApiError, type RRDResult } from '../api'
import { Alert } from '../components/Alert'
import { t } from '../i18n'
import { linkClick } from '../router'
import { pathOf, useApp } from '../state'

interface Row {
  file: File
  /** Path below the data folder of SmokePing, as the browser reports it. */
  path: string
  hostId: number
  state: 'waiting' | 'sending' | 'done' | 'failed'
  text: string
}

const day = (iso: string) => new Date(iso).toLocaleDateString()

/** One line about what an imported file added, such as "5 min: 288 new, 30 min: 48 new, from 6.12.2025 to 7.12.2025". */
export function resultText(r: RRDResult): string {
  const added = r.levels.filter((l) => l.added > 0)
  if (added.length === 0) {
    return r.levels.some((l) => l.found > 0)
      ? t('Nothing new: the measurements are in the database already or begin after Smokeping-ng started to measure this host.')
      : t('The file holds no measurements.')
  }
  const from = added.map((l) => l.from).sort()[0] ?? ''
  const to = added.map((l) => l.to).sort().reverse()[0] ?? ''
  const parts = added.map((l) => t('{span}: {count} new', { span: spanText(l.bucketSeconds), count: l.added }))
  return `${parts.join(', ')}. ${t('From {from} to {to}.', { from: day(from), to: day(to) })}`
}

/** "5 min", "2 h", "3.5 d": the width of one value of a level. */
export function spanText(seconds: number): string {
  if (seconds % 86400 === 0 || seconds >= 172800) return `${Math.round((seconds / 86400) * 10) / 10} d`
  if (seconds % 3600 === 0 || seconds >= 7200) return `${Math.round((seconds / 3600) * 10) / 10} h`
  return `${Math.round((seconds / 60) * 10) / 10} min`
}

/** Takes over the measurements SmokePing stored in its RRD files. */
export function ImportMeasurements() {
  const app = useApp()
  const hosts = useMemo(() => app.targets.filter((x) => x.kind === 'host'), [app.targets])
  const [rows, setRows] = useState<Row[]>([])
  const [error, setError] = useState<unknown>(null)
  const [busy, setBusy] = useState(false)
  const [skipped, setSkipped] = useState(0)
  const stop = useRef(false)

  const choose = async (e: Event) => {
    const input = e.currentTarget as HTMLInputElement
    const all = Array.from(input.files ?? [])
    input.value = ''
    const files = all.filter((f) => /\.rrd$/i.test(f.name))
    setSkipped(all.length - files.length)
    setError(null)
    setRows([])
    if (files.length === 0) {
      if (all.length > 0) setError(t('The selection holds no file with the ending .rrd. Choose the data folder of SmokePing, usually /var/lib/smokeping.'))
      return
    }
    const paths = files.map((f) => (f as File & { webkitRelativePath?: string }).webkitRelativePath || f.name)
    setBusy(true)
    try {
      const matches = await api.matchRRD(paths)
      setRows(files.map((file, i): Row => ({ file, path: paths[i] ?? file.name, hostId: matches[i]?.targetId ?? 0, state: 'waiting', text: '' })))
    } catch (err) {
      setError(err)
    } finally {
      setBusy(false)
    }
  }

  const update = (i: number, patch: Partial<Row>) => setRows((cur) => cur.map((r, j) => (j === i ? { ...r, ...patch } : r)))

  const run = async () => {
    stop.current = false
    setBusy(true)
    setError(null)
    for (let i = 0; i < rows.length; i++) {
      const row = rows[i]
      if (stop.current || !row) break
      if (row.hostId === 0 || row.state === 'done') continue
      update(i, { state: 'sending', text: '' })
      try {
        const r = await api.importRRD(row.hostId, row.path, row.file)
        update(i, { state: 'done', text: resultText(r) })
      } catch (err) {
        const text = err instanceof ApiError ? `${err.message} ${err.hint}`.trim() : err instanceof Error ? err.message : String(err)
        update(i, { state: 'failed', text })
      }
    }
    setBusy(false)
  }

  const ready = rows.filter((r) => r.hostId !== 0 && r.state !== 'done').length
  const done = rows.filter((r) => r.state === 'done').length
  const failed = rows.filter((r) => r.state === 'failed').length
  const unmatched = rows.filter((r) => r.hostId === 0).length

  return (
    <section class="page">
      <header class="page-head">
        <div>
          <nav class="crumbs" aria-label={t('Breadcrumb')}><ol><li><a href="/import" onClick={linkClick}>{t('Import hosts')}</a></li></ol></nav>
          <h1>{t('Import SmokePing measurements')}</h1>
          <p class="muted">{t('Take over the history of the graphs from the RRD files of SmokePing. The hosts must exist in Smokeping-ng already: import the hosts first, then their measurements.')}</p>
        </div>
      </header>

      <div class="import-form">
        <p class="muted small">{t('Copy the data folder of SmokePing (usually /var/lib/smokeping) to the computer you browse with and choose it here. The files are matched to the hosts by their folder and file names; you can correct every match.')}</p>
        <div class="import-options">
          <div class="import-file">
            <input
              id="rrd-folder"
              type="file"
              class="sr-only"
              multiple
              // The folder picker of the browser reports the path of every file below the chosen folder.
              {...({ webkitdirectory: '' } as Record<string, string>)}
              onChange={choose}
            />
            <label for="rrd-folder" class="button">{t('Choose the folder with the RRD files')}</label>
          </div>
          <div class="import-file">
            <input id="rrd-files" type="file" class="sr-only" multiple accept=".rrd" onChange={choose} />
            <label for="rrd-files" class="button">{t('Choose single files')}</label>
          </div>
        </div>
      </div>

      <Alert error={error} />

      {rows.length > 0 && (
        <div class="import-preview">
          <h2>{t('Files found: {count}', { count: rows.length })}</h2>
          <p class="muted">
            {t('{ready} ready to import, {unmatched} without a host. Choose a host for those, or leave them out.', { ready, unmatched })}
            {skipped > 0 && ` ${t('Files of other kinds that were skipped: {count}.', { count: skipped })}`}
          </p>
          <div class="table-scroll import-table">
            <table class="data">
              <caption class="sr-only">{t('RRD files and the hosts they belong to')}</caption>
              <thead>
                <tr><th scope="col">{t('File')}</th><th scope="col">{t('Host')}</th><th scope="col">{t('Result')}</th></tr>
              </thead>
              <tbody>
                {rows.map((r, i) => (
                  <tr key={r.path + i} class={r.hostId === 0 ? 'is-off' : ''}>
                    <td>{r.path}</td>
                    <td>
                      <select
                        aria-label={t('Host for {file}', { file: r.path })}
                        disabled={busy || r.state === 'done'}
                        onChange={(e) => update(i, { hostId: Number((e.currentTarget as HTMLSelectElement).value), state: 'waiting', text: '' })}
                      >
                        <option value={0} selected={r.hostId === 0}>{t('Leave out')}</option>
                        {hosts.map((h) => <option key={h.id} value={h.id} selected={h.id === r.hostId}>{pathOf(app.targets, h.id)}</option>)}
                      </select>
                    </td>
                    <td class={r.state === 'failed' ? 'import-failed' : ''}>
                      {r.state === 'sending' ? t('Importing…') : r.state === 'waiting' ? (r.hostId === 0 ? t('Left out') : t('Waiting')) : r.text}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <div class="actions">
            <button type="button" class="primary" disabled={busy || ready === 0} onClick={run}>
              {t('Import measurements ({count})', { count: ready })}
            </button>
            {busy && rows.some((r) => r.state === 'sending') && (
              <button type="button" onClick={() => { stop.current = true }}>{t('Stop after this file')}</button>
            )}
          </div>
          {(done > 0 || failed > 0) && (
            <p class="muted" role="status">{t('Imported: {done}, failed: {failed}. Importing a file again changes nothing.', { done, failed })}</p>
          )}
        </div>
      )}
    </section>
  )
}
