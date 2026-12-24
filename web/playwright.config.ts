import { defineConfig, devices } from '@playwright/test'

// The layout test: the built panel in Chromium at phone, tablet and desktop widths, with the API mocked in the browser.
const port = Number(process.env.PANEL_PORT ?? 4179)

export default defineConfig({
  testDir: 'e2e',
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  workers: process.env.CI ? 4 : 3,
  reporter: 'list',
  timeout: 30_000,
  use: {
    ...devices['Desktop Chrome'],
    baseURL: `http://127.0.0.1:${port}`,
    hasTouch: true,
    timezoneId: 'UTC',
    locale: 'en-GB',
    actionTimeout: 5_000,
  },
  webServer: {
    command: `npx vite preview --host 127.0.0.1 --port ${port} --strictPort`,
    url: `http://127.0.0.1:${port}`,
    reuseExistingServer: false,
  },
})
