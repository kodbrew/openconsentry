import { defineConfig } from '@playwright/test'

// Needs a running OpenConsentry (OPENCONSENTRY_URL) with a test key
// (OPENCONSENTRY_KEY), a "signup" gate with at least one required document,
// and http://localhost:5199 in the workspace's allowed origins.
export default defineConfig({
  testDir: 'e2e',
  use: { baseURL: 'http://localhost:5199', channel: process.env.PW_CHANNEL ?? 'chrome' },
  webServer: [
    { command: 'node server.mjs', port: 5198, reuseExistingServer: true, env: { ...process.env } },
    { command: 'npx vite', port: 5199, reuseExistingServer: true, env: { ...process.env, VITE_OPENCONSENTRY_URL: process.env.OPENCONSENTRY_URL ?? '' } },
  ],
})
