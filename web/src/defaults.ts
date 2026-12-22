// Defaults of the web interface itself. Everything that changes how measuring or storing works
// is a server setting instead (see Settings in the interface).

/** Where the guides of the project live; pages link to single files below it. */
export const DOCS_URL = 'https://github.com/brightcolor/spng/blob/main/docs/'

/** Milliseconds the browser waits for an answer before it explains the delay. */
export const REQUEST_TIMEOUT_MS = 20_000

/** The time ranges offered above the graph. `hours` is the visible span. */
export const RANGES: Array<{ id: string; label: string; short: string; hours: number }> = [
  { id: '3h', label: '3 hours', short: '3 h', hours: 3 },
  { id: '30h', label: '30 hours', short: '30 h', hours: 30 },
  { id: '10d', label: '10 days', short: '10 d', hours: 240 },
  { id: '360d', label: '360 days', short: '360 d', hours: 8640 },
]

/** Share of a folder row at its top and bottom edge where a dragged item lands before or after it; between them it lands inside. */
export const DROP_EDGE_SHARE = 0.3

/** Screens up to this width (the sm breakpoint of Tailwind, 40rem) and windows up to this height (the `short`
 * variant of the theme, 30rem) get the compact graph toolbar, so the graph starts higher on the screen. */
export const NARROW_QUERY = '(max-width: 40rem), (max-height: 30rem)'

/** The shortest range the graph can zoom in to, in seconds. */
export const MIN_SPAN_SECONDS = 120

/** The longest range the graph shows, in hours: the longest preset. */
export const MAX_SPAN_HOURS = Math.max(...RANGES.map((r) => r.hours))

/** How much of the range the buttons and arrow keys move it: the buttons by half, the keys by a quarter. */
export const PAN_BUTTON_SHARE = 0.5
export const PAN_KEY_SHARE = 0.25

/** How much one step of the zoom buttons, the keys and the mouse wheel changes the range. */
export const ZOOM_FACTOR = 2
export const ZOOM_WHEEL_FACTOR = 1.25

/** Seconds between automatic reloads of the graph; 0 would switch refreshing off. */
export const GRAPH_REFRESH_SECONDS = 30

/** Used only when the server's setting graph.loss_color_steps cannot be read. */
export const FALLBACK_LOSS_STEPS = '0:#2fbf4a,0.05:#2f8fe0,0.15:#6a4fe0,0.4:#c040d0,1:#e03030'

/** Seconds between reloads of the list of endpoints. */
export const TARGETS_REFRESH_SECONDS = 30

/** Seconds between reloads of the page Satellites: the short one while a satellite has not connected yet. */
export const SATELLITE_WAIT_REFRESH_SECONDS = 5
export const SATELLITES_REFRESH_SECONDS = 30

/** Seconds between reloads of the alarms page. */
export const ALERTS_REFRESH_SECONDS = 30

/** How many active alarms the notice above every page names before it says "and more". */
export const ALARM_NOTICE_NAMES = 3

/** Examples of channel addresses, shown next to the form. The placeholders in capitals are replaced by the person. */
export const CHANNEL_EXAMPLES: Array<{ id: string; label: string; url: string }> = [
  { id: 'ntfy', label: 'ntfy', url: 'ntfy://ntfy.sh/MY-TOPIC' },
  { id: 'telegram', label: 'Telegram', url: 'telegram://BOT-TOKEN@telegram?chats=CHAT-ID' },
  { id: 'mattermost', label: 'Mattermost', url: 'mattermost://mattermost.example.org/WEBHOOK-TOKEN' },
  { id: 'mail', label: 'Email', url: 'smtp://USER:PASSWORD@mail.example.org:587/?from=spng@example.org&to=me@example.org' },
  { id: 'webhook', label: 'Webhook', url: 'generic+https://example.org/hook' },
  { id: 'gotify', label: 'Gotify', url: 'gotify://gotify.example.org/APP-TOKEN' },
]

/** Starting points offered when a rule is added. Loss is in percent, the median in milliseconds. */
export const ALERT_PRESETS: Array<{ id: string; label: string; metric: 'loss' | 'median'; raiseAbove: number; clearBelow: number }> = [
  { id: 'down', label: 'Host is down', metric: 'loss', raiseAbove: 99, clearBelow: 20 },
  { id: 'loss', label: 'Packet loss', metric: 'loss', raiseAbove: 20, clearBelow: 5 },
  { id: 'slow', label: 'Slow answers', metric: 'median', raiseAbove: 100, clearBelow: 80 },
]

/** How many hosts one comparison shows at most; more lines cannot be told apart. */
export const COMPARE_MAX_HOSTS = 8

/** Line colors of a comparison, in the order the hosts are chosen. Readable on light and on dark. */
export const COMPARE_COLORS = ['#3b82f6', '#f59e0b', '#10b981', '#ef4444', '#a855f7', '#06b6d4', '#ec4899', '#84cc16']

/** How long the upload of one file may take before the browser gives up. */
export const UPLOAD_TIMEOUT_MS = 120_000

/** How long the browser waits for a path trace: the answer comes when the trace is over. The server stops a trace
 *  after (trace.max_hops + 1) times trace.timeout_ms, so this stays above the longest trace the settings allow by default. */
export const TRACE_TIMEOUT_MS = 120_000

/** Used only when the server's setting probe.http.cert_warn_days cannot be read: a certificate that expires sooner is shown in the warning color. */
export const FALLBACK_CERT_WARN_DAYS = 14

/** Used only when the server's setting check.step_seconds cannot be read. */
export const FALLBACK_STEP_SECONDS = 30

/** Used only when the server's setting graph.default_range_hours cannot be read: the range of the small graphs on overviews. */
export const FALLBACK_OVERVIEW_HOURS = 3

/** How many hosts with problems the start page lists with a graph before it points to the folders. */
export const OVERVIEW_PROBLEMS_MAX = 20

/** How many hosts with problems a folder card names before it only counts the rest. */
export const FOLDER_CARD_PROBLEM_NAMES = 2

/** How long after the start page stands the other pages are fetched in the background, in milliseconds. */
export const PAGE_PRELOAD_DELAY_MS = 2000

/** How many points the small graph on the card of a check asks for. */
export const CARD_GRAPH_POINTS = 120

/** How many small graphs one request asks for; the server allows api.max_series_checks. More cards ask in several requests. */
export const CARD_SERIES_PER_REQUEST = 50

/** How long the cards that ask for their graph are collected before the request leaves, in milliseconds. */
export const CARD_SERIES_COLLECT_MS = 10

/** How far outside the screen a card already loads its graph, as a CSS margin. */
export const CARD_NEAR_SCREEN_MARGIN = '200px'

/** The kinds of check a host can have, in the order of the form. The words go through t(). */
export const CHECK_KINDS: Array<{ id: string; label: string }> = [
  { id: 'icmp', label: 'Ping' },
  { id: 'tcp', label: 'TCP port' },
  { id: 'http', label: 'Website (HTTP/HTTPS)' },
  { id: 'dns', label: 'DNS query' },
  { id: 'imap', label: 'Mail sign-in (IMAP)' },
  { id: 'jmap', label: 'Mail sign-in (JMAP)' },
  { id: 'pop3', label: 'Mail sign-in (POP3)' },
  { id: 'smtp', label: 'Mail sign-in (SMTP)' },
  { id: 'ftp', label: 'File transfer sign-in (FTP/FTPS)' },
  { id: 'ssh', label: 'Secure shell sign-in (SSH)' },
  { id: 'sftp', label: 'Secure file transfer sign-in (SFTP)' },
  { id: 'redis', label: 'Cache sign-in (Redis)' },
  { id: 'postgres', label: 'Database sign-in (PostgreSQL)' },
  { id: 'mysql', label: 'Database sign-in (MySQL, MariaDB)' },
  { id: 'ldap', label: 'Directory sign-in (LDAP, LDAPS)' },
  { id: 'ntp', label: 'Time server (NTP)' },
  { id: 'tls', label: 'TLS handshake and certificate' },
  { id: 'socket', label: 'Request and answer on a port (TCP/UDP)' },
]

/** The record types a DNS check can ask for (the server knows the same list). */
export const DNS_TYPES = ['A', 'AAAA', 'MX', 'TXT', 'CNAME', 'NS', 'SOA', 'SRV', 'PTR']

/** Starting points of the form for a web check. Every preset is a complete set of the http fields. */
export const CHECK_PRESETS: Array<{ id: string; label: string; fields: Record<string, string> }> = [
  { id: 'website', label: 'Website', fields: { scheme: 'https', method: 'GET' } },
  { id: 'api', label: 'API endpoint', fields: { scheme: 'https', method: 'GET', okStatus: '200' } },
  {
    id: 'mcp',
    label: 'MCP server',
    fields: {
      scheme: 'https',
      method: 'POST',
      headers: 'Content-Type: application/json\nAccept: application/json, text/event-stream',
      body: '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"smokeping-ng","version":"1"}}}',
      okStatus: '200',
      expectText: '"result"',
    },
  },
]

/** Seconds a toast that reports success or a note stays visible; error toasts stay until closed. */
export const TOAST_SECONDS = 5

/** Most entries the command palette lists per group. */
export const PALETTE_RESULTS = 8

/** Key in the browser storage that remembers which folders of the tree are folded. */
export const TREE_CLOSED_KEY = 'spng-tree-closed'

/** Key in the browser storage that remembers the chosen theme: light, dark or empty for the system. */
export const THEME_KEY = 'spng-theme'

/** The name of the product in the title of the browser tab, after the name of the page. */
export const PRODUCT_NAME = 'Smokeping-ng'

/** Below this width of the screen the hosts without a problem start as short rows on the start page; from it
 * on they start as cards with a graph. The choice made with the switch on the page wins over both. */
export const OVERVIEW_COMPACT_BELOW_PX = 640

/** Where the browser keeps the chosen view of the hosts without a problem ("graphs" or "compact"). */
export const OVERVIEW_VIEW_KEY = 'spng-overview-view'
