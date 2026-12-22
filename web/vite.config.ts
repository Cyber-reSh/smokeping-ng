import { defineConfig } from 'vitest/config'
import preact from '@preact/preset-vite'
import tailwindcss from '@tailwindcss/vite'

// The Go server serves web/dist; during development Vite proxies the API to a running spng.
export default defineConfig({
  plugins: [preact(), tailwindcss()],
  build: { outDir: 'dist', emptyOutDir: false, sourcemap: false },
  server: { proxy: { '/api': 'http://127.0.0.1:8080', '/healthz': 'http://127.0.0.1:8080' } },
  test: { environment: 'jsdom', include: ['src/**/*.test.{ts,tsx}'], globals: false, setupFiles: ['src/test-setup.ts'] },
})
