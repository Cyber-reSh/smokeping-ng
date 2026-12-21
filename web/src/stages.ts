// The stages of one request: what they are called, what each one means and in which kinds they show.
import { t } from './i18n'

/** The stages in the order they happen. The server uses the same names. */
export const STAGE_ORDER = ['lookup', 'connect', 'tls', 'greeting', 'setup', 'login', 'work', 'transfer'] as const

/** The kinds whose time the server breaks down into stages. */
export const STAGE_KINDS = new Set(['tcp', 'http', 'imap', 'jmap', 'pop3', 'smtp', 'ftp', 'ssh', 'sftp', 'redis', 'postgres', 'mysql', 'ldap', 'ntp', 'tls', 'socket'])

/** The name of a stage as people read it, and a sentence that says what it covers. */
export function stageInfo(stage: string, kind = ''): { label: string; help: string } {
  switch (stage) {
    case 'lookup': return { label: t('Name lookup'), help: t('The name server turns the host name into an address. An address needs no lookup.') }
    case 'connect': return { label: t('Connection'), help: t('Opening the TCP connection: one round trip to the server and back.') }
    case 'tls': return { label: t('TLS handshake'), help: t('Agreeing on the encryption and checking the certificate.') }
    case 'greeting': return { label: t('Greeting'), help: t('The server sends its banner or greeting first.') }
    case 'setup': return { label: t('Protocol setup'), help: t('Capabilities, STARTTLS, the key exchange of SSH and the other steps before signing in.') }
    case 'login': return { label: t('Sign-in'), help: t('Signing in, until the server accepts or refuses.') }
    case 'work':
      if (kind === 'http') return { label: t('Server answer'), help: t('From sending the request until the answer header arrives: the time the server needs to respond.') }
      if (kind === 'socket') return { label: t('Server answer'), help: t('From sending the text until an answer with the expected text arrives.') }
      if (kind === 'ntp') return { label: t('Server answer'), help: t('From sending the request until the answer with the time of the server arrives.') }
      if (kind === 'sftp') return { label: t('SFTP start'), help: t('Opening the SFTP subsystem and waiting for the version of the server, and for the start folder when the check asks for it.') }
      return { label: t('After sign-in'), help: t('What the check does after signing in, for example opening the mailbox.') }
    case 'transfer': return { label: t('Download'), help: t('Reading the body of the answer.') }
  }
  return { label: stage, help: '' }
}

/** Puts the stages of a measurement in the order they happen. Unknown ones follow at the end. */
export function orderedStages(stages: string[]): string[] {
  const known = STAGE_ORDER.filter((s) => stages.includes(s))
  return [...known, ...stages.filter((s) => !(STAGE_ORDER as readonly string[]).includes(s))]
}

/** The colour of a stage: a custom property of the theme, so light and dark follow the page. */
export function stageColor(stage: string): string {
  return `var(--stage-${(STAGE_ORDER as readonly string[]).includes(stage) ? stage : 'work'})`
}
