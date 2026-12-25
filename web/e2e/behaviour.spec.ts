// What a layout check cannot see: where the page jumps to, what is focused, and what is not sent.
import { expect, test, type Page } from '@playwright/test'
import * as f from './fixtures'
import { mockAPI, Refusal, type Overrides } from './mock'

const doc = `/w/${f.long.slug}/documents/${f.ids.document}`
const draft = `PUT {ws}/documents/${f.ids.document}/draft`

const open = async (page: Page, url: string, overrides: Overrides = {}, locale = 'en') => {
  await page.addInitScript((l) => localStorage.setItem('oc.locale', l), locale)
  await mockAPI(page, 'full', overrides)
  await page.goto(url)
  await page.waitForLoadState('networkidle')
}

for (const [name, refusal] of [
  ['the save is refused', new Refusal(422, 'invalid')],
  ['someone else changed the draft', new Refusal(409, 'stale_revision')],
] as const) {
  test(`publishes nothing when ${name}`, async ({ page }) => {
    const published: string[] = []
    page.on('request', (r) => {
      if (r.url().endsWith('/publish')) published.push(r.url())
    })
    await open(page, doc, { [draft]: refusal })
    await page.getByLabel('What changed').fill('Something else')
    await page.getByRole('button', { name: 'Publish version…' }).click()
    const dialog = page.getByRole('dialog')
    await dialog.getByRole('button', { name: 'Publish now' }).click()
    await expect(dialog.getByRole('alert')).toHaveText('The draft could not be saved, so it was not published. Fix the problem shown above the text and try again.')
    expect(published).toEqual([])
  })
}

test('the details button moves the focus to the details', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await open(page, doc)
  await page.getByRole('button', { name: 'Details' }).click()
  const details = page.getByRole('complementary', { name: 'Details' })
  await expect(details).toBeFocused()
  await expect(details.getByRole('heading').first()).toBeInViewport()
})

for (const [locale, outdated, split, drafts, close] of [
  ['en', '120,400 still on an older version', '1,800,000 accepted, 20,000 declined', '1 draft in progress', 'Close'],
  ['tr', '120.400 müşteri hâlâ eski bir sürümde', '1.800.000 onay, 20.000 ret', '1 taslak hazırlanıyor', 'Kapat'],
]) {
  test(`numbers, plurals and the close button in ${locale}`, async ({ page }) => {
    await open(page, `/w/${f.long.slug}`, { 'GET {ws}/overview': { stats: { ...f.stats, drafts: 1 }, recent_events: [], role: 'admin' } }, locale)
    for (const text of [outdated, split, drafts]) await expect(page.getByText(text)).toBeVisible()
    await page.goto(`/w/${f.long.slug}/gates`)
    await page.getByRole('main').getByRole('button').first().click()
    await expect(page.getByRole('dialog').getByRole('button', { name: close, exact: true })).toBeVisible()
  })
}

const refuse = (page: Page, path: RegExp) =>
  page.route(path, (r) => (r.request().method() === 'GET' ? r.fulfill({ status: 403, json: { error: { code: 'forbidden', message: 'no' } } }) : r.fallback()))

test('a next page that fails leaves the rows and the button', async ({ page }) => {
  const entries = Array.from({ length: 50 }, (_, i) => ({ ...f.entries[0], id: 100 - i }))
  await open(page, `/w/${f.long.slug}/team`, { 'GET {ws}/audit': { entries } })
  const log = page.locator('ol > li').filter({ hasText: 'published a version' })
  await expect(log).toHaveCount(50)
  await refuse(page, /\/audit\?before=/)
  await page.getByRole('button', { name: 'Load more' }).click()
  await expect(page.getByRole('main').getByRole('alert')).toBeVisible()
  await expect(log).toHaveCount(50)
  await expect(page.getByRole('button', { name: 'Load more' })).toBeEnabled()
})

test('a list that cannot be read again keeps its rows', async ({ page }) => {
  await open(page, '/admin', { [`PATCH /api/v1/users/${f.users[1].id}`]: {} })
  const people = page.getByRole('table').filter({ hasText: 'Last sign-in' })
  const rows = await people.getByRole('row').count()
  await refuse(page, /\/api\/v1\/users$/)
  await people.getByRole('button', { name: 'More actions' }).first().click()
  await page.getByRole('menuitem', { name: 'Make instance admin' }).click()
  await expect(page.getByRole('main').getByRole('alert')).toBeVisible()
  await expect(people.getByRole('row')).toHaveCount(rows)
})

test('the editor stays when the document cannot be read again after a save', async ({ page }) => {
  await open(page, doc, { [draft]: { version: { ...f.versions[0], revision: 99 }, contents: f.contents(3) } })
  await refuse(page, new RegExp(`/documents/${f.ids.document}(\\?.*)?$`))
  const failed = page.waitForResponse((r) => r.status() === 403)
  await page.getByLabel('What changed').fill('Something else')
  await failed
  await page.getByLabel('What changed').fill('Something else, and more')
  await expect(page.getByLabel('What changed')).toHaveValue('Something else, and more')
  await expect(page.getByRole('button', { name: 'Publish version…' })).toBeVisible()
})
