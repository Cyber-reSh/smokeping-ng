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
import { Button, buttonClass, cn } from './ui/Button'
import { Count, Kbd } from './ui/Controls'
import { ConfirmHost, Toaster } from './ui/Feedback'
import { Menu } from './ui/Menu'
import { MeasuringNotice } from './components/MeasuringNotice'
import { StaleNotice } from './components/StaleNotice'
import { Overview } from './pages/Overview'
import { NotFound } from './pages/NotFound'
import { StateLegend, Tree } from './components/Tree'
import { FALLBACK_LOSS_STEPS, FALLBACK_OVERVIEW_HOURS, FALLBACK_STEP_SECONDS, PAGE_PRELOAD_DELAY_MS, TARGETS_REFRESH_SECONDS, THEME_KEY } from './defaults'
import { parseLossSteps } from './graph/math'
import { setLanguage, t, tn } from './i18n'
import { lazyPage } from './lazy'
import { Login, Setup } from './pages/Auth'
import { TargetDetail } from './pages/TargetDetail'
import { refreshEvery } from './refresh'
import { linkClick, navigate, usePath } from './router'
import { AppContext, targetByKey } from './state'

// The start page and the page of a host arrive with the first load. The other pages arrive when they are opened,
// or a moment after the start while the browser has nothing else to do.
const Alerts = lazyPage('Alarms', () => import('./pages/Alerts').then((m) => m.Alerts))
const Compare = lazyPage('Compare hosts', () => import('./pages/Compare').then((m) => m.Compare))
const Import = lazyPage('Import hosts', () => import('./pages/Import').then((m) => m.Import))
const ImportMeasurements = lazyPage('Import SmokePing measurements', () => import('./pages/ImportMeasurements').then((m) => m.ImportMeasurements))
const Satellites = lazyPage('Satellites', () => import('./pages/Satellites').then((m) => m.Satellites))
const Trash = lazyPage('Trash', () => import('./pages/Trash').then((m) => m.Trash))
const Account = lazyPage('Account', () => import('./pages/Account').then((m) => m.Account))
const Settings = lazyPage('Settings', () => import('./pages/Settings').then((m) => m.Settings))
const LATER_PAGES = [Alerts, Compare, Satellites, Settings, Account, Trash, Import, ImportMeasurements]

type Phase = 'loading' | 'setup' | 'login' | 'ready' | 'down'

function applyTheme(theme: string | null) {
  if (theme) document.documentElement.setAttribute('data-theme', theme)
  else document.documentElement.removeAttribute('data-theme')
}

/** A whole-screen card for a stop the interface cannot get past on its own: a message and a button to reload. */
function Stopped({ error }: { error: unknown }) {
  return (
    <main class="grid min-h-dvh place-items-center bg-muted/40 px-4">
      <div class="w-full max-w-md space-y-4 rounded-xl border bg-card p-6 shadow-sm">
        <Alert error={error} />
        <Button variant="default" onClick={() => location.reload()}>{t('Reload')}</Button>
      </div>
    </main>
  )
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
    return <Stopped error={new ApiError('render_failed', t('The page could not be displayed.'), t('Reload the page. If it happens again, report it together with what you did before.'), 0)} />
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
      } catch (e) {
        if (!(e instanceof ApiError) || e.code !== 'unauthenticated') throw e // the server does not answer: say that
        setPhase('login')
      }
    } catch (e) {
      setBootError(e)
      setPhase('down')
    }
  }, [])

  useEffect(() => { applyTheme(localStorage.getItem(THEME_KEY)); void boot() }, [boot])
  useEffect(() => onUnauthenticated(() => setPhase('login')), [])

  if (phase === 'loading') return <p class="grid min-h-dvh place-items-center text-muted-foreground" role="status">{t('Loading…')}</p>
  if (phase === 'down') return <Stopped error={bootError} />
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
  // Why the latest refresh failed, and when the list was last loaded; the notice in the page tells both.
  const [lost, setLost] = useState<unknown>(null)
  const [freshAt, setFreshAt] = useState<number | null>(null)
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
      setLost(null)
      setFreshAt(Date.now())
    } catch (e) {
      setLost(e)
    }
    setLoaded(true)
    // A failed health request must not hide the endpoints; the notice simply stays as it was.
    api.health().then((h) => setProblems(h.problems)).catch(() => undefined)
    api.alerts(1).then((a) => setAlarms(a.active)).catch(() => undefined)
  }, [])

  const reloadSettings = useCallback(async () => {
    await api.settings().then((r) => {
      const value = (key: string) => r.settings.find((s) => s.key === key)?.value ?? ''
      const steps = parseLossSteps(value('graph.loss_color_steps'))
      if (steps.length) setLossSteps(steps)
      const step = Number(value('check.step_seconds'))
      if (step > 0) setStepSeconds(step)
      const hours = Number(value('graph.default_range_hours'))
      if (hours > 0) setOverviewHours(hours)
    }).catch(() => undefined)
  }, [])

  useEffect(() => {
    void reload()
    void reloadSettings()
    // A device that loses or regains its network says so; the page then looks at once and does not wait for its turn.
    const look = () => void reload()
    window.addEventListener('offline', look)
    window.addEventListener('online', look)
    const stop = refreshEvery(TARGETS_REFRESH_SECONDS, look)
    return () => {
      stop()
      window.removeEventListener('offline', look)
      window.removeEventListener('online', look)
    }
  }, [reload, reloadSettings])
  useEffect(() => setMenu(false), [path])

  // /targets/<public ID>; a number from a link of an older version still finds its item.
  const match = /^\/targets\/([a-z0-9]+)\/?$/.exec(path)
  const selectedTarget = match ? targetByKey(targets, match[1]!) : undefined
  const selected = selectedTarget?.id ?? 0
  // New items go into the folder that is open or that holds the open host, else to the top level.
  const selectedFolder = selectedTarget?.kind === 'folder' ? selectedTarget.id : selectedTarget?.parentId ?? 0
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

  // Once the start page stands, the other pages are fetched, so opening one shows it at once.
  useEffect(() => {
    if (!loaded) return
    const timer = setTimeout(() => LATER_PAGES.forEach((p) => void p.preload()), PAGE_PRELOAD_DELAY_MS)
    return () => clearTimeout(timer)
  }, [loaded])

  // The page was called Paths, then Agents & paths, now Satellites; old bookmarks and links keep working.
  useEffect(() => { if (path === '/paths' || path === '/agents') navigate('/satellites', true) }, [path])

  const pages: Array<{ href: string; icon: IconName; text: string }> = [
    { href: '/', icon: 'overview', text: t('Overview') },
    { href: '/compare', icon: 'compare', text: t('Compare') },
    { href: '/satellites', icon: 'paths', text: t('Satellites') },
    { href: '/alerts', icon: 'alarms', text: t('Alarms') },
    { href: '/trash', icon: 'trash', text: t('Trash') },
    { href: '/settings', icon: 'settings', text: t('Settings') },
  ]
  const actions: PaletteAction[] = [
    { id: 'add', text: t('Add endpoint'), icon: 'plus', run: () => setAdd({ parentId: selectedFolder }) },
    { id: 'folder', text: t('New folder'), icon: 'folder-plus', run: () => setNewFolder(selectedFolder) },
    { id: 'import', text: t('Import many hosts'), icon: 'import', run: () => navigate('/import') },
    { id: 'theme', text: t('Switch between light and dark'), icon: 'moon', run: () => chooseTheme(document.documentElement.getAttribute('data-theme') === 'dark' || (!theme && matchMedia('(prefers-color-scheme: dark)').matches) ? 'light' : 'dark') },
    { id: 'account', text: t('Account and two-step sign-in'), icon: 'lock', run: () => navigate('/account') },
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
  else if (path === '/account') page = <Account />
  else if (path === '/alerts') page = <Alerts />
  else if (path === '/compare') page = <Compare />
  else if (path === '/satellites' || path === '/agents' || path === '/paths') page = <Satellites />
  else if (path === '/trash') page = <Trash />
  else if (path === '/import') page = <Import />
  else if (path === '/import/measurements') page = <ImportMeasurements />
  else if (match) page = <TargetDetail id={selected} />
  else if (path === '/') page = <Overview />
  else page = <NotFound path={path} />

  return (
    <AppContext.Provider value={{ user, targets, checks, alarms, lossSteps, stepSeconds, overviewHours, loaded, reload, reloadSettings, openAdd: (parentId = 0) => setAdd({ parentId }), openNewFolder: (parentId = 0) => setNewFolder(parentId), signOut: onSignOut }}>
      <a class="sr-only focus:not-sr-only focus:fixed focus:left-2 focus:top-2 focus:z-[70] focus:rounded-md focus:bg-primary focus:px-3 focus:py-2 focus:text-primary-foreground" href="#main">{t('Skip to content')}</a>
      <div class="flex min-h-dvh">
        <aside id="sidebar" class={cn('fixed inset-y-0 left-0 z-40 flex w-72 flex-col overflow-y-auto border-r bg-sidebar transition-transform lg:sticky lg:top-0 lg:h-dvh lg:w-64 lg:translate-x-0 2xl:w-72',
          menu ? 'translate-x-0 shadow-xl' : '-translate-x-full')}>
          <div class="flex h-14 shrink-0 items-center gap-2 px-4">
            <a href="/" class="flex items-center gap-2 font-semibold" onClick={linkClick}><BrandMark />Smokeping-ng</a>
          </div>
          <div class="px-3">{searchButton}</div>
          <nav id="topnav" aria-label={t('Pages')} class="space-y-0.5 px-3 pt-3">{nav}</nav>
          <div class="mt-5 flex items-center gap-0.5 pl-5 pr-3">
            <p class="flex-1 text-xs font-medium text-muted-foreground" aria-hidden="true">{t('Hosts and folders')}</p>
            <button type="button" class={buttonClass('ghost', 'icon-sm', 'size-7')} aria-label={t('Add endpoint')} title={t('Add endpoint')} onClick={() => setAdd({ parentId: selectedFolder })}><Icon name="plus" /></button>
            <button type="button" class={buttonClass('ghost', 'icon-sm', 'size-7')} aria-label={t('New folder')} title={t('New folder')} onClick={() => setNewFolder(selectedFolder)}><Icon name="folder-plus" /></button>
            <a href="/import" onClick={linkClick} class={buttonClass('ghost', 'icon-sm', 'size-7')} aria-label={t('Import many hosts')} title={t('Import many hosts')}
              aria-current={path === '/import' || path === '/import/measurements' ? 'page' : undefined}><Icon name="import" /></a>
          </div>
          <div class="px-3"><Alert error={error} /></div>
          <div class="min-h-40 flex-1 overflow-y-auto pb-3 pt-1">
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
              { label: t('Account and two-step sign-in'), icon: 'lock', onSelect: () => navigate('/account') },
              { label: t('Keyboard shortcuts'), icon: 'keyboard', hint: '?', onSelect: () => setKeysHelp(true) },
              'separator',
              { label: t('Sign out'), icon: 'signout', onSelect: onSignOut },
            ]} />
          </div>
        </aside>
        {menu && <button type="button" class="fixed inset-0 z-30 bg-backdrop lg:hidden" aria-label={t('Close the menu')} onClick={() => setMenu(false)} />}
        <div class="flex min-w-0 flex-1 flex-col">
          <header class="sticky top-0 z-20 flex h-14 items-center gap-2 border-b bg-background/95 px-3 backdrop-blur short:static lg:hidden">
            <button type="button" class={buttonClass('ghost', 'icon')} aria-expanded={menu} aria-controls="sidebar" onClick={() => setMenu(!menu)}><Icon name="menu" /><span class="sr-only">{t('Menu')}</span></button>
            <a href="/" class="flex min-w-0 items-center gap-2 font-semibold" onClick={linkClick}><BrandMark /><span class="truncate">Smokeping-ng</span></a>
            <span class="ml-auto" />
            <button type="button" class={buttonClass('ghost', 'icon')} onClick={() => setPalette(true)}><Icon name="search" /><span class="sr-only">{t('Search')}</span></button>
            {alarms.length > 0 && <a href="/alerts" class={buttonClass('ghost', 'sm', 'text-bad')} onClick={linkClick} aria-label={tn(alarms.length, '{n} alarm active', '{n} alarms active', { n: alarms.length })}><Icon name="alarms" /><span aria-hidden="true" class="num">{alarms.length}</span></a>}
          </header>
          <main id="main" tabIndex={-1} class="min-w-0 flex-1 outline-none">
            <StaleNotice error={lost} since={freshAt} onRetry={() => void reload()} />
            <AlarmNotice alarms={alarms} targets={targets} />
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
