import { useEffect, useMemo, useRef, useState } from 'preact/hooks'
import { api, type ImportEntry, type ImportPreview, type ImportResult } from '../api'
import { Alert } from '../components/Alert'
import { t } from '../i18n'
import { linkClick, useSearch } from '../router'
import { pathOf, useApp } from '../state'
import { Icon } from '../components/Icon'
import { Button, buttonClass, cn } from '../ui/Button'
import { Badge, type Tone } from '../ui/Controls'
import { inputClass } from '../ui/Feedback'
import { Page, PageHeader } from '../ui/Page'

const FORMATS: Array<{ id: string; label: string }> = [
  { id: 'auto', label: 'Detect automatically' },
  { id: 'list', label: 'List of hosts' },
  { id: 'smokeping', label: 'SmokePing configuration' },
]

const STATUS_TONE: Record<ImportEntry['status'], Tone> = { new: 'ok', name_taken: 'bad', address_known: 'warn' }

const STATUS_TEXT: Record<ImportEntry['status'], string> = {
  new: 'New',
  name_taken: 'Name already in use, left out',
  address_known: 'Address already monitored',
}

/** Paste or load a list of hosts, check it and create the folders and hosts. */
export function Import() {
  const app = useApp()
  const search = useSearch()
  const folders = useMemo(() => app.targets.filter((x) => x.kind === 'folder'), [app.targets])
  const wanted = Number(new URLSearchParams(search).get('folder'))
  const [text, setText] = useState('')
  const [format, setFormat] = useState('auto')
  const [parentId, setParentId] = useState(0)
  const [preview, setPreview] = useState<ImportPreview | null>(null)
  const [chosen, setChosen] = useState<boolean[]>([])
  const [result, setResult] = useState<ImportResult | null>(null)
  const [error, setError] = useState<unknown>(null)
  const [busy, setBusy] = useState(false)
  const file = useRef<HTMLInputElement>(null)
  const [dragging, setDragging] = useState(false)

  // A link from a folder page preselects that folder as soon as the folders are known.
  useEffect(() => {
    if (wanted && folders.some((f) => f.id === wanted)) setParentId(wanted)
  }, [wanted, folders.length])

  const edited = () => { setPreview(null); setResult(null); setError(null) }

  const readFile = async (f: File) => {
    try {
      setText(await f.text())
      edited()
    } catch {
      setError(t('The file {name} could not be read. Choose a text file or paste its content.', { name: f.name }))
    }
  }
  const loadFile = async (e: Event) => {
    const f = (e.currentTarget as HTMLInputElement).files?.[0]
    if (f) await readFile(f)
    if (file.current) file.current.value = ''
  }
  const drop = (e: DragEvent) => {
    e.preventDefault()
    setDragging(false)
    const f = e.dataTransfer?.files?.[0]
    if (f) void readFile(f)
  }

  const check = async (e: Event) => {
    e.preventDefault()
    setBusy(true)
    setError(null)
    setResult(null)
    try {
      const p = await api.importPreview(text, format, parentId)
      setPreview(p)
      setChosen(p.entries.map((x) => x.status === 'new'))
    } catch (err) {
      setPreview(null)
      setError(err)
    } finally {
      setBusy(false)
    }
  }

  const picked = preview ? preview.entries.filter((_, i) => chosen[i]) : []
  const run = async () => {
    if (!preview) return
    setBusy(true)
    setError(null)
    try {
      const r = await api.runImport(parentId, picked.map(({ path, name, address }) => ({ path, name, address })))
      setResult(r)
      setPreview(null)
      await app.reload()
    } catch (err) {
      setError(err)
    } finally {
      setBusy(false)
    }
  }

  const setAll = (value: (e: ImportEntry) => boolean) => setChosen((preview?.entries ?? []).map(value))
  const errors = preview?.issues.filter((i) => i.level === 'error') ?? []
  const warnings = preview?.issues.filter((i) => i.level === 'warning') ?? []

  const step = 'grid size-6 shrink-0 place-items-center rounded-full bg-primary text-xs font-semibold text-primary-foreground'
  const field = 'grid content-start gap-1.5 text-sm font-medium'
  const issueList = (title: string, list: typeof errors, tone: 'bad' | 'warn') => (
    <details class={cn('rounded-lg border', tone === 'bad' ? 'border-bad/30 bg-bad-soft' : 'border-warn/30 bg-warn-soft')} open>
      <summary class={cn('cursor-pointer px-3 py-2 text-[13px] font-medium', tone === 'bad' ? 'text-bad' : 'text-warn')}>{title}</summary>
      <ul class="space-y-0.5 border-t border-current/10 px-3 py-2 text-[13px]">{list.map((w, i) => <li key={i}><span class="text-muted-foreground">{t('Line {n}', { n: w.line })}:</span> {w.text}</li>)}</ul>
    </details>
  )
  const th = 'px-4 py-2 text-left font-medium'

  return (
    <Page>
      <PageHeader title={t('Import hosts')}
        description={t('Add many hosts at once: paste a list, load a file, or paste the Targets section of a SmokePing configuration.')}
        actions={<a class="inline-flex items-start gap-1.5 text-[13px] font-medium text-brand hover:underline" href="/import/measurements" onClick={linkClick}><Icon name="import" class="mt-0.5 size-4 shrink-0" />{t('Import the old measurements of SmokePing (RRD files)')}</a>} />
      <div class="max-w-5xl space-y-6">
        <form class="space-y-4 rounded-xl border bg-card p-5 shadow-xs" onSubmit={check} aria-labelledby="import-step-1">
          <h2 id="import-step-1" class="flex items-center gap-2.5 font-semibold"><span class={step}>1</span>{t('Paste or load the list')}</h2>
          <div class={field}>
            <label for="import-text">{t('Hosts')}</label>
            <div class={cn('relative rounded-lg', dragging && 'ring-2 ring-brand ring-offset-2 ring-offset-card')}
              onDragOver={(e) => { e.preventDefault(); setDragging(true) }} onDragLeave={() => setDragging(false)} onDrop={drop}>
              <textarea
                id="import-text"
                class={cn(inputClass, 'h-auto min-h-56 py-2.5 font-mono text-xs leading-relaxed')}
                rows={10}
                spellcheck={false}
                value={text}
                aria-describedby="import-text-help"
                placeholder={t('One host per line, for example:\n192.0.2.10\napi.example.com\nOffice;Gateway;10.1.0.1')}
                onInput={(e) => { setText((e.currentTarget as HTMLTextAreaElement).value); edited() }}
              />
              {dragging && <p class="pointer-events-none absolute inset-0 grid place-items-center rounded-lg bg-brand-soft/90 text-sm font-medium text-brand">{t('Drop the file to load it')}</p>}
            </div>
            <p id="import-text-help" class="text-xs font-normal text-muted-foreground">{t('A line holds a host, or a name and a host, or a folder, a name and a host, separated by semicolon, comma or tab. Levels of a folder are separated by a slash. Lines starting with # are skipped.')} {t('You can also drop a text file onto the field.')}</p>
          </div>
          <div class="grid gap-4 sm:grid-cols-[1fr_1fr_auto] sm:items-end">
            <label class={field}>{t('Format')}
              <select class={inputClass} value={format} onChange={(e) => { setFormat((e.currentTarget as HTMLSelectElement).value); edited() }}>
                {FORMATS.map((f) => <option key={f.id} value={f.id}>{t(f.label)}</option>)}
              </select>
            </label>
            <label class={field}>{t('Import into')}
              <select class={inputClass} value={parentId} onChange={(e) => { setParentId(Number((e.currentTarget as HTMLSelectElement).value)); edited() }}>
                <option value={0}>{t('Top level')}</option>
                {folders.map((f) => <option key={f.id} value={f.id}>{pathOf(app.targets, f.id)}</option>)}
              </select>
            </label>
            <div>
              <input ref={file} id="import-file" type="file" accept=".txt,.csv,.conf,text/*" onChange={loadFile} class="peer sr-only" />
              <label for="import-file" class={buttonClass('outline', 'md', 'cursor-pointer peer-focus-visible:ring-2 peer-focus-visible:ring-ring')}><Icon name="download" />{t('Load from file')}</label>
            </div>
          </div>
          <div class="flex justify-end border-t pt-4">
            <Button type="submit" variant="default" disabled={busy || text.trim() === ''}>{t('Check the list')}</Button>
          </div>
        </form>

        <Alert error={error} />

        {preview && (
          <section class="space-y-4 rounded-xl border bg-card p-5 shadow-xs" aria-labelledby="import-step-2">
            <div class="space-y-1">
              <h2 id="import-step-2" class="flex items-center gap-2.5 font-semibold"><span class={step}>2</span>{t('Hosts found: {count}', { count: preview.entries.length })}</h2>
              <p class="pl-8 text-muted-foreground">
                {t('{n} new, {taken} with a name that is already in use, {known} with an address that is already monitored.', {
                  n: preview.counts.new, taken: preview.counts.name_taken, known: preview.counts.address_known,
                })}
              </p>
            </div>
            {preview.notes.map((n) => <Alert key={n} kind="info" error={n} />)}
            {warnings.length > 0 && issueList(t('Remarks about single lines: {count}', { count: warnings.length }), warnings, 'warn')}
            {errors.length > 0 && issueList(t('Lines that cannot be imported: {count}', { count: errors.length }), errors, 'bad')}
            {preview.entries.length > 0 && (
              <>
                <div class="flex flex-wrap items-center gap-1">
                  <span class="mr-1 text-xs text-muted-foreground">{t('Select')}</span>
                  <Button size="sm" variant="ghost" onClick={() => setAll((e) => e.status === 'new')}>{t('Select the new hosts')}</Button>
                  <Button size="sm" variant="ghost" onClick={() => setAll((e) => e.status !== 'name_taken')}>{t('Select all that can be created')}</Button>
                  <Button size="sm" variant="ghost" onClick={() => setAll(() => false)}>{t('Select none')}</Button>
                </div>
                <div class="relative max-h-[60vh] overflow-auto rounded-lg border">
                  <table class="w-full text-[13px]">
                    <caption class="sr-only">{t('Hosts found in the list')}</caption>
                    <thead class="sticky top-0 bg-muted text-xs text-muted-foreground">
                      <tr><th scope="col" class="w-10 px-4 py-2"><span class="sr-only">{t('Import')}</span></th><th scope="col" class={th}>{t('Folder')}</th><th scope="col" class={th}>{t('Name')}</th><th scope="col" class={th}>{t('Address')}</th><th scope="col" class={th}>{t('Status')}</th></tr>
                    </thead>
                    <tbody>
                      {preview.entries.map((e, i) => (
                        <tr key={i} class={cn('border-t', !chosen[i] && 'text-muted-foreground')}>
                          <td class="px-4 py-2">
                            <input
                              type="checkbox"
                              class="size-4 accent-[var(--brand)]"
                              checked={!!chosen[i]}
                              disabled={e.status === 'name_taken'}
                              aria-label={t('Import {name}', { name: e.name })}
                              onChange={() => setChosen(chosen.map((c, j) => (j === i ? !c : c)))}
                            />
                          </td>
                          <td class="px-4 py-2">{e.path.join(' / ') || '–'}</td>
                          <td class="px-4 py-2 font-medium">{e.name}</td>
                          <td class="px-4 py-2 font-mono text-xs">{e.address}</td>
                          <td class="px-4 py-2"><Badge tone={STATUS_TONE[e.status]}>{t(STATUS_TEXT[e.status])}{e.knownAs ? `: ${e.knownAs}` : ''}</Badge></td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
                <div class="flex justify-end border-t pt-4">
                  <Button variant="default" disabled={busy || picked.length === 0} onClick={() => void run()}>
                    {t('Import selected hosts ({count})', { count: picked.length })}
                  </Button>
                </div>
              </>
            )}
          </section>
        )}

        {result && (
          <section class="space-y-3 rounded-xl border border-ok/30 bg-ok-soft p-5" role="status">
            <h2 class="flex items-center gap-2 font-semibold"><Icon name="check" class="text-ok" />{result.createdHosts > 0 ? t('Hosts imported: {hosts}', { hosts: result.createdHosts }) : t('No host was imported')}</h2>
            <p class="text-muted-foreground">
              {t('New folders created: {folders}. Measuring starts with the next round.', { folders: result.createdFolders })}
            </p>
            {result.failed.length > 0 && (
              <Alert kind="warning" error={t('Hosts that could not be created ({count}):', { count: result.failed.length }) + ' ' + result.failed.map((f) => `${f.name}: ${f.message}`).join(' · ')} />
            )}
            <div class="flex flex-wrap gap-2">
              <a class={buttonClass('default')} href="/" onClick={linkClick}>{t('Back to the overview')}</a>
              <a class={buttonClass('outline')} href="/compare" onClick={linkClick}>{t('Compare hosts')}</a>
            </div>
          </section>
        )}
      </div>
    </Page>
  )
}
