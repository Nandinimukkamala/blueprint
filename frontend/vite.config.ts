/// <reference types="vitest/config" />
import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

// The dev server proxies /api to the Go API (API_PORT from the root .env, default 18080).
export default defineConfig({
  plugins: [react()],
  server: { proxy: { '/api': `http://127.0.0.1:${process.env.API_PORT ?? '18080'}` } },
  build: { chunkSizeWarningLimit: 2000 },
  test: { exclude: ['e2e/**', 'node_modules/**'], environment: 'jsdom', globals: true, setupFiles: ['./src/test/setup.ts'] },
})
