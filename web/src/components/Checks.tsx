import { useEffect, useState } from 'preact/hooks'
import { api, type Check, type SettingItem, type Target } from '../api'
import { FALLBACK_CERT_WARN_DAYS } from '../defaults'
import { t } from '../i18n'
import { useApp } from '../state'
import { Button } from '../ui/Button'
import { CheckCard } from './CheckCard'
import { Icon } from './Icon'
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

/** The checks of a host as rows of one list, with the form to add or edit one. */
export function Checks({ target, selectedId, from, to, onSelect }: Props) {
  const app = useApp()
  const checks = app.checks.filter((c) => c.targetId === target.id)
  const [editing, setEditing] = useState<Check | 'new' | { clone: Check } | null>(null)
  const [globals, setGlobals] = useState<SettingItem[]>([])
  useEffect(() => { api.settings().then((r) => setGlobals(r.settings)).catch(() => setGlobals([])) }, [])

  const warn = Number(globals.find((i) => i.key === 'probe.http.cert_warn_days')?.value)
  const certWarnDays = Number.isFinite(warn) && warn > 0 ? warn : FALLBACK_CERT_WARN_DAYS
  const close = () => setEditing(null)
  return (
    <section class="space-y-3" aria-label={t('Checks')}>
      {editing === 'new' && <CheckForm key="new" target={target} globals={globals} onClose={close} />}
      {editing && editing !== 'new' && 'clone' in editing && <CheckForm key={`clone-${editing.clone.id}`} target={target} source={editing.clone} globals={globals} onClose={close} />}
      {editing && editing !== 'new' && !('clone' in editing) && <CheckForm key={editing.id} target={target} check={editing} globals={globals} onClose={close} />}
      {checks.length > 0 && <ul class="space-y-3">
        {checks.map((c) => (
          <li key={c.id}><CheckCard
            key={c.id}
            check={c}
            target={target}
            from={from}
            to={to}
            selected={c.id === selectedId}
            certWarnDays={certWarnDays}
            onSelect={() => onSelect(c.id)}
            onEdit={() => setEditing(c)}
            onClone={() => setEditing({ clone: c })}
          /></li>
        ))}
      </ul>}
      {editing === null && <Button variant="outline" onClick={() => setEditing('new')}><Icon name="plus" />{t('Add check')}</Button>}
    </section>
  )
}
