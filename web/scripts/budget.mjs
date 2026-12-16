// Prüft nach dem Build die gepackte Größe von CSS und JavaScript gegen das Budget der Oberfläche.
// Die Grenzen kommen aus der Umgebung (SPNG_BUDGET_CSS_KB, SPNG_BUDGET_JS_KB) oder den Vorgaben unten.
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { gzipSync } from 'node:zlib'

const DEFAULT_CSS_KB = 35
const DEFAULT_JS_KB = 74

function limit(name, fallback) {
  const raw = process.env[name]
  if (raw === undefined || raw === '') return fallback
  const n = Number(raw)
  if (!Number.isFinite(n) || n <= 0) {
    console.error(`${name} must be a positive number of kilobytes, got "${raw}". Fix the variable or unset it to use ${fallback} KB.`)
    process.exit(2)
  }
  return n
}

const dir = process.argv[2] ?? 'dist'
const index = readFileSync(join(dir, 'index.html'), 'utf8')
// Es zählen nur die Dateien, die index.html lädt; ältere Builds können weitere Dateien in dist/assets hinterlassen.
const used = [...index.matchAll(/(?:src|href)="\/?(assets\/[^"]+\.(?:css|js))"/g)].map((m) => m[1])
const sums = { css: 0, js: 0 }
for (const file of used) {
  const kind = file.endsWith('.css') ? 'css' : 'js'
  sums[kind] += gzipSync(readFileSync(join(dir, file))).length / 1024
}
const caps = { css: limit('SPNG_BUDGET_CSS_KB', DEFAULT_CSS_KB), js: limit('SPNG_BUDGET_JS_KB', DEFAULT_JS_KB) }
let failed = false
for (const kind of ['css', 'js']) {
  const line = `${kind.toUpperCase()} ${sums[kind].toFixed(1)} KB gzipped, budget ${caps[kind]} KB`
  if (sums[kind] > caps[kind]) {
    failed = true
    console.error(`${line}: over budget. Remove unused code or raise SPNG_BUDGET_${kind.toUpperCase()}_KB if the growth is intended.`)
  } else console.log(line)
}
process.exit(failed ? 1 : 0)
