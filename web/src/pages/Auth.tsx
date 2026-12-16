import { useState } from 'preact/hooks'
import { api } from '../api'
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
function Password({ id, value, onInput, autocomplete, minLength, describedBy }: { id: string; value: string; onInput: (v: string) => void; autocomplete: 'current-password' | 'new-password'; minLength?: number; describedBy?: string }) {
  const [shown, setShown] = useState(false)
  return (
    <span class="relative block">
      {shown
        ? <input id={id} class={cn(inputClass, 'pr-10')} type="text" value={value} onInput={(e) => onInput(e.currentTarget.value)} autocomplete={autocomplete} spellcheck={false} required minLength={minLength} aria-describedby={describedBy} />
        : <input id={id} class={cn(inputClass, 'pr-10')} type="password" value={value} onInput={(e) => onInput(e.currentTarget.value)} autocomplete={autocomplete} required minLength={minLength} aria-describedby={describedBy} />}
      <button type="button" class={buttonClass('ghost', 'icon-sm', 'absolute right-1 top-1/2 -translate-y-1/2')} aria-pressed={shown}
        aria-label={shown ? t('Hide password') : t('Show password')} title={shown ? t('Hide password') : t('Show password')} onClick={() => setShown(!shown)}>
        <Icon name={shown ? 'eye-off' : 'eye'} />
      </button>
    </span>
  )
}

export function Login({ onDone }: { onDone: () => void }) {
  const [name, setName] = useState('')
  const [pass, setPass] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<unknown>(null)
  const submit = async (e: Event) => {
    e.preventDefault()
    setBusy(true)
    setError(null)
    try {
      await api.login(name, pass)
      onDone()
    } catch (err) {
      setError(err)
    } finally {
      setBusy(false)
    }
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
