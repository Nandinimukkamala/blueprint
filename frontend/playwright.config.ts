import { defineConfig } from '@playwright/test'

// Runs against the running stack (`make up`); no model is called by this test.
export default defineConfig({
  testDir: 'e2e',
  timeout: 60_000,
  use: { baseURL: process.env.WEB_URL ?? 'http://localhost:18081', headless: true },
})
