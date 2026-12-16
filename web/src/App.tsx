import { Component } from 'preact'
import { useCallback, useEffect, useState } from 'preact/hooks'
import { api, ApiError, onUnauthenticated, type ActiveAlert, type Check, type Target, type User } from './api'
import { AddEndpoint } from './components/AddEndpoint'
import { Alert } from './components/Alert'
import { AlarmNotice } from './components/AlarmNotice'
import { MeasuringNotice } from './components/MeasuringNotice'
import { Tree } from './components/Tree'
import { FALLBACK_LOSS_STEPS, TARGETS_REFRESH_SECONDS } from './defaults'
import { parseLossSteps } from './graph/math'
import { setLanguage, t } from './i18n'
import { Alerts } from './pages/Alerts'
import { Login, Setup } from './pages/Auth'
import { Compare } from './pages/Compare'
import { Import } from './pages/Import'
import { ImportMeasurements } from './pages/ImportMeasurements'
import { Paths } from './pages/Paths'
import { Settings } from './pages/Settings'
import { TargetDetail } from './pages/TargetDetail'
import { linkClick, navigate, usePath } from './router'
import { AppContext } from './state'

type Phase = 'loading' | 'setup' | 'login' | 'ready' | 'down'

function applyTheme(theme: string | null) {
  if (theme) document.documentElement.setAttribute('data-theme', theme)
  else document.documentElement.removeAttribute('data-theme')
}

/** Catches errors while a page is drawn and shows what to do instead of a blank screen. */
export class ErrorBoundary extends Component<{ children?: preact.ComponentChildren }, { failed: boolean }> {
  state = { failed: false }
  componentDidCatch(err: unknown) {
    console.error('The interface failed to draw a page', err)
    this.setState({ failed: true })
  }
  render() {
    if (!this.state.failed) return this.props.children
    return (
      <main class="auth">
        <div class="auth-card">
          <Alert error={new ApiError('render_failed', t('The page could not be displayed.'), t('Reload the page. If it happens again, report it together with what you did before.'), 0)} />
          <button class="primary" onClick={() => location.reload()}>{t('Reload')}</button>
        </div>
      </main>
    )
  }
}

export function App() {
  const [phase, setPhase] = useState<Phase>('loading')
  const [user, setUser] = useState<User | null>(null)
  const [version, setVersion] = useState('')
  const [bootError, setBootError] = useState<unknown>(null)

  const boot = useCallback(async () => {
    try {
      const status = await api.status()
      setVersion(status.version)
      setLanguage(status.language)
      if (status.setupRequired) return setPhase('setup')
      try {
        setUser((await api.me()).user)
        setPhase('ready')
      } catch {
        setPhase('login')
      }
    } catch (e) {
      setBootError(e)
      setPhase('down')
    }
  }, [])

  useEffect(() => { applyTheme(localStorage.getItem('spng-theme')); void boot() }, [boot])
  useEffect(() => onUnauthenticated(() => setPhase('login')), [])

  if (phase === 'loading') return <p class="boot" role="status">{t('Loading…')}</p>
  if (phase === 'down') return <main class="auth"><div class="auth-card"><Alert error={bootError} /><button class="primary" onClick={() => location.reload()}>{t('Reload')}</button></div></main>
  if (phase === 'setup') return <Setup onDone={() => { navigate('/', true); void boot() }} />
  if (phase === 'login' || !user) return <Login onDone={() => void boot()} />
  return <Signed user={user} version={version} onSignOut={async () => { try { await api.logout() } finally { setPhase('login') } }} />
}

function Signed({ user, version, onSignOut }: { user: User; version: string; onSignOut: () => void }) {
  const path = usePath()
  const [targets, setTargets] = useState<Target[]>([])
  const [checks, setChecks] = useState<Check[]>([])
  const [lossSteps, setLossSteps] = useState(parseLossSteps(FALLBACK_LOSS_STEPS))
  const [error, setError] = useState<unknown>(null)
  const [problems, setProblems] = useState<string[]>([])
  const [alarms, setAlarms] = useState<ActiveAlert[]>([])
  const [add, setAdd] = useState<{ parentId: number } | null>(null)
  const [menu, setMenu] = useState(false)

  const reload = useCallback(async () => {
    try {
      const r = await api.targets()
      setTargets(r.targets)
      setChecks(r.checks)
      setError(null)
    } catch (e) {
      setError(e)
    }
    // A failed health request must not hide the endpoints; the notice simply stays as it was.
    api.health().then((h) => setProblems(h.problems)).catch(() => undefined)
    api.alerts(1).then((a) => setAlarms(a.active)).catch(() => undefined)
  }, [])

  useEffect(() => {
    void reload()
    api.settings().then((r) => {
      const steps = parseLossSteps(r.settings.find((s) => s.key === 'graph.loss_color_steps')?.value ?? '')
      if (steps.length) setLossSteps(steps)
    }).catch(() => undefined)
    if (TARGETS_REFRESH_SECONDS <= 0) return
    const timer = setInterval(reload, TARGETS_REFRESH_SECONDS * 1000)
    return () => clearInterval(timer)
  }, [reload])
  useEffect(() => setMenu(false), [path])

  const match = /^\/targets\/(\d+)\/?$/.exec(path)
  const selected = match ? Number(match[1]) : 0
  const toggleTheme = () => {
    const dark = document.documentElement.getAttribute('data-theme') === 'dark' || (!document.documentElement.getAttribute('data-theme') && matchMedia('(prefers-color-scheme: dark)').matches)
    const next = dark ? 'light' : 'dark'
    localStorage.setItem('spng-theme', next)
    applyTheme(next)
  }

  let page
  if (path === '/settings') page = <Settings />
  else if (path === '/alerts') page = <Alerts />
  else if (path === '/compare') page = <Compare />
  else if (path === '/paths') page = <Paths />
  else if (path === '/import') page = <Import />
  else if (path === '/import/measurements') page = <ImportMeasurements />
  else if (match) page = <TargetDetail id={selected} />
  else page = <Home />

  return (
    <AppContext.Provider value={{ user, targets, checks, alarms, lossSteps, reload, openAdd: (parentId = 0) => setAdd({ parentId }), signOut: onSignOut }}>
      <a class="skip" href="#main">{t('Skip to content')}</a>
      <header class="topbar">
        <button type="button" class="menu-btn" aria-expanded={menu} aria-controls="sidebar" onClick={() => setMenu(!menu)}>{t('Menu')}</button>
        <a href="/" class="brand" onClick={linkClick}><span class="brand-mark" aria-hidden="true" />Smokeping-ng</a>
        <span class="spacer" />
        <a href="/compare" onClick={linkClick} aria-current={path === '/compare' ? 'page' : undefined}>{t('Compare')}</a>
        <a href="/paths" onClick={linkClick} aria-current={path === '/paths' ? 'page' : undefined}>{t('Paths')}</a>
        <a href="/alerts" onClick={linkClick} aria-current={path === '/alerts' ? 'page' : undefined}>{t('Alarms')}{alarms.length > 0 && <span class="badge badge-bad count" aria-label={t('{count} active', { count: alarms.length })}>{alarms.length}</span>}</a>
        <a href="/settings" onClick={linkClick} aria-current={path === '/settings' ? 'page' : undefined}>{t('Settings')}</a>
        <button type="button" onClick={toggleTheme}>{t('Light / dark')}</button>
        <span class="muted small user">{user.name}</span>
        <button type="button" onClick={onSignOut}>{t('Sign out')}</button>
      </header>
      <div class="layout">
        <aside id="sidebar" class={menu ? 'open' : ''}>
          <button type="button" class="primary wide" onClick={() => setAdd({ parentId: selected && targets.find((x) => x.id === selected)?.kind === 'folder' ? selected : 0 })}>{t('Add endpoint')}</button>
          <a class="button wide" href="/import" onClick={linkClick} aria-current={path === '/import' || path === '/import/measurements' ? 'page' : undefined}>{t('Import many hosts')}</a>
          <Alert error={error} />
          <Tree targets={targets} checks={checks} alarms={alarms} selected={selected} />
          <p class="muted small version">Smokeping-ng {version}</p>
        </aside>
        <main id="main" tabIndex={-1}>
          <AlarmNotice alarms={alarms} />
          <MeasuringNotice problems={problems} />
          {page}
        </main>
      </div>
      {add && <AddEndpoint parentId={add.parentId} onClose={() => setAdd(null)} />}
    </AppContext.Provider>
  )
}

function Home() {
  return (
    <AppContext.Consumer>
      {(app) => app && (
        <section class="page">
          <header class="page-head"><div><h1>{t('Welcome')}</h1><p class="muted">{t('Every endpoint you add gets a smoke graph: the median round trip time as a line, the spread of all pings as smoke around it.')}</p></div></header>
          {app.targets.length === 0 ? (
            <div class="empty">
              <h2>{t('Add your first endpoint')}</h2>
              <p>{t('Paste a host name, an IP address or a URL. Smokeping-ng resolves it, tests it and starts measuring.')}</p>
              <div class="actions center">
                <button type="button" class="primary" onClick={() => app.openAdd(0)}>{t('Add endpoint')}</button>
                <a class="button" href="/import" onClick={linkClick}>{t('Import many hosts')}</a>
              </div>
            </div>
          ) : (
            <ul class="cards">
              {app.targets.filter((x) => x.parentId === 0).map((x) => <li key={x.id}><a href={`/targets/${x.id}`} onClick={linkClick}>{x.name}<span class="muted small">{x.kind === 'folder' ? t('Folder') : x.address}</span></a></li>)}
            </ul>
          )}
        </section>
      )}
    </AppContext.Consumer>
  )
}
