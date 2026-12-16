import { useMemo, useRef, useState } from 'preact/hooks'
import { api, ApiError, type RRDResult } from '../api'
import { Alert } from '../components/Alert'
import { t } from '../i18n'
import { linkClick } from '../router'
import { pathOf, useApp } from '../state'
import { Icon } from '../components/Icon'
import { Button, buttonClass, cn } from '../ui/Button'
import { inputClass } from '../ui/Feedback'
import { Page, PageHeader } from '../ui/Page'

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

  const th = 'px-4 py-2 text-left font-medium'
  const pickButton = buttonClass('outline', 'md', 'cursor-pointer peer-focus-visible:ring-2 peer-focus-visible:ring-ring')
  return (
    <Page>
      <PageHeader title={t('Import SmokePing measurements')}
        crumbs={<nav aria-label={t('Breadcrumb')}><ol class="flex items-center gap-1 text-xs text-muted-foreground"><li><a class="hover:text-foreground" href="/import" onClick={linkClick}>{t('Import hosts')}</a></li></ol></nav>}
        description={t('Take over the history of the graphs from the RRD files of SmokePing. The hosts must exist in Smokeping-ng already: import the hosts first, then their measurements.')} />
      <div class="max-w-5xl space-y-6">
        <div class="space-y-4 rounded-xl border border-dashed bg-card p-6 text-center">
          <Icon name="folder" class="mx-auto size-8 text-muted-foreground" />
          <p class="mx-auto max-w-prose text-muted-foreground">{t('Copy the data folder of SmokePing (usually /var/lib/smokeping) to the computer you browse with and choose it here. The files are matched to the hosts by their folder and file names; you can correct every match.')}</p>
          <div class="flex flex-wrap justify-center gap-2">
            <span>
              <input
                id="rrd-folder"
                type="file"
                class="peer sr-only"
                multiple
                // The folder picker of the browser reports the path of every file below the chosen folder.
                {...({ webkitdirectory: '' } as Record<string, string>)}
                onChange={choose}
              />
              <label for="rrd-folder" class={cn(pickButton, 'border-primary bg-primary text-primary-foreground hover:bg-primary/90')}>{t('Choose the folder with the RRD files')}</label>
            </span>
            <span>
              <input id="rrd-files" type="file" class="peer sr-only" multiple accept=".rrd" onChange={choose} />
              <label for="rrd-files" class={pickButton}>{t('Choose single files')}</label>
            </span>
          </div>
        </div>

        <Alert error={error} />

        {rows.length > 0 && (
          <section class="space-y-4 rounded-xl border bg-card p-5 shadow-xs" aria-labelledby="rrd-found">
            <div class="space-y-1">
              <h2 id="rrd-found" class="font-semibold">{t('Files found: {count}', { count: rows.length })}</h2>
              <p class="text-muted-foreground">
                {t('{ready} ready to import, {unmatched} without a host. Choose a host for those, or leave them out.', { ready, unmatched })}
                {skipped > 0 && ` ${t('Files of other kinds that were skipped: {count}.', { count: skipped })}`}
              </p>
            </div>
            <div class="relative max-h-[60vh] overflow-auto rounded-lg border">
              <table class="w-full text-[13px]">
                <caption class="sr-only">{t('RRD files and the hosts they belong to')}</caption>
                <thead class="sticky top-0 bg-muted text-xs text-muted-foreground">
                  <tr><th scope="col" class={th}>{t('File')}</th><th scope="col" class={th}>{t('Host')}</th><th scope="col" class={th}>{t('Result')}</th></tr>
                </thead>
                <tbody>
                  {rows.map((r, i) => (
                    <tr key={r.path + i} class={cn('border-t align-middle', r.hostId === 0 && 'text-muted-foreground')}>
                      <td class="px-4 py-2 font-mono text-xs">{r.path}</td>
                      <td class="px-4 py-1.5">
                        <select
                          class={cn(inputClass, 'h-8 min-w-48')}
                          aria-label={t('Host for {file}', { file: r.path })}
                          disabled={busy || r.state === 'done'}
                          onChange={(e) => update(i, { hostId: Number((e.currentTarget as HTMLSelectElement).value), state: 'waiting', text: '' })}
                        >
                          <option value={0} selected={r.hostId === 0}>{t('Leave out')}</option>
                          {hosts.map((h) => <option key={h.id} value={h.id} selected={h.id === r.hostId}>{pathOf(app.targets, h.id)}</option>)}
                        </select>
                      </td>
                      <td class={cn('px-4 py-2', r.state === 'failed' && 'text-bad', r.state === 'done' && 'text-ok')}>
                        {r.state === 'sending' ? t('Importing…') : r.state === 'waiting' ? (r.hostId === 0 ? t('Left out') : t('Waiting')) : r.text}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            <div class="flex flex-wrap items-center justify-end gap-2 border-t pt-4">
              {(done > 0 || failed > 0) && (
                <p class="mr-auto text-[13px] text-muted-foreground" role="status">{t('Imported: {done}, failed: {failed}. Importing a file again changes nothing.', { done, failed })}</p>
              )}
              {busy && rows.some((r) => r.state === 'sending') && (
                <Button onClick={() => { stop.current = true }}>{t('Stop after this file')}</Button>
              )}
              <Button variant="default" disabled={busy || ready === 0} onClick={() => void run()}>
                {t('Import measurements ({count})', { count: ready })}
              </Button>
            </div>
          </section>
        )}
      </div>
    </Page>
  )
}
