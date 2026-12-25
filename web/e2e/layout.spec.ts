import { expect, test, type Page } from '@playwright/test'
import { en } from '../src/i18n/en'
import { tr } from '../src/i18n/tr'
import * as f from './fixtures'
import { inspect, inspectTables, unreachable } from './inspect'
import { mockAPI, type State } from './mock'
import { pages, type Case, type Entry } from './pages'

type Locale = 'en' | 'tr'

const phone = { width: 360, height: 640 }
/** A phone upright and on its side, a tablet both ways, a touch laptop and a desktop screen. */
const touchSizes = [phone, { width: 390, height: 844 }, { width: 844, height: 390 }, { width: 768, height: 1024 }, { width: 1024, height: 768 }, { width: 1280, height: 800 }, { width: 1440, height: 900 }]
const desktopSizes = touchSizes.filter((s) => s.width >= 1024)
/** A phone on its side with its keyboard open. */
const keyboard = { width: 844, height: 170 }

/** Open menus and lists place themselves again after the page has its new size: wait until they stand still. */
const settle = (page: Page) =>
  page.evaluate(async () => {
    const where = () => [...document.querySelectorAll('[data-radix-popper-content-wrapper]')].map((el) => JSON.stringify(el.getBoundingClientRect())).join()
    for (let still = 0, last = ''; still < 5; ) {
      await new Promise(requestAnimationFrame)
      still = where() === last ? still + 1 : 0
      last = where()
    }
  })

/** Fails with every layout problem of the page as it is now, at each width and, at the narrowest, in both themes. */
async function check(page: Page, { sizes, state }: { sizes: typeof touchSizes; state?: (string | number)[][] }) {
  const touch = sizes === touchSizes
  const rows: { at: string; rows: string[][][] }[] = []
  for (const size of sizes) {
    await page.setViewportSize(size)
    for (const colorScheme of size.width === 360 ? (['dark', 'light'] as const) : (['light'] as const)) {
      await page.emulateMedia({ colorScheme, reducedMotion: 'reduce' })
      await settle(page)
      const at = `${size.width}x${size.height}, ${colorScheme}`
      const narrow = size.width < 640
      const tables = await page.evaluate(inspectTables, { phone: narrow, state: size.width >= 1024 ? state : undefined })
      expect.soft(tables.problems, `tables, ${at}`).toEqual([])
      rows.push({ at, rows: tables.rows })
      expect.soft(await page.evaluate(inspect, { phone: narrow, touch }), at).toEqual([])
    }
  }
  // Every width shows the same cells with the same texts, links and buttons.
  const widest = rows.pop()!
  for (const r of rows) expect.soft(r.rows, `rows at ${r.at}, compared with ${widest.at}`).toEqual(widest.rows)
  if (touch && (await page.getByRole('dialog').count()) > 0) {
    await page.setViewportSize(keyboard)
    await settle(page)
    expect.soft(await page.evaluate(unreachable), 'with a keyboard on a phone on its side').toEqual([])
  }
}

interface Visit {
  locale?: Locale
  ordinary?: boolean
  sizes?: typeof touchSizes
}

async function visit(page: Page, entry: Entry, c: Case, { locale = 'en', ordinary = false, sizes = touchSizes }: Visit = {}) {
  const crashes: string[] = []
  page.on('pageerror', (e) => crashes.push(String(e)))
  await page.addInitScript((l) => localStorage.setItem('oc.locale', l), locale)
  const missed = await mockAPI(page, c.state ?? 'full', c.overrides, ordinary)
  await page.setViewportSize(sizes[0])
  const url = entry.url.replace(/(?=#|$)/, c.at ?? '')
  await page.goto(ordinary ? url.replace(f.long.slug, f.ordinary.slug) : url)
  await page.evaluate(() => document.fonts.ready.then(() => {}))
  if (c.state !== 'loading') await page.waitForLoadState('networkidle')
  if (c.state === 'error') {
    expect(await page.evaluate(() => scrollY), 'only a refused submit scrolls to its error').toBe(0)
    await expect(page.locator('tbody[aria-busy]'), 'tables that still look as if they load').toHaveCount(0)
  }
  await c.act?.(page)
  if (c.name === 'full') await expectData(page, entry)
  const words = locale === 'tr' ? tr : en
  const state = entry.tables?.map((columns) => columns.map((s) => (typeof s === 'number' ? s : words[s])))
  await check(page, { sizes, state: c.name === 'full' ? state : undefined })
  expect(missed, 'requests without a mocked answer').toEqual([])
  expect(crashes, 'errors on the page').toEqual([])
  await expect(page.getByText(/^(Something went wrong!|Not Found)$/)).toHaveCount(0)
}

/** The page has its data: rows in each of its tables, and nothing was refused. Otherwise the checks see an empty page. */
async function expectData(page: Page, entry: Entry) {
  await expect(page.getByRole('alert')).toHaveCount(0)
  const tables = page.locator('table[role=table]:not(:has(tbody[aria-busy]))')
  await expect(tables, 'tables with data').toHaveCount(entry.tables?.length ?? 0)
  for (const table of await tables.all()) expect(await table.locator('tbody tr').count(), 'rows').toBeGreaterThan(0)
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
      await visit(page, entry, { name: 'full' }, { locale: 'tr' })
      expect(at(page)).toBe(lands)
    })
    for (const state of ['empty', 'error', 'loading', 'viewer'] satisfies State[]) {
      test(state, ({ page }) => visit(page, entry, { name: state, state }))
    }
    for (const c of entry.cases ?? []) test(c.name, ({ page }) => visit(page, entry, c))

    test.describe('with a mouse', () => {
      test.use({ hasTouch: false })
      test('full', ({ page }) => visit(page, entry, { name: 'full' }, { sizes: desktopSizes }))
    })

    if (entry.tables) {
      for (const hasTouch of [false, true]) {
        test.describe(hasTouch ? 'touch' : 'mouse', () => {
          test.use({ hasTouch })
          test('values of ordinary length: no table scrolls sideways', async ({ page }) => {
            await visit(page, entry, { name: 'full' }, { ordinary: true, sizes: desktopSizes })
            for (const width of [1280, 1440]) {
              await page.setViewportSize({ width, height: 900 })
              const wider = await page.evaluate(() => [...document.querySelectorAll('table[role=table]')].map((t) => t.parentElement!.scrollWidth - t.parentElement!.clientWidth))
              expect.soft(wider, `${width}px`).toEqual(entry.tables!.map(() => 0))
            }
          })
        })
      }
    }
  })
}
