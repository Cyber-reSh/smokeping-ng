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
export function PathPicker({ value, onChange, paths, groups, followLabel, inherited, legend }: Props) {
  const following = value === null
  const shown = value ?? inherited
  return (
    <fieldset class="path-picker wide">
      <legend>{legend ?? t('Paths')}</legend>
      <p class="muted small">{t('Each ticked path measures the host on its own and gets its own line in the graph.')}</p>
      <label class="follow">
        <input type="checkbox" checked={following} onChange={() => onChange(following ? { paths: [...inherited.paths], groups: [...inherited.groups] } : null)} />
        {followLabel}
      </label>
      <ul class="tick-list">
        {paths.map((p) => (
          <li key={`p${p.id}`}>
            <label>
              <input type="checkbox" disabled={following} checked={shown.paths.includes(p.id)} onChange={() => onChange({ ...shown, paths: toggled(shown.paths, p.id) })} />
              {p.name}
              {p.sourceAddress && <span class="muted small"> {t('from {address}', { address: p.sourceAddress })}</span>}
            </label>
          </li>
        ))}
        {groups.map((g) => (
          <li key={`g${g.id}`}>
            <label>
              <input type="checkbox" disabled={following} checked={shown.groups.includes(g.id)} onChange={() => onChange({ ...shown, groups: toggled(shown.groups, g.id) })} />
              {t('Group {name}', { name: g.name })}
              <span class="muted small"> {t('{count} paths', { count: g.members.length })}</span>
            </label>
          </li>
        ))}
      </ul>
    </fieldset>
  )
}
