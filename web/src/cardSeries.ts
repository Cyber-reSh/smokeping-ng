// The small graphs of the cards ask here. Cards that ask in the same moment share one request, so a page with
// many cards costs the server one answer per group of cards.
import { api, type CardSeries } from './api'
import { CARD_GRAPH_POINTS, CARD_SERIES_COLLECT_MS, CARD_SERIES_PER_REQUEST } from './defaults'

interface Waiter { resolve: (s: CardSeries | null) => void; reject: (e: unknown) => void }

/** The cards that wait for the next request, by the length of their range in hours and by check. */
const waiting = new Map<number, Map<number, Waiter[]>>()
let timer: ReturnType<typeof setTimeout> | undefined

function send() {
  timer = undefined
  const groups = [...waiting]
  waiting.clear()
  const to = Date.now()
  for (const [hours, checks] of groups) {
    const ids = [...checks.keys()]
    for (let i = 0; i < ids.length; i += CARD_SERIES_PER_REQUEST) {
      const part = ids.slice(i, i + CARD_SERIES_PER_REQUEST)
      const each = (fn: (w: Waiter, id: number) => void) => part.forEach((id) => checks.get(id)!.forEach((w) => fn(w, id)))
      api.seriesMany(part, new Date(to - hours * 3600e3).toISOString(), new Date(to).toISOString(), CARD_GRAPH_POINTS)
        .then((r) => {
          const byCheck = new Map(r.series.map((s) => [s.checkId, s]))
          // A check the server no longer knows has no graph.
          each((w, id) => w.resolve(byCheck.get(id) ?? null))
        })
        .catch((e) => each((w) => w.reject(e)))
    }
  }
}

/** The measurements of a check over the last hours, for the small graph of a card. */
export function cardSeries(checkId: number, hours: number): Promise<CardSeries | null> {
  return new Promise((resolve, reject) => {
    let checks = waiting.get(hours)
    if (!checks) waiting.set(hours, (checks = new Map()))
    const list = checks.get(checkId)
    if (list) list.push({ resolve, reject })
    else checks.set(checkId, [{ resolve, reject }])
    timer ??= setTimeout(send, CARD_SERIES_COLLECT_MS)
  })
}
