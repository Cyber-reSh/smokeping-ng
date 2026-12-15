import { useEffect, useState } from 'preact/hooks'
import { api, type Check, type SettingItem, type Target } from '../api'
import { FALLBACK_CERT_WARN_DAYS } from '../defaults'
import { t } from '../i18n'
import { useApp } from '../state'
import { CheckCard } from './CheckCard'
import { CheckForm } from './CheckForm'

interface Props {
  target: Target
  /** The check that has the big graph. */
  selectedId: number | undefined
  /** The range of the small graphs, in epoch milliseconds. */
  from: number
  to: number
  onSelect: (id: number) => void
}

/** The checks of a host as cards, with the form to add or edit one. */
export function Checks({ target, selectedId, from, to, onSelect }: Props) {
  const app = useApp()
  const checks = app.checks.filter((c) => c.targetId === target.id)
  const [editing, setEditing] = useState<Check | 'new' | null>(null)
  const [globals, setGlobals] = useState<SettingItem[]>([])
  useEffect(() => { api.settings().then((r) => setGlobals(r.settings)).catch(() => setGlobals([])) }, [])

  const warn = Number(globals.find((i) => i.key === 'probe.http.cert_warn_days')?.value)
  const certWarnDays = Number.isFinite(warn) && warn > 0 ? warn : FALLBACK_CERT_WARN_DAYS
  const close = () => setEditing(null)
  return (
    <section class="checks" aria-label={t('Checks')}>
      {editing && <CheckForm key={editing === 'new' ? 'new' : editing.id} target={target} check={editing === 'new' ? undefined : editing} globals={globals} onClose={close} />}
      <div class="check-cards">
        {checks.map((c) => (
          <CheckCard
            key={c.id}
            check={c}
            target={target}
            from={from}
            to={to}
            selected={c.id === selectedId}
            certWarnDays={certWarnDays}
            onSelect={() => onSelect(c.id)}
            onEdit={() => setEditing(c)}
          />
        ))}
      </div>
      {editing === null && <div class="actions"><button type="button" onClick={() => setEditing('new')}>{t('Add check')}</button></div>}
    </section>
  )
}
