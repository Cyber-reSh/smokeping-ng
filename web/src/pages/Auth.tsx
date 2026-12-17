import { useEffect, useRef, useState } from 'preact/hooks'
import { api, ApiError } from '../api'
import { Alert } from '../components/Alert'
import { BrandMark } from '../components/Icon'
import { t } from '../i18n'
import { Icon } from '../components/Icon'
import { Button, buttonClass, cn } from '../ui/Button'
import { inputClass } from '../ui/Feedback'

function AuthFrame({ title, intro, children }: { title: string; intro: string; children: preact.ComponentChildren }) {
  return (
    <main class="grid min-h-dvh place-items-center bg-muted/40 px-4 py-10">
      <div class="w-full max-w-sm">
        <p class="mb-6 flex items-center justify-center gap-2 text-base font-semibold"><BrandMark />Smokeping-ng</p>
        <div class="rounded-xl border bg-card p-6 shadow-sm">
          <h1 class="text-lg font-semibold">{title}</h1>
          <p class="mt-1 text-muted-foreground">{intro}</p>
          <div class="mt-5">{children}</div>
        </div>
      </div>
    </main>
  )
}

const label = 'grid gap-1.5 text-sm font-medium'

/** A password field with a button that shows the typed text, so a long passphrase can be checked. */
export function Password({ id, value, onInput, autocomplete, minLength, describedBy, autofocus }: { id: string; value: string; onInput: (v: string) => void; autocomplete: 'current-password' | 'new-password'; minLength?: number; describedBy?: string; autofocus?: boolean }) {
  const [shown, setShown] = useState(false)
  const ref = useFocusOnShow<HTMLInputElement>(autofocus)
  return (
    <span class="relative block">
      {shown
        ? <input ref={ref} id={id} class={cn(inputClass, 'pr-10')} type="text" value={value} onInput={(e) => onInput(e.currentTarget.value)} autocomplete={autocomplete} spellcheck={false} required minLength={minLength} aria-describedby={describedBy} />
        : <input ref={ref} id={id} class={cn(inputClass, 'pr-10')} type="password" value={value} onInput={(e) => onInput(e.currentTarget.value)} autocomplete={autocomplete} required minLength={minLength} aria-describedby={describedBy} />}
      <button type="button" class={buttonClass('ghost', 'icon-sm', 'absolute right-1 top-1/2 -translate-y-1/2')} aria-pressed={shown}
        aria-label={shown ? t('Hide password') : t('Show password')} title={shown ? t('Hide password') : t('Show password')} onClick={() => setShown(!shown)}>
        <Icon name={shown ? 'eye-off' : 'eye'} />
      </button>
    </span>
  )
}

/** Focuses the element when it appears and whenever `key` changes, which autofocus does not do for a field that
 * shows up after the first render, such as the code step of the sign-in or a field in a dialog. */
export function useFocusOnShow<T extends HTMLElement>(on: boolean | undefined, key?: unknown) {
  const ref = useRef<T>(null)
  useEffect(() => { if (on) ref.current?.focus() }, [on, key])
  return ref
}

/** The field for the code of an authenticator app, or for a recovery code when `recovery` is set. */
export function CodeInput({ id, value, onInput, recovery, autofocus, describedBy }: { id: string; value: string; onInput: (v: string) => void; recovery: boolean; autofocus?: boolean; describedBy?: string }) {
  const ref = useFocusOnShow<HTMLInputElement>(autofocus, recovery)
  return recovery
    ? <input ref={ref} id={id} class={cn(inputClass, 'font-mono tracking-wider')} value={value} onInput={(e) => onInput(e.currentTarget.value)} placeholder="ABCD-EFGH-IJKL-MNOP"
        autocomplete="off" spellcheck={false} required aria-describedby={describedBy} />
    : <input ref={ref} id={id} class={cn(inputClass, 'font-mono tracking-[0.3em]')} value={value} onInput={(e) => onInput(e.currentTarget.value)} placeholder="123456"
        inputMode="numeric" autocomplete="one-time-code" pattern="[0-9 ]*" maxLength={10} required aria-describedby={describedBy} />
}

export function Login({ onDone }: { onDone: () => void }) {
  const [name, setName] = useState('')
  const [pass, setPass] = useState('')
  // After the password, an account with two-step sign-in asks for the code of the app or a recovery code.
  const [needCode, setNeedCode] = useState(false)
  const [recovery, setRecovery] = useState(false)
  const [code, setCode] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<unknown>(null)
  const submit = async (e: Event) => {
    e.preventDefault()
    setBusy(true)
    setError(null)
    try {
      await api.login(name, pass, needCode ? code : undefined)
      onDone()
    } catch (err) {
      if (err instanceof ApiError && err.code === 'totp_required' && !needCode) {
        setNeedCode(true)
      } else {
        setError(err)
        if (needCode) setCode('')
      }
    } finally {
      setBusy(false)
    }
  }
  const back = () => {
    setNeedCode(false)
    setRecovery(false)
    setCode('')
    setPass('')
    setError(null)
  }
  if (needCode) {
    return (
      <AuthFrame title={t('Two-step sign-in')}
        intro={recovery ? t('Type one of your recovery codes. Each code works once.') : t('Open your authenticator app and type the code it shows for Smokeping-ng.')}>
        <form class="space-y-4" onSubmit={submit}>
          <div class={label}>
            <label for="login-code">{recovery ? t('Recovery code') : t('Code from the app')}</label>
            <CodeInput id="login-code" value={code} onInput={setCode} recovery={recovery} autofocus />
          </div>
          <Alert error={error} />
          <Button type="submit" variant="default" class="w-full" disabled={busy}>{busy ? t('Signing in…') : t('Sign in')}</Button>
          <div class="flex flex-wrap justify-between gap-2 text-[13px]">
            <button type="button" class="text-muted-foreground underline-offset-4 hover:text-foreground hover:underline" onClick={back}>{t('Back to the password')}</button>
            <button type="button" class="text-brand underline-offset-4 hover:underline" onClick={() => { setRecovery(!recovery); setCode(''); setError(null) }}>
              {recovery ? t('Use the app instead') : t('Use a recovery code')}
            </button>
          </div>
        </form>
      </AuthFrame>
    )
  }
  return (
    <AuthFrame title={t('Sign in')} intro={t('Use the account of your administrator.')}>
      <form class="space-y-4" onSubmit={submit}>
        <label class={label}>{t('User name')}<input class={inputClass} value={name} onInput={(e) => setName(e.currentTarget.value)} autocomplete="username" required autofocus /></label>
        <div class={label}><label for="login-password">{t('Password')}</label><Password id="login-password" value={pass} onInput={setPass} autocomplete="current-password" /></div>
        <Alert error={error} />
        <Button type="submit" variant="default" class="w-full" disabled={busy}>{busy ? t('Signing in…') : t('Sign in')}</Button>
      </form>
    </AuthFrame>
  )
}

export function Setup({ onDone, minPassword = 0 }: { onDone: () => void; minPassword?: number }) {
  const [code, setCode] = useState('')
  const [name, setName] = useState('admin')
  const [pass, setPass] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<unknown>(null)
  const submit = async (e: Event) => {
    e.preventDefault()
    setBusy(true)
    setError(null)
    try {
      await api.setup(code.trim(), name.trim(), pass)
      onDone()
    } catch (err) {
      setError(err)
    } finally {
      setBusy(false)
    }
  }
  return (
    <AuthFrame
      title={t('Set up Smokeping-ng')}
      intro={t('Create the first administrator account. The setup code is printed in the server log when the server starts, and spng setup-code shows it again.')}
    >
      <form class="space-y-4" onSubmit={submit}>
        <label class={label}>{t('Setup code')}<input class={cn(inputClass, 'font-mono tracking-wider')} value={code} onInput={(e) => setCode(e.currentTarget.value)} placeholder="ABCD-EFGH-IJKL-MNOP" autocomplete="off" spellcheck={false} required autofocus /></label>
        <label class={label}>{t('User name')}<input class={inputClass} value={name} onInput={(e) => setName(e.currentTarget.value)} autocomplete="username" required /></label>
        <div class={label}><label for="setup-password">{t('Password')}</label><Password id="setup-password" value={pass} onInput={setPass} autocomplete="new-password" minLength={minPassword || undefined} describedBy={minPassword ? 'password-rule' : undefined} /></div>
        {minPassword > 0 && <p id="password-rule" class="-mt-2 text-xs text-muted-foreground">{t('At least {n} characters. A sentence of a few words is easy to remember.', { n: minPassword })}</p>}
        <Alert error={error} />
        <Button type="submit" variant="default" class="w-full" disabled={busy}>{busy ? t('Creating account…') : t('Create account')}</Button>
      </form>
    </AuthFrame>
  )
}
