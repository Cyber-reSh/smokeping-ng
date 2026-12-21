import type { Path, PathGroup, PathSelection } from '../api'
import { t } from '../i18n'

interface Props {
  /** The own choice; null follows what holds above. */
  value: PathSelection | null
  onChange: (next: PathSelection | null) => void
  paths: Path[]
  groups: PathGroup[]
  /** The text of the tick that follows the choice above, for example "Use the paths of the host". */
  followLabel: string
  /** The choice that holds above, shown greyed while following. */
  inherited: PathSelection
  legend?: string
}

const toggled = (list: number[], id: number) => (list.includes(id) ? list.filter((x) => x !== id) : [...list, id].sort((a, b) => a - b))

/** The paths and groups a check measures over, as ticks. A group brings every path in it, later ones as well. */
export function PlacePicker({ value, onChange, paths, groups, followLabel, inherited, legend }: Props) {
  const following = value === null
  const shown = value ?? inherited
  const row = 'flex items-center gap-2.5 rounded-md border px-3 py-2 text-sm has-[:disabled]:opacity-60 hover:bg-hover'
  const box = 'size-4 accent-[var(--brand)]'
  return (
    <fieldset class="space-y-2">
      <legend class="text-sm font-medium">{legend ?? t('Measured from')}</legend>
      <p class="text-xs text-muted-foreground">{t('Each ticked place measures the host on its own and gets its own line in the graph.')}</p>
      <label class="flex items-center gap-2.5 py-1 text-sm">
        <input type="checkbox" class={box} checked={following} onChange={() => onChange(following ? { paths: [...inherited.paths], groups: [...inherited.groups] } : null)} />
        {followLabel}
      </label>
      <ul class="grid gap-2 sm:grid-cols-2">
        {paths.map((p) => (
          <li key={`p${p.id}`}>
            <label class={row}>
              <input type="checkbox" class={box} disabled={following} checked={shown.paths.includes(p.id)} onChange={() => onChange({ ...shown, paths: toggled(shown.paths, p.id) })} />
              {p.name}
              {p.sourceAddress && <span class="text-xs text-muted-foreground"> {t('from {address}', { address: p.sourceAddress })}</span>}
            </label>
          </li>
        ))}
        {groups.map((g) => (
          <li key={`g${g.id}`}>
            <label class={row}>
              <input type="checkbox" class={box} disabled={following} checked={shown.groups.includes(g.id)} onChange={() => onChange({ ...shown, groups: toggled(shown.groups, g.id) })} />
              {t('Group {name}', { name: g.name })}
              <span class="text-xs text-muted-foreground"> {t('{count} places', { count: g.members.length })}</span>
            </label>
          </li>
        ))}
      </ul>
    </fieldset>
  )
}
