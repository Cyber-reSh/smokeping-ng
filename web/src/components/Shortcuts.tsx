import { t } from '../i18n'
import { Kbd } from '../ui/Controls'
import { Dialog } from '../ui/Dialog'

/** Lists the keys of the interface. */
export function Shortcuts({ onClose }: { onClose: () => void }) {
  const groups: Array<[string, Array<[string[], string]>]> = [
    [t('Everywhere'), [[['Ctrl', 'K'], t('Search hosts, folders, pages and actions')], [['/'], t('Search, when no field has the focus')], [['?'], t('Show this list')]]],
    [t('In the tree'), [[['↑', '↓'], t('Move between rows')], [['←', '→'], t('Fold and unfold a folder')], [['↵'], t('Open the row')]]],
    [t('On a graph'), [[['←', '→'], t('Move the range earlier or later')], [['+', '−'], t('Zoom in and out')], [['0'], t('Back to the chosen range')]]],
  ]
  return (
    <Dialog title={t('Keyboard shortcuts')} onClose={onClose}>
      <div class="space-y-5">
        {groups.map(([title, rows]) => (
          <section key={title}>
            <h3 class="mb-2 text-xs font-medium text-muted-foreground">{title}</h3>
            <dl class="divide-y rounded-lg border">
              {rows.map(([keys, text]) => (
                <div key={text} class="flex items-center gap-3 px-3 py-2">
                  <dt class="flex gap-1">{keys.map((k) => <Kbd key={k}>{k}</Kbd>)}</dt>
                  <dd class="text-[13px]">{text}</dd>
                </div>
              ))}
            </dl>
          </section>
        ))}
      </div>
    </Dialog>
  )
}
