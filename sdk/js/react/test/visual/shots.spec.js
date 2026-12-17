// Screenshot checks: every state of the design in light and dark, phone and
// desktop, custom accents, Turkish and keyboard focus, plus layout checks the
// design fixes (48 px targets, the 2 px focus ring, the grey disabled button,
// full-screen and 760 px readers).
import { test, expect } from '@playwright/test'
import { mkdirSync } from 'node:fs'
import { join } from 'node:path'

const OUT = process.env.OC_SHOTS_DIR ?? join(import.meta.dirname, 'out')
mkdirSync(OUT, { recursive: true })

const PHONE = { width: 390, height: 844 }
const DESKTOP = { width: 1280, height: 800 }

const read = (page, i) => page.locator('.oc-gate__doc').nth(i).locator('.oc-gate__read')
const box = (page, i) => page.locator('.oc-gate__doc').nth(i).getByRole('checkbox')
const reader = (page) => page.locator('dialog.oc-reader')

async function open(page, query, { size = PHONE, scheme = 'light' } = {}) {
  await page.setViewportSize(size)
  await page.emulateMedia({ colorScheme: scheme, reducedMotion: 'reduce' })
  await page.goto(`/?${query}`)
  await page.waitForFunction(() => window.__ready)
}

/** Opens document i, reaches its end and accepts. */
async function accept(page, i) {
  await read(page, i).click()
  const body = reader(page).locator('.oc-reader__body')
  await body.evaluate((el) => el.scrollTo(0, el.scrollHeight))
  await reader(page).locator('.oc-reader__accept:not([disabled])').click()
  await expect(reader(page)).toHaveCount(0)
}

/** Opens document i and closes it without accepting. */
async function peek(page, i) {
  await read(page, i).click()
  await reader(page).getByRole('button', { name: /Close|Kapat/ }).click()
  await expect(reader(page)).toHaveCount(0)
}

const states = {
  none: async () => {},
  partial: async (page) => {
    await accept(page, 0)
    await peek(page, 1)
  },
  ready: async (page) => {
    await accept(page, 0)
    await accept(page, 1)
  },
  all: async (page) => {
    await accept(page, 0)
    await accept(page, 1)
    await accept(page, 2)
  },
}

/** Keyboard focus on a control: focus it, then Shift+Tab and Tab so :focus-visible applies. */
async function keyboardFocus(page, locator) {
  await locator.focus()
  await page.keyboard.press('Shift+Tab')
  await page.keyboard.press('Tab')
  await expect(locator).toBeFocused()
}

/** Desktop: the frame stays inside the viewport (90 % high at most), the list scrolls and the footer closes the frame. */
async function frameFits(page) {
  const vh = page.viewportSize().height
  const gate = await page.locator('.oc-gate').boundingBox()
  const foot = await page.locator('.oc-gate__footer').boundingBox()
  expect(gate.y + gate.height).toBeLessThanOrEqual(vh)
  expect(gate.height).toBeLessThanOrEqual(Math.ceil(vh * 0.9))
  expect(Math.abs(foot.y + foot.height - (gate.y + gate.height - 1))).toBeLessThanOrEqual(1)
  const docs = await page.locator('.oc-gate__docs').evaluate((el) => [el.scrollHeight > el.clientHeight, getComputedStyle(el).overflowY])
  expect(docs[1]).toBe('auto')
  return docs[0]
}

async function shot(page, name) {
  await page.mouse.move(0, 0)
  await page.screenshot({ path: join(OUT, `${name}.png`) })
}

const gateShots = [
  ['gate-light-phone-disabled', 's=gate', 'none'],
  ['gate-light-phone-partial', 's=gate', 'partial'],
  ['gate-light-phone-enabled', 's=gate', 'ready'],
  ['gate-dark-phone-disabled', 's=gate', 'none', { scheme: 'dark' }],
  ['gate-dark-phone-partial', 's=gate', 'partial', { scheme: 'dark' }],
  ['gate-dark-phone-enabled', 's=gate', 'ready', { scheme: 'dark' }],
  ['gate-light-desktop', 's=gate', 'partial', { size: DESKTOP }],
  ['gate-light-desktop-enabled', 's=gate', 'all', { size: DESKTOP }],
  ['gate-dark-desktop', 's=gate', 'partial', { size: DESKTOP, scheme: 'dark' }],
  ['gate-tr-light-phone', 's=gate&lang=tr', 'partial'],
  ['gate-tr-light-phone-disabled', 's=gate&lang=tr', 'none'],
  ['gate-tr-dark-phone-enabled', 's=gate&lang=tr', 'ready', { scheme: 'dark' }],
  ['gate-custom-accent-blue', 's=gate&a=2563EB', 'ready'],
  ['gate-custom-accent-blue-dark', 's=gate&a=2563EB', 'ready', { scheme: 'dark' }],
  ['gate-custom-accent-amber', 's=gate&a=F59E0B', 'ready'],
  ['gate-custom-accent-amber-dark', 's=gate&a=F59E0B', 'ready', { scheme: 'dark' }],
]

for (const [name, query, state, opts] of gateShots) {
  test(name, async ({ page }) => {
    await open(page, query, opts)
    await states[state](page)
    if (opts?.size === DESKTOP) await frameFits(page)
    // Phone: the footer is pinned to the bottom edge, with no Paper strip under it.
    else expect(Math.round((await page.locator('.oc-gate__footer').boundingBox()).y + (await page.locator('.oc-gate__footer').boundingBox()).height)).toBe(PHONE.height)
    await shot(page, name)
  })
}

test('gate-light-desktop-focus (checkbox) and gate-dark-desktop-focus (Read button)', async ({ page }) => {
  await open(page, 's=gate', { size: DESKTOP })
  await states.partial(page)
  expect(await frameFits(page)).toBe(true)
  await keyboardFocus(page, box(page, 1))
  await shot(page, 'gate-light-desktop-focus')
  const ring = await page.locator('.oc-gate__doc').nth(1).locator('.oc-gate__box').evaluate((el) => {
    const s = getComputedStyle(el)
    return [s.outlineStyle, s.outlineWidth, s.outlineOffset, s.outlineColor]
  })
  expect(ring).toEqual(['solid', '2px', '3px', 'rgb(14, 122, 109)'])

  await open(page, 's=gate', { size: DESKTOP, scheme: 'dark' })
  await states.partial(page)
  await keyboardFocus(page, read(page, 2))
  await shot(page, 'gate-dark-desktop-focus')
  const ring2 = await read(page, 2).evaluate((el) => [getComputedStyle(el).outlineWidth, getComputedStyle(el).outlineColor])
  expect(ring2).toEqual(['2px', 'rgb(63, 185, 167)'])
})

test('gate-custom-accent-amber-focus-desktop: focus on Continue, and the amber edge', async ({ page }) => {
  await open(page, 's=gate&a=F59E0B', { size: DESKTOP })
  await states.ready(page)
  const cont = page.locator('.oc-gate__submit')
  await keyboardFocus(page, cont)
  await shot(page, 'gate-custom-accent-amber-focus-desktop')
  const s = await cont.evaluate((el) => {
    const c = getComputedStyle(el)
    return [c.backgroundColor, c.color, c.borderTopColor, c.outlineColor]
  })
  // Amber fill, Night label, an accentLine edge (#B37819) and the ring in accentLine.
  expect(s).toEqual(['rgb(245, 158, 11)', 'rgb(14, 18, 34)', 'rgb(179, 120, 25)', 'rgb(179, 120, 25)'])
})

test('gate-light-phone-submitting and gate-light-phone-save-error', async ({ page }) => {
  await open(page, 's=gate&rec=hang')
  await states.ready(page)
  const fill = (el) => [getComputedStyle(el).backgroundColor, getComputedStyle(el).color]
  const ready = await page.locator('.oc-gate__submit').evaluate(fill)
  await page.locator('.oc-gate__submit').click()
  await expect(page.locator('.oc-gate__submit')).toHaveText(/Saving…/)
  await expect(page.locator('.oc-gate__submit')).toHaveAttribute('aria-busy', 'true')
  // Busy keeps the primary fill and label; it does not fall back to the grey disabled look.
  expect(await page.locator('.oc-gate__submit').evaluate(fill)).toEqual(ready)
  await shot(page, 'gate-light-phone-submitting')

  await open(page, 's=gate&rec=fail')
  await states.ready(page)
  await page.locator('.oc-gate__submit').click()
  await expect(page.getByRole('alert')).toHaveText('Your answers were not saved. Try again.')
  await expect(page.locator('.oc-gate__submit')).not.toHaveAttribute('aria-disabled', 'true')
  await shot(page, 'gate-light-phone-save-error')
})

for (const [name, query, opts] of [
  ['gate-loading-light', 's=gate-loading'],
  ['gate-loading-dark', 's=gate-loading', { scheme: 'dark' }],
  ['gate-error-light', 's=gate-error'],
  ['gate-error-dark', 's=gate-error', { scheme: 'dark' }],
  ['gate-error-light-desktop', 's=gate-error', { size: DESKTOP }],
  ['gate-empty-light', 's=gate-empty'],
]) {
  test(name, async ({ page }) => {
    await open(page, query, opts)
    await expect(page.locator('.oc-gate')).toBeVisible()
    await shot(page, name)
  })
}

test('the disabled Continue is neutral grey with a 1 px outline; controls are at least 48 px', async ({ page }) => {
  await open(page, 's=gate')
  const cont = page.locator('.oc-gate__submit')
  await expect(cont).toBeDisabled()
  const s = await cont.evaluate((el) => {
    const c = getComputedStyle(el)
    return [c.backgroundColor, c.color, c.borderTopWidth, c.borderTopColor]
  })
  expect(s).toEqual(['rgb(237, 237, 239)', 'rgb(89, 97, 120)', '1px', 'rgb(122, 130, 151)'])
  for (const loc of [cont, read(page, 0), page.locator('.oc-gate__agree').first()]) {
    expect((await loc.boundingBox()).height).toBeGreaterThanOrEqual(48)
  }
  await accept(page, 0)
  expect((await read(page, 0).boundingBox()).height).toBeGreaterThanOrEqual(48)
})

test('reader from the gate, reading to the end required: start and end, phone and desktop', async ({ page }) => {
  for (const [scheme, size, sfx] of [
    ['light', PHONE, 'light-phone'],
    ['dark', PHONE, 'dark-phone'],
    ['light', DESKTOP, 'light-desktop'],
    ['dark', DESKTOP, 'dark-desktop'],
  ]) {
    await open(page, 's=gate&req=1', { size, scheme })
    await read(page, 0).click()
    const dlg = reader(page)
    await expect(dlg.getByRole('button', { name: 'Scroll to the end to accept' })).toBeDisabled()
    await expect(dlg.getByRole('button', { name: 'Close' })).toBeFocused()
    const box = await dlg.boundingBox()
    if (size === PHONE) expect([box.width, box.height]).toEqual([390, 844])
    else expect(box.width).toBe(760)
    await shot(page, `reader-gate-${sfx}-start`)
    await dlg.locator('.oc-reader__body').evaluate((el) => el.scrollTo(0, el.scrollHeight))
    await expect(dlg.getByRole('button', { name: 'Accept' })).toBeEnabled()
    await expect(dlg.locator('.oc-reader__progress')).toHaveAttribute('style', /width: 100%/)
    await shot(page, `reader-gate-${sfx}-end`)
    await page.keyboard.press('Escape')
    await expect(dlg).toHaveCount(0)
    await expect(read(page, 0)).toBeFocused()
    await expect(box_(page, 0)).toBeEnabled()
    await expect(box_(page, 0)).not.toBeChecked()
  }
})

const box_ = box

test('reader from the gate, reading to the end not required: Accept at once', async ({ page }) => {
  await open(page, 's=gate&req=0')
  await read(page, 0).click()
  await expect(reader(page).getByRole('button', { name: 'Accept' })).toBeEnabled()
  await shot(page, 'reader-gate-light-phone-noscroll')
  await open(page, 's=gate&req=0', { size: DESKTOP })
  await read(page, 0).click()
  await shot(page, 'reader-gate-light-desktop-noscroll')
})

for (const [name, query, opts] of [
  ['reader-light-phone', 's=reader'],
  ['reader-dark-phone', 's=reader', { scheme: 'dark' }],
  ['reader-paywall-light-desktop', 's=reader', { size: DESKTOP }],
  ['reader-dark-desktop', 's=reader', { size: DESKTOP, scheme: 'dark' }],
  ['reader-loading-light', 's=reader-loading'],
  ['reader-loading-dark', 's=reader-loading', { scheme: 'dark' }],
  ['reader-error-light', 's=reader-error'],
  ['reader-error-dark', 's=reader-error', { scheme: 'dark' }],
  ['reader-empty-light', 's=reader-empty'],
  ['reader-tr-light-phone', 's=reader&lang=tr'],
]) {
  test(name, async ({ page }) => {
    await open(page, query, opts)
    await expect(reader(page)).toBeVisible()
    if (query.includes('loading')) await page.waitForTimeout(250)
    if (query.includes('error')) await expect(reader(page).getByRole('alert')).toBeVisible({ timeout: 10_000 })
    if (query === 's=reader' || query === 's=reader&lang=tr') {
      await expect(reader(page).locator('.oc-reader__text')).toBeVisible()
      await expect(reader(page).locator('.oc-reader__footer')).toHaveCount(0)
      await expect(reader(page).locator('.oc-reader__progress')).toHaveCount(0)
    }
    await shot(page, name)
  })
}
