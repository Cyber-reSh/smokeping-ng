// Writes a brotli file next to every script and style of the build. The server sends it to browsers that take brotli
// (internal/api/compress.go); the smallest setting is slow, so it runs once here and not in the server.
import { readFileSync, readdirSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import { brotliCompressSync, constants, gzipSync } from 'node:zlib'

const dir = join(process.argv[2] ?? 'dist', 'assets')
let plain = 0, gzip = 0, brotli = 0
for (const file of readdirSync(dir).filter((f) => /\.(?:js|css)$/.test(f))) {
  const raw = readFileSync(join(dir, file))
  const small = brotliCompressSync(raw, { params: {
    [constants.BROTLI_PARAM_MODE]: constants.BROTLI_MODE_TEXT,
    [constants.BROTLI_PARAM_QUALITY]: constants.BROTLI_MAX_QUALITY,
    [constants.BROTLI_PARAM_SIZE_HINT]: raw.length,
  } })
  writeFileSync(join(dir, `${file}.br`), small)
  plain += raw.length; gzip += gzipSync(raw).length; brotli += small.length
}
const kb = (n) => `${(n / 1024).toFixed(1)} KB`
console.log(`Scripts and styles: ${kb(plain)} plain, ${kb(gzip)} gzip, ${kb(brotli)} brotli`)
