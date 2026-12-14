import type { ActiveAlert, Check, Target } from '../api'
import { linkClick } from '../router'
import { t } from '../i18n'

interface Props {
  targets: Target[]
  checks: Check[]
  alarms?: ActiveAlert[]
  selected: number
}

/** Folders and hosts as a nested list. A host with a failing check carries a marker. */
export function Tree({ targets, checks, alarms = [], selected }: Props) {
  const children = new Map<number, Target[]>()
  for (const x of targets) children.set(x.parentId, [...(children.get(x.parentId) ?? []), x])
  const failing = new Set(checks.filter((c) => c.lastError).map((c) => c.targetId))
  // A host with an alarm and every folder above it carry a marker.
  const byId = new Map(targets.map((x) => [x.id, x]))
  const alarming = new Set<number>()
  for (const a of alarms) for (let cur = byId.get(a.targetId); cur; cur = cur.parentId ? byId.get(cur.parentId) : undefined) alarming.add(cur.id)
  const marker = (id: number) => alarming.has(id) && <span class="badge badge-bad" role="img" aria-label={t('Alarm active')}>!</span>
  const render = (parent: number) => {
    const items = (children.get(parent) ?? []).slice().sort((a, b) => (a.kind === b.kind ? a.name.localeCompare(b.name) : a.kind === 'folder' ? -1 : 1))
    if (items.length === 0) return null
    return (
      <ul class="tree">
        {items.map((x) =>
          x.kind === 'folder' ? (
            <li key={x.id}>
              <details open>
                <summary>
                  <a href={`/targets/${x.id}`} onClick={linkClick} aria-current={selected === x.id ? 'page' : undefined}>{x.name}</a>
                  {marker(x.id)}
                </summary>
                {render(x.id)}
              </details>
            </li>
          ) : (
            <li key={x.id}>
              <a href={`/targets/${x.id}`} onClick={linkClick} class="host" aria-current={selected === x.id ? 'page' : undefined}>
                <span class={`dot ${failing.has(x.id) ? 'dot-bad' : 'dot-ok'}`} role="img" aria-label={failing.has(x.id) ? t('Check reports a problem') : t('Check runs')} />
                {x.name}
                {marker(x.id)}
              </a>
            </li>
          ),
        )}
      </ul>
    )
  }
  if (targets.length === 0) return <p class="muted tree-empty">{t('Nothing is monitored yet.')}</p>
  return <nav aria-label={t('Monitored endpoints')}>{render(0)}</nav>
}
