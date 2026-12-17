import { defineConfig } from 'vite'

// Serves the screenshot page; the SDK comes from ../../dist (npm run build).
export default defineConfig({
  root: import.meta.dirname,
  server: { port: 5211, strictPort: true },
  logLevel: 'warn',
})
