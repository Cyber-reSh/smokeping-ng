import { useState } from 'preact/hooks'
import type { IssuedToken } from '../api'
import { DOCS_URL } from '../defaults'
import { t } from '../i18n'
import { Button } from '../ui/Button'
import { Segmented } from '../ui/Controls'
import { toast } from '../ui/Feedback'
import { Icon } from './Icon'

/** A text to copy with its button; without a clipboard the text is selected for Ctrl C. */
export function CopyBlock({ text, label }: { text: string; label: string }) {
  const [note, setNote] = useState('')
  const copy = async (e: Event) => {
    try {
      await navigator.clipboard.writeText(text)
      setNote(t('Copied.'))
    } catch {
      const code = (e.currentTarget as HTMLElement).parentElement?.querySelector('code')
      if (code) window.getSelection()?.selectAllChildren(code)
      toast(t('The browser did not allow copying.'), { detail: t('The text is selected: press Ctrl C to copy it.') })
    }
  }
  return (
    <div class="space-y-1.5">
      {/* Wrapped, so the whole command can be read before it is run; the copy keeps the lines as they are. */}
      <div class="flex flex-col items-start gap-2">
        <pre class="w-full min-w-0 whitespace-pre-wrap break-all rounded-md border bg-muted px-3 py-2 font-mono text-xs leading-relaxed"><code>{text}</code></pre>
        <Button size="sm" onClick={copy}><Icon name="copy" />{label}</Button>
      </div>
      {note && <p class="text-xs text-ok" role="status">{note}</p>}
    </div>
  )
}

type System = 'linux' | 'darwin' | 'windows' | 'docker' | 'opnsense'

const SYSTEMS: Array<{ id: System; label: string }> = [
  { id: 'linux', label: 'Linux' },
  { id: 'darwin', label: 'macOS' },
  { id: 'windows', label: 'Windows' },
  { id: 'docker', label: 'Docker' },
  { id: 'opnsense', label: 'OPNsense' },
]

/** The processors offered per system, under the names people know their machine by; the first one is preset. */
const PROCESSORS: Record<string, Array<{ id: string; label: string }>> = {
  linux: [{ id: 'amd64', label: 'Intel or AMD' }, { id: 'arm64', label: 'ARM (Raspberry Pi)' }],
  darwin: [{ id: 'arm64', label: 'Apple chip' }, { id: 'amd64', label: 'Intel' }],
  windows: [{ id: 'amd64', label: 'Intel or AMD' }, { id: 'arm64', label: 'ARM' }],
}

const note = 'text-[13px] text-muted-foreground'

/** The commands that set up an agent with the token just issued, for the system of the other machine. */
export function SatelliteInstall({ issued, onDone }: { issued: IssuedToken; onDone: () => void }) {
  const [system, setSystem] = useState<System>('linux')
  const [processor, setProcessor] = useState<Record<string, string>>({})
  const setup = issued.setup
  const name = issued.path.name
  const processors = PROCESSORS[system]
  const arch = processor[system] ?? processors?.[0]?.id
  const download = setup.downloads?.find((d) => d.os === system && d.arch === arch)
  return (
    <section class="space-y-3 rounded-lg border border-brand/40 p-4 ring-4 ring-brand/10" aria-label={t('Set up the satellite {name}', { name })}>
      <p class={note}>{t('These commands hold the token of the satellite. It is shown only now; the server keeps only a fingerprint of it.')}</p>
      <div class="max-w-full overflow-x-auto">
        <Segmented label={t('System of the other machine')} options={SYSTEMS} value={system} onChange={(id) => setSystem(id as System)} />
      </div>
      {processors && download && (
        <Segmented label={t('Processor')} options={processors.map((p) => ({ id: p.id, label: t(p.label) }))} value={arch ?? null} onChange={(id) => setProcessor({ ...processor, [system]: id })} />
      )}
      {processors && (
        <div class="space-y-1.5">
          <p class={note}>
            {system === 'windows'
              ? t('Run this on the other machine, in PowerShell started as administrator. It downloads the program and installs it as a service.')
              : t('Run this on the other machine, in a terminal. It downloads the program and installs it as a service.')}
          </p>
          {download
            ? <CopyBlock text={download.command} label={t('Copy the commands')} />
            : <><p class={note}>{t('This server runs a development build, so there is no file to download. Copy the program file spng to the machine, then run:')}</p><CopyBlock text={setup.install} label={t('Copy the install command')} /></>}
        </div>
      )}
      {system === 'docker' && (
        <div class="space-y-1.5">
          <p class={note}>{t('Run this on a machine with Docker. The satellite runs as a container named spng-satellite.')}</p>
          <CopyBlock text={setup.docker} label={t('Copy the container command')} />
        </div>
      )}
      {system === 'opnsense' && (
        <div class="space-y-1.5">
          <p class={note}>
            {t('Install the plugin os-spng-agent on the firewall, then enter the server address and the token on its page.')}{' '}
            <a class="underline" href={`${DOCS_URL}opnsense.md`} target="_blank" rel="noopener">{t('Guide for OPNsense')}</a>
          </p>
          <CopyBlock text={setup.server} label={t('Copy the server address')} />
        </div>
      )}
      <details class={note}>
        <summary class="cursor-pointer">{t('Only the token')}</summary>
        <div class="mt-2"><CopyBlock text={issued.token} label={t('Copy the token')} /></div>
      </details>
      <div class="flex justify-end"><Button size="sm" onClick={onDone}>{t('Done, hide the commands')}</Button></div>
    </section>
  )
}
