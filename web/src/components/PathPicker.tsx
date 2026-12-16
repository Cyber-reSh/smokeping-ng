import type { Path, PathGroup, PathSelection } from '../api'
import { t } from '../i18n'

interface Props {
  value: PathSelection
  onChange: (next: PathSelection) => void
  paths: Path[]
  groups: PathGroup[]
}

const toggled = (list: number[], id: number) => (list.includes(id) ? list.filter((x) => x !== id) : [...list, id].sort((a, b) => a - b))

/** The paths and groups a check measures over, as ticks. A group brings every path in it, later ones as well. */
export function PathPicker({ value, onChange, paths, groups }: Props) {
  return (
    <fieldset class="path-picker wide">
      <legend>{t('Paths')}</legend>
      <p class="muted small">{t('Each ticked path measures the host on its own and gets its own line in the graph.')}</p>
      <ul class="tick-list">
        {paths.map((p) => (
          <li key={`p${p.id}`}>
            <label>
              <input type="checkbox" checked={value.paths.includes(p.id)} onChange={() => onChange({ ...value, paths: toggled(value.paths, p.id) })} />
              {p.name}
              {p.sourceAddress && <span class="muted small"> {t('from {address}', { address: p.sourceAddress })}</span>}
            </label>
          </li>
        ))}
        {groups.map((g) => (
          <li key={`g${g.id}`}>
            <label>
              <input type="checkbox" checked={value.groups.includes(g.id)} onChange={() => onChange({ ...value, groups: toggled(value.groups, g.id) })} />
              {t('Group {name}', { name: g.name })}
              <span class="muted small"> {t('{count} paths', { count: g.members.length })}</span>
            </label>
          </li>
        ))}
      </ul>
    </fieldset>
  )
}
