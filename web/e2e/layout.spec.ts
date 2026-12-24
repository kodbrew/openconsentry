import { expect, test, type Page } from '@playwright/test'
import { inspect } from './inspect'
import { mockAPI, type State } from './mock'
import { pages, type Case, type Entry } from './pages'

const sizes = [
  { width: 360, height: 640 },
  { width: 390, height: 844 },
  { width: 768, height: 1024 },
  { width: 1440, height: 900 },
]

/** Fails with every layout problem of the page as it is now, at each width and, at the narrowest, in both themes. */
async function check(page: Page) {
  for (const size of sizes) {
    await page.setViewportSize(size)
    for (const colorScheme of size.width === 360 ? (['dark', 'light'] as const) : (['light'] as const)) {
      await page.emulateMedia({ colorScheme, reducedMotion: 'reduce' })
      // Open menus and lists place themselves again after the page has its new size: wait until they stand still.
      await page.evaluate(async () => {
        const where = () => [...document.querySelectorAll('[data-radix-popper-content-wrapper]')].map((el) => JSON.stringify(el.getBoundingClientRect())).join()
        for (let still = 0, last = ''; still < 5; ) {
          await new Promise(requestAnimationFrame)
          still = where() === last ? still + 1 : 0
          last = where()
        }
      })
      const problems = await page.evaluate(inspect, size.width < 640)
      expect.soft(problems, `${size.width}px, ${colorScheme}`).toEqual([])
    }
  }
}

async function visit(page: Page, entry: Entry, c: Case, locale: 'en' | 'tr' = 'en') {
  const crashes: string[] = []
  page.on('pageerror', (e) => crashes.push(String(e)))
  await page.addInitScript((l) => localStorage.setItem('oc.locale', l), locale)
  const missed = await mockAPI(page, c.state ?? 'full', c.overrides)
  await page.setViewportSize(sizes[0])
  await page.goto(entry.url.replace(/(?=#|$)/, c.at ?? ''))
  await page.evaluate(() => document.fonts.ready.then(() => {}))
  if (c.state !== 'loading') await page.waitForLoadState('networkidle')
  await c.act?.(page)
  await check(page)
  expect(missed, 'requests without a mocked answer').toEqual([])
  expect(crashes, 'errors on the page').toEqual([])
  await expect(page.getByText(/^(Something went wrong!|Not Found)$/)).toHaveCount(0)
}

const at = (page: Page) => new URL(page.url()).pathname

test('every page of the router is in this test', async ({ page }) => {
  await mockAPI(page, 'full')
  await page.goto('/login')
  // The router puts itself on the window; its layout routes have no page of their own.
  const paths = await page.evaluate(() => Object.keys((self as unknown as { __TSR_ROUTER__: { routesByPath: object } }).__TSR_ROUTER__.routesByPath))
  expect(paths.map((p) => p.replace(/(.)\/$/, '$1')).sort()).toEqual(Object.keys(pages).sort())
})

for (const [path, entry] of Object.entries(pages)) {
  test.describe(path, () => {
    const lands = entry.leadsTo ?? new URL(entry.url, 'http://x').pathname
    test('full', async ({ page }) => {
      await visit(page, entry, { name: 'full' })
      await expect(page.getByRole('heading', { name: entry.heading, level: 1 })).toBeVisible()
      expect(at(page)).toBe(lands)
    })
    test('full, in Turkish', async ({ page }) => {
      await visit(page, entry, { name: 'full' }, 'tr')
      expect(at(page)).toBe(lands)
    })
    for (const state of ['empty', 'error', 'loading', 'viewer'] satisfies State[]) {
      test(state, ({ page }) => visit(page, entry, { name: state, state }))
    }
    for (const c of entry.cases ?? []) test(c.name, ({ page }) => visit(page, entry, c))
  })
}
