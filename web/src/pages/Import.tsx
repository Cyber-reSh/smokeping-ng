import { useEffect, useMemo, useRef, useState } from 'preact/hooks'
import { api, type ImportEntry, type ImportPreview, type ImportResult } from '../api'
import { Alert } from '../components/Alert'
import { t } from '../i18n'
import { linkClick, useSearch } from '../router'
import { pathOf, useApp } from '../state'

const FORMATS: Array<{ id: string; label: string }> = [
  { id: 'auto', label: 'Detect automatically' },
  { id: 'list', label: 'List of hosts' },
  { id: 'smokeping', label: 'SmokePing configuration' },
]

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

  // A link from a folder page preselects that folder as soon as the folders are known.
  useEffect(() => {
    if (wanted && folders.some((f) => f.id === wanted)) setParentId(wanted)
  }, [wanted, folders.length])

  const edited = () => { setPreview(null); setResult(null); setError(null) }

  const loadFile = async (e: Event) => {
    const f = (e.currentTarget as HTMLInputElement).files?.[0]
    if (!f) return
    try {
      setText(await f.text())
      edited()
    } catch {
      setError(t('The file {name} could not be read. Choose a text file or paste its content.', { name: f.name }))
    }
    if (file.current) file.current.value = ''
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

  return (
    <section class="page">
      <header class="page-head">
        <div>
          <p class="crumb">{t('Endpoints')}</p>
          <h1>{t('Import hosts')}</h1>
          <p class="muted">{t('Add many hosts at once: paste a list, load a file, or paste the Targets section of a SmokePing configuration.')}</p>
          <p class="small"><a href="/import/measurements" onClick={linkClick}>{t('Import the old measurements of SmokePing (RRD files)')}</a></p>
        </div>
      </header>

      <form class="import-form" onSubmit={check}>
        <label for="import-text">{t('Hosts')}</label>
        <textarea
          id="import-text"
          class="import-text"
          rows={10}
          spellcheck={false}
          value={text}
          placeholder={t('One host per line, for example:\n192.0.2.10\napi.example.de\nBerlin office;Gateway;10.1.0.1')}
          onInput={(e) => { setText((e.currentTarget as HTMLTextAreaElement).value); edited() }}
        />
        <p class="muted small">{t('A line holds a host, or a name and a host, or a folder, a name and a host, separated by semicolon, comma or tab. Levels of a folder are separated by a slash. Lines starting with # are skipped.')}</p>
        <div class="import-options">
          <label>{t('Format')}
            <select value={format} onChange={(e) => { setFormat((e.currentTarget as HTMLSelectElement).value); edited() }}>
              {FORMATS.map((f) => <option key={f.id} value={f.id}>{t(f.label)}</option>)}
            </select>
          </label>
          <label>{t('Import into')}
            <select value={parentId} onChange={(e) => { setParentId(Number((e.currentTarget as HTMLSelectElement).value)); edited() }}>
              <option value={0}>{t('Top level')}</option>
              {folders.map((f) => <option key={f.id} value={f.id}>{pathOf(app.targets, f.id)}</option>)}
            </select>
          </label>
          <div class="import-file">
            <input ref={file} id="import-file" type="file" accept=".txt,.csv,.conf,text/*" onChange={loadFile} class="sr-only" />
            <label for="import-file" class="button">{t('Load from file')}</label>
          </div>
        </div>
        <div class="actions">
          <button type="submit" class="primary" disabled={busy || text.trim() === ''}>{t('Check the list')}</button>
        </div>
      </form>

      <Alert error={error} />

      {preview && (
        <div class="import-preview">
          <h2>{t('Hosts found: {count}', { count: preview.entries.length })}</h2>
          <p class="muted">
            {t('{n} new, {taken} with a name that is already in use, {known} with an address that is already monitored.', {
              n: preview.counts.new, taken: preview.counts.name_taken, known: preview.counts.address_known,
            })}
          </p>
          {preview.notes.map((n) => <Alert key={n} kind="info" error={n} />)}
          {warnings.length > 0 && (
            <details class="import-issues" open>
              <summary>{t('Remarks about single lines: {count}', { count: warnings.length })}</summary>
              <ul>{warnings.map((w, i) => <li key={i}><span class="muted">{t('Line {n}', { n: w.line })}:</span> {w.text}</li>)}</ul>
            </details>
          )}
          {errors.length > 0 && (
            <details class="import-issues" open>
              <summary>{t('Lines that cannot be imported: {count}', { count: errors.length })}</summary>
              <ul>{errors.map((w, i) => <li key={i}><span class="muted">{t('Line {n}', { n: w.line })}:</span> {w.text}</li>)}</ul>
            </details>
          )}
          {preview.entries.length > 0 && (
            <>
              <p class="import-select">
                <button type="button" class="link" onClick={() => setAll((e) => e.status === 'new')}>{t('Select the new hosts')}</button>
                {' · '}
                <button type="button" class="link" onClick={() => setAll((e) => e.status !== 'name_taken')}>{t('Select all that can be created')}</button>
                {' · '}
                <button type="button" class="link" onClick={() => setAll(() => false)}>{t('Select none')}</button>
              </p>
              <div class="table-scroll import-table">
                <table class="data">
                  <caption class="sr-only">{t('Hosts found in the list')}</caption>
                  <thead>
                    <tr><th scope="col"><span class="sr-only">{t('Import')}</span></th><th scope="col">{t('Folder')}</th><th scope="col">{t('Name')}</th><th scope="col">{t('Address')}</th><th scope="col">{t('Status')}</th></tr>
                  </thead>
                  <tbody>
                    {preview.entries.map((e, i) => (
                      <tr key={i} class={chosen[i] ? '' : 'is-off'}>
                        <td>
                          <input
                            type="checkbox"
                            checked={!!chosen[i]}
                            disabled={e.status === 'name_taken'}
                            aria-label={t('Import {name}', { name: e.name })}
                            onChange={() => setChosen(chosen.map((c, j) => (j === i ? !c : c)))}
                          />
                        </td>
                        <td>{e.path.join(' / ') || '–'}</td>
                        <td>{e.name}</td>
                        <td>{e.address}</td>
                        <td>{t(STATUS_TEXT[e.status])}{e.knownAs ? `: ${e.knownAs}` : ''}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
              <div class="actions">
                <button type="button" class="primary" disabled={busy || picked.length === 0} onClick={run}>
                  {t('Import selected hosts ({count})', { count: picked.length })}
                </button>
              </div>
            </>
          )}
        </div>
      )}

      {result && (
        <div class="import-result" role="status">
          <h2>{result.createdHosts > 0 ? t('Hosts imported: {hosts}', { hosts: result.createdHosts }) : t('No host was imported')}</h2>
          <p class="muted">
            {t('New folders created: {folders}. Measuring starts with the next round.', { folders: result.createdFolders })}
          </p>
          {result.failed.length > 0 && (
            <Alert kind="warning" error={t('Hosts that could not be created ({count}):', { count: result.failed.length }) + ' ' + result.failed.map((f) => `${f.name}: ${f.message}`).join(' · ')} />
          )}
          <div class="actions">
            <a class="button" href="/compare" onClick={linkClick}>{t('Compare hosts')}</a>
            <a class="button" href="/" onClick={linkClick}>{t('Back to the overview')}</a>
          </div>
        </div>
      )}
    </section>
  )
}
