import { useState } from 'preact/hooks'
import { api, type IssuedToken, type Path, type PathGroup } from '../api'
import { t, tn } from '../i18n'
import { Button, cn } from '../ui/Button'
import { Badge, Switch, type Tone } from '../ui/Controls'
import { confirmAction } from '../ui/Feedback'
import { Menu } from '../ui/Menu'
import { SatelliteInstall } from './SatelliteInstall'
import { SatelliteTargets } from './SatelliteTargets'
import { Alert } from './Alert'
import { Icon } from './Icon'

/** The state of an agent in one word. */
function state(path: Path): { tone: Tone; text: string } {
  if (!path.hasToken) return { tone: 'warn', text: t('No token') }
  if (!path.lastSeen) return { tone: 'none', text: t('Not connected yet') }
  if (path.offline) return { tone: 'bad', text: t('Offline') }
  if (path.agentProblem) return { tone: 'warn', text: t('Has a problem') }
  return { tone: 'ok', text: t('Connected') }
}

/** One step of the setup: its number or a tick, the title and what to do. */
function Step({ n, done, title, children }: { n: number; done: boolean; title: string; children?: preact.ComponentChildren }) {
  return (
    <li class="flex gap-3" aria-label={done ? t('Step {n}, done: {title}', { n, title }) : t('Step {n}, open: {title}', { n, title })}>
      <span class={cn('grid size-6 shrink-0 place-items-center rounded-full border text-xs font-semibold', done ? 'border-ok/25 bg-ok-soft text-ok' : 'text-muted-foreground')} aria-hidden="true">
        {done ? <Icon name="check" /> : n}
      </span>
      <div class="min-w-0 flex-1 space-y-2 pb-1">
        <h4 class={cn('text-sm font-medium leading-6', done && 'text-muted-foreground')}>{title}</h4>
        {children}
      </div>
    </li>
  )
}

const note = 'text-[13px] text-muted-foreground'

/** One agent: its state, and until it measures something the three steps that get it there. */
export function SatelliteCard({ path, groups, issued, onIssued, onChanged, onEdit, onDelete }: {
  path: Path
  groups: PathGroup[]
  /** The token just issued for this agent, with the setup commands; null once hidden. */
  issued: IssuedToken | null
  onIssued: (issued: IssuedToken | null) => void
  onChanged: () => Promise<void>
  onEdit: () => void
  onDelete: () => void
}) {
  const [choosing, setChoosing] = useState(false)
  const [error, setError] = useState<unknown>(null)
  const act = async (work: () => Promise<unknown>) => {
    setError(null)
    try { await work(); await onChanged() } catch (e) { setError(e) }
  }
  const issue = async () => {
    if (path.hasToken && !(await confirmAction({
      title: t('Issue a new token for "{name}"?', { name: path.name }),
      body: t('The current token stops working, and the satellite needs the new one.'),
      action: t('Issue a new token'),
    }))) return
    void act(async () => onIssued(await api.issueToken(path.id)))
  }
  const revoke = async () => {
    const ok = await confirmAction({
      title: t('Revoke the token of "{name}"?', { name: path.name }),
      body: t('Its satellite stops measuring until it gets a new token.'),
      action: t('Revoke token'),
      danger: true,
    })
    if (ok) void act(() => api.revokeToken(path.id))
  }

  const connected = Boolean(path.hasToken && path.lastSeen)
  const measures = path.usage > 0
  const ready = connected && measures && !issued
  const badge = state(path)
  const choose = <Button size="sm" variant={connected && !measures ? 'default' : 'outline'} onClick={() => setChoosing(true)}>{t('Choose hosts and folders')}</Button>
  return (
    <li class="space-y-4 rounded-xl border bg-card p-4 shadow-xs" aria-label={path.name}>
      <div class="flex flex-wrap items-center gap-x-3 gap-y-2">
        <span class="grid size-9 shrink-0 place-items-center rounded-lg border bg-muted text-muted-foreground"><Icon name="monitor" /></span>
        <h3 class="min-w-0 truncate font-semibold">{path.name}</h3>
        <Badge tone={badge.tone}>{badge.text}</Badge>
        <div class="ml-auto flex items-center gap-2">
          <Button size="sm" onClick={onEdit}>{t('Rename')}</Button>
          <Menu label={t('More actions for {name}', { name: path.name })} items={[
            { label: t('Issue a new token'), onSelect: () => void issue() },
            ...(path.hasToken ? [{ label: t('Revoke token'), onSelect: () => void revoke() }] : []),
            { label: t('Delete'), onSelect: onDelete, danger: true },
          ]} />
        </div>
      </div>

      {path.lastSeen && (
        <p class="text-xs text-muted-foreground">
          {t('Last contact {date}', { date: new Date(path.lastSeen).toLocaleString() })}
          {path.agentVersion && <> · {t('Version {version}', { version: path.agentVersion })}</>}
          {' · '}{tn(path.usage, 'Measures {n} check', 'Measures {n} checks', { n: path.usage })}
        </p>
      )}
      {path.hasToken && path.offline && <p class="text-[13px] text-bad">{t('Nothing heard from it for a while. Check that the machine is on and can reach this server: run spng satellite check there.')}</p>}
      {path.agentProblem && <p class="text-[13px] text-warn">{path.agentProblem}</p>}
      {!path.hasToken && <p class="text-[13px] text-warn">{t('No token: no satellite can measure this place.')} {t('Issue a new token to set it up again.')}</p>}

      {!ready && (
        <ol class="space-y-3" aria-label={t('Setting up {name}', { name: path.name })}>
          <Step n={1} done={connected} title={t('Install the satellite on the other machine')}>
            {issued && <SatelliteInstall issued={issued} onDone={() => onIssued(null)} />}
            {!issued && !connected && (
              <>
                <p class={note}>{t('The setup commands hold the token and were shown once. A new token shows them again.')}</p>
                <Button size="sm" onClick={() => void issue()}>{t('Show setup commands')}</Button>
              </>
            )}
          </Step>
          <Step n={2} done={connected} title={connected ? t('Connected to this server') : t('Wait for it to connect')}>
            {!connected && (
              <>
                <p class={note} role="status">{t('Waiting for the first contact. This page updates by itself.')}</p>
                <p class={note}>{t('Nothing happens? Run spng satellite check on that machine (with Docker: docker logs spng-satellite). It names what is wrong.')}</p>
              </>
            )}
          </Step>
          <Step n={3} done={measures} title={t('Choose what it measures')}>
            {!measures && <p class={note}>{t('The satellite measures nothing until you choose hosts or folders for it.')}</p>}
            {choose}
          </Step>
        </ol>
      )}

      <div class="flex flex-wrap items-center gap-x-4 gap-y-2 border-t pt-3">
        {ready && choose}
        <Switch label={t('May run checks with credentials')} checked={Boolean(path.allowCredentials)} onChange={() => void act(() => api.patchPath(path.id, { allowCredentials: !path.allowCredentials }))} />
      </div>
      <Alert error={path.warning} kind="warning" />
      <Alert error={error} />
      {choosing && <SatelliteTargets path={path} groups={groups} onClose={() => setChoosing(false)} onChanged={onChanged} />}
    </li>
  )
}
