// Defaults of the web interface itself. Everything that changes how measuring or storing works
// is a server setting instead (see Settings in the interface).

/** Milliseconds the browser waits for an answer before it explains the delay. */
export const REQUEST_TIMEOUT_MS = 20_000

/** The time ranges offered above the graph. `hours` is the visible span. */
export const RANGES: Array<{ id: string; label: string; hours: number }> = [
  { id: '3h', label: '3 hours', hours: 3 },
  { id: '30h', label: '30 hours', hours: 30 },
  { id: '10d', label: '10 days', hours: 240 },
  { id: '360d', label: '360 days', hours: 8640 },
]

/** Seconds between automatic reloads of the graph; 0 would switch refreshing off. */
export const GRAPH_REFRESH_SECONDS = 30

/** Used only when the server's setting graph.loss_color_steps cannot be read. */
export const FALLBACK_LOSS_STEPS = '0:#2fbf4a,0.05:#2f8fe0,0.15:#6a4fe0,0.4:#c040d0,1:#e03030'

/** Seconds between reloads of the list of endpoints. */
export const TARGETS_REFRESH_SECONDS = 30
