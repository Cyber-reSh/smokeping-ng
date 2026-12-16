import { Component } from 'preact'
import { useCallback, useEffect, useState } from 'preact/hooks'
import { api, ApiError, onUnauthenticated, type ActiveAlert, type Check, type Target, type User } from './api'
import { AddEndpoint } from './components/AddEndpoint'
import { NewFolder } from './components/NewFolder'
import { Alert } from './components/Alert'
import { AlarmNotice } from './components/AlarmNotice'
import { BrandMark, Icon, type IconName } from './components/Icon'
import { CommandPalette, type PaletteAction } from './components/CommandPalette'
import { Shortcuts } from './components/Shortcuts'
import { buttonClass, cn } from './ui/Button'
import { Count, Kbd } from './ui/Controls'
import { ConfirmHost, Toaster } from './ui/Feedback'
import { Menu } from './ui/Menu'
import { MeasuringNotice } from './components/MeasuringNotice'
import { HostLines, FolderCard } from './components/Overview'
import { StateLegend, Tree } from './components/Tree'
import { FALLBACK_LOSS_STEPS, FALLBACK_OVERVIEW_HOURS, FALLBACK_STEP_SECONDS, OVERVIEW_PROBLEMS_MAX, TARGETS_REFRESH_SECONDS, THEME_KEY } from './defaults'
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

  useEffect(() => { applyTheme(localStorage.getItem(THEME_KEY)); void boot() }, [boot])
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
  const [palette, setPalette] = useState(false)
  const [keysHelp, setKeysHelp] = useState(false)
  const [theme, setTheme] = useState(() => localStorage.getItem(THEME_KEY) ?? '')
  const chooseTheme = (next: string) => {
    if (next) localStorage.setItem(THEME_KEY, next)
    else localStorage.removeItem(THEME_KEY)
    applyTheme(next || null)
    setTheme(next)
  }
  // Ctrl K or / opens the search, ? the list of keys; typing in a field is left alone.
  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      const el = e.target as HTMLElement
      const typing = el.isContentEditable || ['INPUT', 'TEXTAREA', 'SELECT'].includes(el.tagName)
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') { e.preventDefault(); setPalette(true) }
      else if (!typing && !e.ctrlKey && !e.metaKey && !e.altKey && e.key === '/') { e.preventDefault(); setPalette(true) }
      else if (!typing && e.key === '?') { e.preventDefault(); setKeysHelp(true) }
    }
    document.addEventListener('keydown', key)
    return () => document.removeEventListener('keydown', key)
  }, [])

  const pages: Array<{ href: string; icon: IconName; text: string }> = [
    { href: '/', icon: 'overview', text: t('Overview') },
    { href: '/compare', icon: 'compare', text: t('Compare') },
    { href: '/paths', icon: 'paths', text: t('Paths') },
    { href: '/alerts', icon: 'alarms', text: t('Alarms') },
    { href: '/settings', icon: 'settings', text: t('Settings') },
  ]
  const actions: PaletteAction[] = [
    { id: 'add', text: t('Add endpoint'), icon: 'plus', run: () => setAdd({ parentId: selectedFolder }) },
    { id: 'folder', text: t('New folder'), icon: 'folder', run: () => setNewFolder(selectedFolder) },
    { id: 'import', text: t('Import many hosts'), icon: 'import', run: () => navigate('/import') },
    { id: 'theme', text: t('Switch between light and dark'), icon: 'moon', run: () => chooseTheme(document.documentElement.getAttribute('data-theme') === 'dark' || (!theme && matchMedia('(prefers-color-scheme: dark)').matches) ? 'light' : 'dark') },
    { id: 'keys', text: t('Keyboard shortcuts'), icon: 'keyboard', keys: '?', run: () => setKeysHelp(true) },
  ]
  const nav = pages.map((p) => {
    const on = p.href === '/' ? path === '/' : path.startsWith(p.href)
    return (
      <a key={p.href} href={p.href} onClick={linkClick} aria-current={on ? 'page' : undefined}
        class={cn('flex h-8 items-center gap-2.5 rounded-md px-2 text-[13px]', on ? 'bg-hover font-medium text-foreground' : 'text-muted-foreground hover:bg-hover hover:text-foreground')}>
        <Icon name={p.icon} />{p.text}
        {p.href === '/alerts' && alarms.length > 0 && <Count n={alarms.length} urgent label={t('{count} active', { count: alarms.length })} />}
      </a>
    )
  })
  const searchButton = (
    <button type="button" onClick={() => setPalette(true)}
      class="flex h-9 w-full items-center gap-2 rounded-md border border-input bg-card px-3 text-[13px] text-muted-foreground shadow-xs hover:text-foreground">
      <Icon name="search" />{t('Search')}<span class="ml-auto"><Kbd>Ctrl K</Kbd></span>
    </button>
  )
  const themeItem = (id: string, label: string, icon: IconName) => ({ label, icon: theme === id ? 'check' as IconName : icon, onSelect: () => chooseTheme(id) })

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
      <a class="sr-only focus:not-sr-only focus:fixed focus:left-2 focus:top-2 focus:z-[70] focus:rounded-md focus:bg-primary focus:px-3 focus:py-2 focus:text-primary-foreground" href="#main">{t('Skip to content')}</a>
      <div class="flex min-h-dvh">
        <aside id="sidebar" class={cn('fixed inset-y-0 left-0 z-40 flex w-72 flex-col border-r bg-sidebar transition-transform md:sticky md:top-0 md:h-dvh md:w-64 md:translate-x-0',
          menu ? 'translate-x-0 shadow-xl' : '-translate-x-full')}>
          <div class="flex h-14 shrink-0 items-center gap-2 px-4">
            <a href="/" class="flex items-center gap-2 font-semibold" onClick={linkClick}><BrandMark />Smokeping-ng</a>
          </div>
          <div class="px-3">{searchButton}</div>
          <nav id="topnav" aria-label={t('Pages')} class="space-y-0.5 px-3 pt-3">{nav}</nav>
          <div class="mt-5 flex items-center gap-0.5 pl-5 pr-3">
            <p class="flex-1 text-xs font-medium text-muted-foreground" aria-hidden="true">{t('Endpoints')}</p>
            <button type="button" class={buttonClass('ghost', 'icon-sm', 'size-7')} aria-label={t('Add endpoint')} title={t('Add endpoint')} onClick={() => setAdd({ parentId: selectedFolder })}><Icon name="plus" /></button>
            <button type="button" class={buttonClass('ghost', 'icon-sm', 'size-7')} aria-label={t('New folder')} title={t('New folder')} onClick={() => setNewFolder(selectedFolder)}><Icon name="folder" /></button>
            <a href="/import" onClick={linkClick} class={buttonClass('ghost', 'icon-sm', 'size-7')} aria-label={t('Import many hosts')} title={t('Import many hosts')}
              aria-current={path === '/import' || path === '/import/measurements' ? 'page' : undefined}><Icon name="import" /></a>
          </div>
          <div class="px-3"><Alert error={error} /></div>
          <div class="min-h-0 flex-1 overflow-y-auto pb-3 pt-1">
            {loaded && <Tree targets={targets} checks={checks} alarms={alarms} selected={selected} stepSeconds={stepSeconds} onPlace={(id, parentId, index) => void place(id, parentId, index)} />}
            {targets.length > 0 && <StateLegend />}
          </div>
          <div class="flex shrink-0 items-center gap-2 border-t p-3">
            <span class="grid size-8 place-items-center rounded-full bg-muted text-xs font-semibold uppercase" aria-hidden="true">{user.name.slice(0, 2)}</span>
            <div class="min-w-0 flex-1 leading-tight">
              <p class="truncate text-[13px] font-medium" title={user.name}>{user.name}</p>
              <p class="truncate text-xs text-muted-foreground">Smokeping-ng {version}</p>
            </div>
            <Menu label={t('Account and display')} icon="settings" align="end" class="[&_[role=menu]]:bottom-full [&_[role=menu]]:top-auto [&_[role=menu]]:mb-1" items={[
              themeItem('light', t('Light'), 'sun'), themeItem('dark', t('Dark'), 'moon'), themeItem('', t('Like the system'), 'monitor'),
              'separator',
              { label: t('Keyboard shortcuts'), icon: 'keyboard', hint: '?', onSelect: () => setKeysHelp(true) },
              'separator',
              { label: t('Sign out'), icon: 'signout', onSelect: onSignOut },
            ]} />
          </div>
        </aside>
        {menu && <button type="button" class="fixed inset-0 z-30 bg-backdrop md:hidden" aria-label={t('Close the menu')} onClick={() => setMenu(false)} />}
        <div class="flex min-w-0 flex-1 flex-col">
          <header class="sticky top-0 z-20 flex h-14 items-center gap-2 border-b bg-background/95 px-3 backdrop-blur md:hidden">
            <button type="button" class={buttonClass('ghost', 'icon')} aria-expanded={menu} aria-controls="sidebar" onClick={() => setMenu(!menu)}><Icon name="menu" /><span class="sr-only">{t('Menu')}</span></button>
            <a href="/" class="flex min-w-0 items-center gap-2 font-semibold" onClick={linkClick}><BrandMark /><span class="truncate">Smokeping-ng</span></a>
            <span class="ml-auto" />
            <button type="button" class={buttonClass('ghost', 'icon')} onClick={() => setPalette(true)}><Icon name="search" /><span class="sr-only">{t('Search')}</span></button>
            {alarms.length > 0 && <a href="/alerts" class={buttonClass('ghost', 'sm', 'text-bad')} onClick={linkClick} aria-label={tn(alarms.length, '{n} alarm active', '{n} alarms active', { n: alarms.length })}><Icon name="alarms" /><span aria-hidden="true" class="num">{alarms.length}</span></a>}
          </header>
          <main id="main" tabIndex={-1} class="min-w-0 flex-1 outline-none">
            <AlarmNotice alarms={alarms} />
            <MeasuringNotice problems={problems} />
            {page}
          </main>
        </div>
      </div>
      {add && <AddEndpoint parentId={add.parentId} onClose={() => setAdd(null)} />}
      {newFolder !== null && <NewFolder parentId={newFolder} onClose={() => setNewFolder(null)} />}
      {palette && <CommandPalette targets={targets} checks={checks} pages={pages} actions={actions} onClose={() => setPalette(false)} />}
      {keysHelp && <Shortcuts onClose={() => setKeysHelp(false)} />}
      <ConfirmHost />
      <Toaster />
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
