import { defineConfig } from '@playwright/test'

// Screenshot checks of the gate and the reader. Writes PNGs to
// OC_SHOTS_DIR (default test/visual/out). Run from sdk/js/react:
//   npm run build && npx playwright test -c test/visual
export default defineConfig({
  testDir: '.',
  testMatch: 'shots.spec.js',
  outputDir: '../../test-results',
  reporter: 'list',
  use: { baseURL: 'http://localhost:5211', deviceScaleFactor: 2, channel: process.env.PW_CHANNEL ?? 'chrome' },
  webServer: { command: 'npx vite --config test/visual/vite.config.js', port: 5211, reuseExistingServer: false, cwd: '../..' },
})
