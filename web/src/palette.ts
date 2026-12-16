// Ranks entries of the command palette for what was typed. A whole word start counts most, then text inside a
// word, then letters that appear in order (so "gdns" finds "Google DNS"). The hint, such as an address, counts half.

export interface Rankable { text: string; hint?: string }

function score(query: string, text: string): number {
  const s = text.toLowerCase()
  if (!s) return 0
  const at = s.indexOf(query)
  if (at === 0 || (at > 0 && /[\s\-_.(/]/.test(s[at - 1]!))) return 100 - Math.min(at, 20)
  if (at > 0) return 60 - Math.min(at, 20)
  // letters in order; each one that starts a word earns a little
  let i = 0
  let bonus = 0
  for (let j = 0; j < s.length && i < query.length; j++) {
    if (s[j] !== query[i]) continue
    if (j === 0 || /[\s\-_.(/]/.test(s[j - 1]!)) bonus += 4
    i++
  }
  return i === query.length ? 20 + bonus : 0
}

/** The items that match, best first; for an empty query all of them in their order. */
export function rankItems<T extends Rankable>(query: string, items: T[]): T[] {
  const q = query.trim().toLowerCase()
  if (!q) return items
  return items
    .map((item, index) => ({ item, index, s: Math.max(score(q, item.text), score(q, item.hint ?? '') / 2) }))
    .filter((x) => x.s > 0)
    .sort((a, b) => b.s - a.s || a.index - b.index)
    .map((x) => x.item)
}
