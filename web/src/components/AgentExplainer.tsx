import { t } from '../i18n'
import { Icon, type IconName } from './Icon'

function Place({ icon, title, text }: { icon: IconName; title: string; text: string }) {
  return (
    <div class="flex-1 rounded-lg border bg-background p-3">
      <p class="flex items-center gap-2 font-medium"><Icon name={icon} />{title}</p>
      <p class="mt-1 text-xs text-muted-foreground">{text}</p>
    </div>
  )
}

/** The arrow between two places: what goes which way. It points down on narrow screens. */
function Arrow({ text, back }: { text: string; back?: boolean }) {
  return (
    <p class="flex items-center justify-center gap-1.5 text-xs text-muted-foreground md:w-32 md:flex-col md:text-center">
      <span class={back ? 'inline-flex -rotate-90 md:rotate-0' : 'inline-flex rotate-90 md:rotate-0'} aria-hidden="true"><Icon name={back ? 'earlier' : 'later'} /></span>
      {text}
    </p>
  )
}

/** A picture of who does what: the server and the agent measure the same hosts from two places. */
export function AgentExplainer({ open }: { open: boolean }) {
  return (
    <details class="rounded-xl border bg-card p-4 shadow-xs" open={open}>
      <summary class="cursor-pointer text-sm font-semibold">{t('How agents work')}</summary>
      <div class="mt-4 space-y-3">
        <p class="max-w-prose text-muted-foreground">
          {t('An agent is a second measuring point: the same program, running on a machine at another place. Other tools call it a satellite or slave. It shows whether a problem is at the host itself or only on the way from one place.')}
        </p>
        <div class="flex flex-col gap-2 md:flex-row md:items-stretch">
          <Place icon="overview" title={t('This server')} text={t('Keeps everything, draws the graphs and measures from here.')} />
          <Arrow text={t('measures')} />
          <Place icon="monitor" title={t('Your hosts')} text={t('Routers, websites, servers: the things you watch.')} />
          <Arrow text={t('measures')} back />
          <Place icon="paths" title={t('Agent')} text={t('For example in your office or at a customer.')} />
        </div>
        <p class="max-w-prose text-xs text-muted-foreground">
          {t('The agent connects to this server over HTTPS, fetches its list of checks and sends the results back. The other machine needs no open port, no database and no web interface.')}
        </p>
      </div>
    </details>
  )
}
