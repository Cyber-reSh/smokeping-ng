import { Component } from 'preact'
import { useCallback, useEffect, useState } from 'preact/hooks'
import { api, ApiError, onUnauthenticated, type ActiveAlert, type Check, type Target, type User } from './api'
import { AddEndpoint } from './components/AddEndpoint'
import { NewFolder } from './components/NewFolder'
import { Alert } from './components/Alert'
import { AlarmNotice } from './components/AlarmNotice'
import { BrandMark, Icon, type IconName } from './components/Icon'
import { MeasuringNotice } from './components/MeasuringNotice'
import { HostLines, FolderCard } from './components/Overview'
import { StateLegend, Tree } from './components/Tree'
import { FALLBACK_LOSS_STEPS, FALLBACK_OVERVIEW_HOURS, FALLBACK_STEP_SECONDS, OVERVIEW_PROBLEMS_MAX, TARGETS_REFRESH_SECONDS } from './defaults'
import { parseLossSteps } from './graph/math'
import { setLanguage, t, tn } from './i18n'
import { Alerts } from './pages/Alerts'
import { Login, Setup } from './pages/Auth'
import { Compare } from './pages/Compare'
import { Import } from './pages/Import'
import { ImportMeasurements } from './pages/ImportMeasurements'
import { Paths } from './pages/Paths'
import { Settings } from './pages/Settings'
import { TargetDetail } from './pages/TargetDetail'
import { linkClick, navigate, usePath } from './router'
import { AppContext, useApp } from './state'
import { summarize } from './status'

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
  const [minPassword, setMinPassword] = useState(0)
  const [bootError, setBootError] = useState<unknown>(null)

  const boot = useCallback(async () => {
    try {
      const status = await api.status()
      setVersion(status.version)
      setMinPassword(status.passwordMinLength ?? 0)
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
  if (phase === 'setup') return <Setup minPassword={minPassword} onDone={() => { navigate('/', true); void boot() }} />
  if (phase === 'login' || !user) return <Login onDone={() => void boot()} />
  return <Signed user={user} version={version} onSignOut={async () => { try { await api.logout() } finally { setPhase('login') } }} />
}

function Signed({ user, version, onSignOut }: { user: User; version: string; onSignOut: () => void }) {
  const path = usePath()
  const [targets, setTargets] = useState<Target[]>([])
  const [checks, setChecks] = useState<Check[]>([])
  const [lossSteps, setLossSteps] = useState(parseLossSteps(FALLBACK_LOSS_STEPS))
  const [stepSeconds, setStepSeconds] = useState(FALLBACK_STEP_SECONDS)
  const [overviewHours, setOverviewHours] = useState(FALLBACK_OVERVIEW_HOURS)
  const [error, setError] = useState<unknown>(null)
  const [problems, setProblems] = useState<string[]>([])
  const [alarms, setAlarms] = useState<ActiveAlert[]>([])
  const [add, setAdd] = useState<{ parentId: number } | null>(null)
  const [newFolder, setNewFolder] = useState<number | null>(null)
  const [menu, setMenu] = useState(false)
  const [loaded, setLoaded] = useState(false)

  const reload = useCallback(async () => {
    try {
      const r = await api.targets()
      setTargets(r.targets)
      setChecks(r.checks)
      setError(null)
    } catch (e) {
      setError(e)
    }
    setLoaded(true)
    // A failed health request must not hide the endpoints; the notice simply stays as it was.
    api.health().then((h) => setProblems(h.problems)).catch(() => undefined)
    api.alerts(1).then((a) => setAlarms(a.active)).catch(() => undefined)
  }, [])

  useEffect(() => {
    void reload()
    api.settings().then((r) => {
      const value = (key: string) => r.settings.find((s) => s.key === key)?.value ?? ''
      const steps = parseLossSteps(value('graph.loss_color_steps'))
      if (steps.length) setLossSteps(steps)
      const step = Number(value('check.step_seconds'))
      if (step > 0) setStepSeconds(step)
      const hours = Number(value('graph.default_range_hours'))
      if (hours > 0) setOverviewHours(hours)
    }).catch(() => undefined)
    if (TARGETS_REFRESH_SECONDS <= 0) return
    const timer = setInterval(reload, TARGETS_REFRESH_SECONDS * 1000)
    return () => clearInterval(timer)
  }, [reload])
  useEffect(() => setMenu(false), [path])

  const match = /^\/targets\/(\d+)\/?$/.exec(path)
  const selected = match ? Number(match[1]) : 0
  // New items go into the folder that is open, or to the top level.
  const selectedFolder = selected && targets.find((x) => x.id === selected)?.kind === 'folder' ? selected : 0
  // Puts an item dragged in the tree at its new place; a refused move shows its reason above the tree.
  const place = async (id: number, parentId: number, index: number) => {
    try {
      await api.patchTarget(id, { parentId, index })
      await reload()
    } catch (e) {
      setError(e)
    }
  }
  const isDark = () => document.documentElement.getAttribute('data-theme') === 'dark' || (!document.documentElement.getAttribute('data-theme') && matchMedia('(prefers-color-scheme: dark)').matches)
  const [dark, setDark] = useState(isDark)
  const toggleTheme = () => {
    const next = isDark() ? 'light' : 'dark'
    localStorage.setItem('spng-theme', next)
    applyTheme(next)
    setDark(next === 'dark')
  }
  const page_ = (href: string, icon: IconName, label: string, extra?: preact.ComponentChildren) => (
    <a href={href} onClick={linkClick} aria-current={path === href ? 'page' : undefined}><Icon name={icon} />{label}{extra}</a>
  )
  const alarmCount = alarms.length > 0 && <span class="badge badge-bad" aria-label={t('{count} active', { count: alarms.length })}>{alarms.length}</span>
  const nav = (
    <>
      {page_('/', 'overview', t('Overview'))}
      {page_('/compare', 'compare', t('Compare'))}
      {page_('/paths', 'paths', t('Paths'))}
      {page_('/alerts', 'alarms', t('Alarms'), alarmCount)}
      {page_('/settings', 'settings', t('Settings'))}
    </>
  )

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
    <AppContext.Provider value={{ user, targets, checks, alarms, lossSteps, stepSeconds, overviewHours, loaded, reload, openAdd: (parentId = 0) => setAdd({ parentId }), openNewFolder: (parentId = 0) => setNewFolder(parentId), signOut: onSignOut }}>
      <a class="skip" href="#main">{t('Skip to content')}</a>
      <div class="app">
        <header class="mobilebar">
          <button type="button" class="menu-btn icon" aria-expanded={menu} aria-controls="sidebar" onClick={() => setMenu(!menu)}><Icon name="menu" /><span class="sr-only">{t('Menu')}</span></button>
          <a href="/" class="brand" onClick={linkClick}><BrandMark />Smokeping-ng</a>
          {alarms.length > 0 && <a href="/alerts" class="mobile-alarms" onClick={linkClick} aria-label={tn(alarms.length, '{n} alarm active', '{n} alarms active', { n: alarms.length })}><Icon name="alarms" /><span class="badge badge-bad" aria-hidden="true">{alarms.length}</span></a>}
        </header>
        <aside id="sidebar" class={`sidebar${menu ? ' open' : ''}`}>
          <a href="/" class="brand" onClick={linkClick}><BrandMark />Smokeping-ng</a>
          <nav id="topnav" class="nav" aria-label={t('Pages')}>{nav}</nav>
          <div class="sidebar-actions">
            <button type="button" class="primary wide" onClick={() => setAdd({ parentId: selectedFolder })}><Icon name="plus" />{t('Add endpoint')}</button>
            <button type="button" class="wide" onClick={() => setNewFolder(selectedFolder)}><Icon name="folder" />{t('New folder')}</button>
            <a class="button wide" href="/import" onClick={linkClick} aria-current={path === '/import' || path === '/import/measurements' ? 'page' : undefined}><Icon name="import" />{t('Import many hosts')}</a>
          </div>
          <Alert error={error} />
          <div class="sidebar-section">
            {targets.length > 0 && <p class="sidebar-title" aria-hidden="true">{t('Endpoints')}</p>}
            {loaded && <Tree targets={targets} checks={checks} alarms={alarms} selected={selected} stepSeconds={stepSeconds} onPlace={(id, parentId, index) => void place(id, parentId, index)} />}
            {targets.length > 0 && <StateLegend />}
          </div>
          <div class="sidebar-foot">
            <div class="sidebar-user">
              <span class="user" title={user.name}>{user.name}</span>
              <span class="tools">
                <button type="button" class="theme-btn icon" aria-pressed={dark} onClick={toggleTheme} title={t('Dark mode')}><Icon name={dark ? 'sun' : 'moon'} /><span class="sr-only">{t('Dark mode')}</span></button>
                <button type="button" class="signout" onClick={onSignOut}>{t('Sign out')}</button>
              </span>
            </div>
            <p class="muted small version">Smokeping-ng {version}</p>
          </div>
        </aside>
        {menu && <button type="button" class="scrim open" aria-label={t('Close the menu')} onClick={() => setMenu(false)} />}
        <main id="main" tabIndex={-1}>
          <AlarmNotice alarms={alarms} />
          <MeasuringNotice problems={problems} />
          {page}
        </main>
      </div>
      {add && <AddEndpoint parentId={add.parentId} onClose={() => setAdd(null)} />}
      {newFolder !== null && <NewFolder parentId={newFolder} onClose={() => setNewFolder(null)} />}
    </AppContext.Provider>
  )
}

function Home() {
  const app = useApp()
  if (!app.loaded) return <section class="page page-wide" aria-busy="true"><header class="page-head"><div><h1>{t('Overview')}</h1></div></header></section>
  if (app.targets.length === 0) {
    return (
      <section class="page">
        <header class="page-head"><div><h1>{t('Welcome')}</h1><p class="muted">{t('Every endpoint you add gets a smoke graph: the median round trip time as a line, the spread of all pings as smoke around it.')}</p></div></header>
        <div class="empty">
          <h2>{t('Add your first endpoint')}</h2>
          <p>{t('Paste a host name, an IP address or a URL. Smokeping-ng resolves it, tests it and starts measuring.')}</p>
          <div class="actions center">
            <button type="button" class="primary" onClick={() => app.openAdd(0)}>{t('Add endpoint')}</button>
            <a class="button" href="/import" onClick={linkClick}>{t('Import many hosts')}</a>
          </div>
        </div>
      </section>
    )
  }
  const hosts = app.targets.filter((x) => x.kind === 'host')
  const alarmed = new Set(app.alarms.map((a) => a.targetId))
  const problems = hosts.filter((h) => alarmed.has(h.id) || ['down', 'error', 'degraded'].includes(summarize(app.checks, h.id).state))
  const shown = problems.slice(0, OVERVIEW_PROBLEMS_MAX)
  const quiet = hosts.filter((h) => summarize(app.checks, h.id).state === 'nodata').length
  const folders = app.targets.filter((x) => x.kind === 'folder' && x.parentId === 0)
  const top = app.targets.filter((x) => x.kind === 'host' && x.parentId === 0)
  return (
    <section class="page page-wide">
      <header class="page-head"><div><h1>{t('Overview')}</h1><p class="muted">{tn(hosts.length, '{n} host is monitored. Its state comes from the newest rounds of each check.', '{n} hosts are monitored. The state comes from the newest rounds of each check.', { n: hosts.length })}</p></div></header>
      <section class="overview-block" aria-labelledby="problems-title">
        <h2 id="problems-title">{t('Problems now')}</h2>
        {problems.length === 0 ? (
          <p class="all-good"><span class="dot dot-ok" aria-hidden="true" />{t('Every host answers within the limits.')}{quiet > 0 && ' ' + tn(quiet, '{n} host has no recent measurements.', '{n} hosts have no recent measurements.', { n: quiet })}</p>
        ) : (
          <>
            <HostLines hosts={shown} label={t('Problems now')} showPath />
            {problems.length > shown.length && <p class="muted small">{t('{n} more hosts have problems. The folders below show them.', { n: problems.length - shown.length })}</p>}
          </>
        )}
      </section>
      {folders.length > 0 && (
        <section class="overview-block" aria-labelledby="folders-title">
          <h2 id="folders-title">{t('Folders')}</h2>
          <ul class="folder-cards">{folders.map((f) => <FolderCard key={f.id} folder={f} />)}</ul>
        </section>
      )}
      {top.length > 0 && (
        <section class="overview-block" aria-labelledby="top-title">
          <h2 id="top-title">{t('Hosts at the top level')}</h2>
          <HostLines hosts={top} label={t('Hosts at the top level')} />
        </section>
      )}
    </section>
  )
}
