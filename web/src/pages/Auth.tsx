import { useState } from 'preact/hooks'
import { api } from '../api'
import { Alert } from '../components/Alert'
import { BrandMark } from '../components/Icon'
import { t } from '../i18n'

function AuthFrame({ title, intro, children }: { title: string; intro: string; children: preact.ComponentChildren }) {
  return (
    <main class="auth">
      <div class="auth-card">
        <h1 class="brand"><BrandMark />Smokeping-ng</h1>
        <h2>{title}</h2>
        <p class="muted">{intro}</p>
        {children}
      </div>
    </main>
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
      <form onSubmit={submit}>
        <label>{t('User name')}<input value={name} onInput={(e) => setName(e.currentTarget.value)} autocomplete="username" required autofocus /></label>
        <label>{t('Password')}<input type="password" value={pass} onInput={(e) => setPass(e.currentTarget.value)} autocomplete="current-password" required /></label>
        <Alert error={error} />
        <button class="primary" disabled={busy}>{busy ? t('Signing in…') : t('Sign in')}</button>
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
      <form onSubmit={submit}>
        <label>{t('Setup code')}<input value={code} onInput={(e) => setCode(e.currentTarget.value)} placeholder="ABCD-EFGH-IJKL-MNOP" autocomplete="off" spellcheck={false} required autofocus /></label>
        <label>{t('User name')}<input value={name} onInput={(e) => setName(e.currentTarget.value)} autocomplete="username" required /></label>
        <label>{t('Password')}<input type="password" value={pass} onInput={(e) => setPass(e.currentTarget.value)} autocomplete="new-password" required minLength={minPassword || undefined} aria-describedby={minPassword ? 'password-rule' : undefined} /></label>
        {minPassword > 0 && <p id="password-rule" class="muted small">{t('At least {n} characters. A sentence of a few words is easy to remember.', { n: minPassword })}</p>}
        <Alert error={error} />
        <button class="primary" disabled={busy}>{busy ? t('Creating account…') : t('Create account')}</button>
      </form>
    </AuthFrame>
  )
}
