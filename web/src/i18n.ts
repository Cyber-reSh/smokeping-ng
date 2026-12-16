// The English text is the key. A translation only needs an entry in `dictionaries` for its language;
// anything missing falls back to the English text, so partial translations work.
const dictionaries: Record<string, Record<string, string>> = {
  en: {},
}

let language = 'en'

export function setLanguage(code: string): void {
  language = dictionaries[code] ? code : 'en'
  document.documentElement.lang = language
}

/** Returns the text in the current language; `{name}` placeholders are replaced from `vars`. */
/** Picks the text for one or for many, then fills it in like t(): tn(n, '{n} host', '{n} hosts', { n }). */
export function tn(count: number, one: string, many: string, vars?: Record<string, string | number>): string {
  return t(count === 1 ? one : many, vars)
}

export function t(text: string, vars?: Record<string, string | number>): string {
  const base = dictionaries[language]?.[text] ?? text
  if (!vars) return base
  return base.replace(/\{(\w+)\}/g, (m, name: string) => (name in vars ? String(vars[name]) : m))
}
