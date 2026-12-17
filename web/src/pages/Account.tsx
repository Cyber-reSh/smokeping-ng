import { useEffect, useState } from 'preact/hooks'
import { api, type TotpSetup, type TwoFactor } from '../api'
import { Alert } from '../components/Alert'
import { Icon } from '../components/Icon'
import { t, tn } from '../i18n'
import { useApp } from '../state'
import { Button } from '../ui/Button'
import { Badge, Card, Skeleton } from '../ui/Controls'
import { Dialog } from '../ui/Dialog'
import { CopyField, toast } from '../ui/Feedback'
import { Page, PageHeader, SectionTitle } from '../ui/Page'
import { CodeInput, Password } from './Auth'

const label = 'grid gap-1.5 text-sm font-medium'

/** The recovery codes, shown once, with copy and download. */
function RecoveryCodes({ codes, account }: { codes: string[]; account: string }) {
  const download = () => {
    const text = `${t('Recovery codes of Smokeping-ng for {name}. Each code signs in once without the authenticator app.', { name: account })}\n\n${codes.join('\n')}\n`
    const url = URL.createObjectURL(new Blob([text], { type: 'text/plain' }))
    const a = document.createElement('a')
    a.href = url
    a.download = 'smokeping-ng-recovery-codes.txt'
    a.click()
    URL.revokeObjectURL(url)
  }
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(codes.join('\n'))
      toast(t('{what} is copied.', { what: t('Recovery codes') }), { kind: 'ok' })
    } catch {
      toast(t('The browser did not allow copying.'), { detail: t('Use the download, or select the codes and press Ctrl C.') })
    }
  }
  return (
    <div class="space-y-3">
      <Alert kind="warning" error={t('Keep these codes in a safe place, for example in a password manager. They are shown only now.')} />
      <ul class="grid grid-cols-2 gap-x-4 gap-y-1 rounded-lg border bg-muted/40 p-3 font-mono text-sm" aria-label={t('Recovery codes')}>
        {codes.map((c) => <li key={c}>{c}</li>)}
      </ul>
      <div class="flex flex-wrap gap-2">
        <Button onClick={() => void copy()}><Icon name="copy" />{t('Copy')}</Button>
        <Button onClick={download}><Icon name="download" />{t('Download as text file')}</Button>
      </div>
    </div>
  )
}

type SetupStep = { step: 'password' } | { step: 'scan'; setup: TotpSetup } | { step: 'codes'; codes: string[] }

/** Sets up an authenticator app: password, QR code with the first code, then the recovery codes. */
function SetupDialog({ account, onClose, onChanged }: { account: string; onClose: () => void; onChanged: () => void }) {
  const [state, setState] = useState<SetupStep>({ step: 'password' })
  const [password, setPassword] = useState('')
  const [code, setCode] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<unknown>(null)
  const run = async (fn: () => Promise<void>) => {
    setBusy(true)
    setError(null)
    try {
      await fn()
    } catch (err) {
      setError(err)
    } finally {
      setBusy(false)
    }
  }
  if (state.step === 'password') {
    return (
      <Dialog title={t('Set up an authenticator app')} description={t('Confirm your password first.')} onClose={onClose}
        onSubmit={() => void run(async () => setState({ step: 'scan', setup: (await api.totpSetup(password)).setup }))}
        footer={<><Button onClick={onClose}>{t('Cancel')}</Button><Button type="submit" variant="default" disabled={busy}>{busy ? t('Checking…') : t('Continue')}</Button></>}>
        <div class="space-y-4">
          <div class={label}><label for="totp-password">{t('Password')}</label><Password id="totp-password" value={password} onInput={setPassword} autocomplete="current-password" autofocus /></div>
          <Alert error={error} />
        </div>
      </Dialog>
    )
  }
  if (state.step === 'scan') {
    const s = state.setup
    return (
      <Dialog title={t('Scan the QR code')} onClose={onClose}
        description={t('Scan it with an authenticator app such as Aegis, 2FAS, Google Authenticator or the one of your password manager, then type the first code the app shows.')}
        onSubmit={() => void run(async () => {
          const { recoveryCodes } = await api.totpEnable(code)
          onChanged()
          setState({ step: 'codes', codes: recoveryCodes })
        })}
        footer={<><Button onClick={onClose}>{t('Cancel')}</Button><Button type="submit" variant="default" disabled={busy}>{busy ? t('Checking…') : t('Turn on')}</Button></>}>
        <div class="space-y-4">
          <img src={s.qr} alt={t('QR code for the authenticator app')} class="mx-auto size-48 rounded-lg border bg-white p-1" width={192} height={192} />
          <details class="text-[13px]">
            <summary class="cursor-pointer text-muted-foreground hover:text-foreground">{t('Cannot scan? Type the key instead')}</summary>
            <div class="mt-3 space-y-2">
              <CopyField label={t('Key')} value={s.secret} />
              <p class="text-xs text-muted-foreground">{t('Time-based, {digits} digits, a new code every {period} seconds, {algorithm}.', { digits: s.digits, period: s.period, algorithm: s.algorithm })}</p>
            </div>
          </details>
          <div class={label}><label for="totp-first">{t('First code from the app')}</label><CodeInput id="totp-first" value={code} onInput={setCode} recovery={false} autofocus /></div>
          <Alert error={error} />
        </div>
      </Dialog>
    )
  }
  return (
    <Dialog title={t('Two-step sign-in is on')} description={t('From now on, signing in needs the password and a code from the app. Other sessions of this account were signed out.')}
      onClose={onClose} footer={<Button variant="default" onClick={onClose}>{t('Done')}</Button>}>
      <RecoveryCodes codes={state.codes} account={account} />
    </Dialog>
  )
}

/** Asks for the password and a code before two-step sign-in is turned off or the recovery codes are replaced. */
function ConfirmDialog({ action, account, onClose, onChanged }: { action: 'disable' | 'codes'; account: string; onClose: () => void; onChanged: () => void }) {
  const [password, setPassword] = useState('')
  const [code, setCode] = useState('')
  const [recovery, setRecovery] = useState(false)
  const [codes, setCodes] = useState<string[] | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<unknown>(null)
  const submit = async () => {
    setBusy(true)
    setError(null)
    try {
      if (action === 'disable') {
        await api.totpDisable(password, code)
        toast(t('Two-step sign-in is off.'), { kind: 'ok' })
        onChanged()
        onClose()
      } else {
        setCodes((await api.totpRecoveryCodes(password, code)).recoveryCodes)
        onChanged()
      }
    } catch (err) {
      setError(err)
      setCode('')
    } finally {
      setBusy(false)
    }
  }
  if (codes) {
    return (
      <Dialog title={t('New recovery codes')} description={t('The old codes no longer work.')} onClose={onClose}
        footer={<Button variant="default" onClick={onClose}>{t('Done')}</Button>}>
        <RecoveryCodes codes={codes} account={account} />
      </Dialog>
    )
  }
  const disable = action === 'disable'
  return (
    <Dialog title={disable ? t('Turn off two-step sign-in') : t('Create new recovery codes')}
      description={disable ? t('Afterwards the password alone signs in. Confirm with the password and a code.') : t('The current codes stop working. Confirm with the password and a code.')}
      onClose={onClose} onSubmit={() => void submit()}
      footer={<><Button onClick={onClose}>{t('Cancel')}</Button>
        <Button type="submit" variant={disable ? 'destructive' : 'default'} disabled={busy}>{busy ? t('Checking…') : disable ? t('Turn off') : t('Create codes')}</Button></>}>
      <div class="space-y-4">
        <div class={label}><label for="confirm-password">{t('Password')}</label><Password id="confirm-password" value={password} onInput={setPassword} autocomplete="current-password" autofocus /></div>
        <div class={label}>
          <label for="confirm-code">{recovery ? t('Recovery code') : t('Code from the app')}</label>
          <CodeInput id="confirm-code" value={code} onInput={setCode} recovery={recovery} />
        </div>
        <button type="button" class="text-[13px] text-brand underline-offset-4 hover:underline" onClick={() => { setRecovery(!recovery); setCode('') }}>
          {recovery ? t('Use the app instead') : t('Use a recovery code')}
        </button>
        <Alert error={error} />
      </div>
    </Dialog>
  )
}

/** The own account: two-step sign-in with an authenticator app (TOTP). */
export function Account() {
  const { user } = useApp()
  const [state, setState] = useState<TwoFactor | null>(null)
  const [error, setError] = useState<unknown>(null)
  const [open, setOpen] = useState<'setup' | 'disable' | 'codes' | null>(null)
  const load = async () => {
    try {
      setState((await api.totp()).totp)
      setError(null)
    } catch (err) {
      setError(err)
    }
  }
  useEffect(() => { void load() }, [])

  return (
    <Page>
      <PageHeader title={t('Account')} description={t('Sign-in of {name}.', { name: user.name })} />
      <div class="max-w-2xl space-y-4">
        <Alert error={error} />
        <section aria-labelledby="totp-title">
          <SectionTitle id="totp-title">{t('Two-step sign-in')}</SectionTitle>
          <Card class="space-y-4 p-5">
            {!state && !error && <Skeleton class="h-16" />}
            {state && (
              <>
                <div class="flex flex-wrap items-center gap-3">
                  <Icon name="lock" class="size-5 text-muted-foreground" />
                  <p class="min-w-0 flex-1">
                    {state.enabled
                      ? t('Signing in needs the password and a code from your authenticator app.')
                      : t('Signing in needs the password only. With an authenticator app, a stolen password alone is no longer enough.')}
                  </p>
                  {state.enabled ? <Badge tone="ok">{t('On')}</Badge> : <Badge tone="neutral">{t('Off')}</Badge>}
                </div>
                {state.enabled && (
                  <p class="text-[13px] text-muted-foreground">
                    {tn(state.recoveryCodesLeft, '{n} unused recovery code left.', '{n} unused recovery codes left.', { n: state.recoveryCodesLeft })}
                    {' '}{t('App: {digits} digits every {period} seconds, {algorithm}.', { digits: state.digits ?? 6, period: state.period ?? 30, algorithm: state.algorithm ?? 'SHA1' })}
                  </p>
                )}
                {state.enabled && state.recoveryCodesLeft === 0 && (
                  <Alert kind="warning" error={t('No recovery codes are left. Create new ones, so that you can still sign in when the phone is lost.')} />
                )}
                <div class="flex flex-wrap gap-2">
                  {state.enabled
                    ? <>
                        <Button onClick={() => setOpen('codes')}>{t('New recovery codes')}</Button>
                        <Button variant="destructive" onClick={() => setOpen('disable')}>{t('Turn off')}</Button>
                      </>
                    : <Button variant="default" onClick={() => setOpen('setup')}>{t('Set up authenticator app')}</Button>}
                </div>
              </>
            )}
          </Card>
        </section>
      </div>
      {open === 'setup' && <SetupDialog account={user.name} onClose={() => setOpen(null)} onChanged={() => void load()} />}
      {(open === 'disable' || open === 'codes') && <ConfirmDialog action={open} account={user.name} onClose={() => setOpen(null)} onChanged={() => void load()} />}
    </Page>
  )
}
