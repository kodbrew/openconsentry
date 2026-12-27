// What the layout test opens on each page of the router, beyond the page itself: its tabs, menus, dialogs and errors.
// A route without an entry here fails the test, so a new page cannot be forgotten.
import { expect, type Page } from '@playwright/test'
import * as f from './fixtures'
import type { MessageKey } from '../src/i18n/en'
import { Refusal, type Overrides, type State } from './mock'

export interface Case {
  name: string
  /** Default: full. */
  state?: State
  overrides?: Overrides
  /** Added to the page's address: a search or a hash. */
  at?: string
  /** What to do once the page is there; it ends with an expect of what it opened. */
  act?: (page: Page) => Promise<void>
}

export interface Entry {
  /** A real address for the route. */
  url: string
  /** Where the address leads, when the route only redirects. */
  leadsTo?: string
  /** A heading of the page with full data. */
  heading: string | RegExp
  /** Each table of the page with full data: the columns that tell a row's state, by their header or, without one, their place. */
  tables?: (MessageKey | number)[][]
  cases?: Case[]
}

const button = (page: Page, name: string | RegExp) => page.getByRole('button', { name, exact: typeof name === 'string' }).first()
const dialog = async (page: Page, title: string | RegExp) => expect(page.getByRole('dialog').getByRole('heading', { name: title })).toBeVisible()
/** Presses a button that opens a dialog with this title. */
const opens = (name: string | RegExp, title: string | RegExp) => async (page: Page) => {
  await button(page, name).click()
  await dialog(page, title)
}
const menu = (page: Page) => expect(page.getByRole('menu')).toBeVisible()
const item = (page: Page, name: string | RegExp) => page.getByRole('menuitem', { name }).click()
/** The row menu of a person who is not the signed-in one. */
const rowMenu = async (page: Page) => {
  await page.getByRole('row').getByRole('button', { name: 'More actions' }).first().click()
  await menu(page)
}
const list = async (page: Page, label: string) => {
  await page.getByRole('combobox', { name: label }).first().click()
  await expect(page.getByRole('listbox')).toBeVisible()
}
const refused = new Refusal(422, 'invalid')
const alertText = (page: Page) => expect(page.getByText('The server refused this request').first()).toBeInViewport()

/** The token list is on two pages. */
const tokenCases = (root: string, title: string): Case[] => [
  { name: 'new token', act: opens('New token', title) },
  {
    name: 'new token, errors',
    overrides: { [`POST ${root}/tokens`]: refused },
    act: async (page) => {
      await opens('New token', title)(page)
      await page.getByRole('radio', { name: 'On a date' }).click()
      await page.getByRole('radio', { name: 'No expiry' }).click()
      await page.getByRole('dialog').getByLabel('Name', { exact: true }).fill(f.long.name)
      await button(page, 'Create token').click()
      await alertText(page)
      await page.getByRole('radio', { name: 'On a date' }).click()
    },
  },
  {
    name: 'token created',
    act: async (page) => {
      await opens('New token', title)(page)
      await page.getByRole('dialog').getByLabel('Name', { exact: true }).fill(f.long.name)
      await button(page, 'Create token').click()
      await dialog(page, 'Token created')
    },
  },
  {
    name: 'rotate token',
    act: async (page) => {
      await opens('Rotate', /^Rotate token/)(page)
      await page.getByRole('radio', { name: 'Custom' }).click()
      await page.getByLabel('How long').fill('9999')
    },
  },
  { name: 'revoke token', act: opens('Revoke', /^Revoke token/) },
]

const docCase = (tab: string) => `?v=3${tab && `&tab=${tab}`}`
const variable = (page: Page, name: string) => page.locator(`[data-variable="${name}"] > button`).click()

export const pages: Record<string, Entry> = {
  '/login': {
    url: '/login',
    heading: 'Sign in to OpenConsentry',
    cases: [
      { name: 'single sign-on error', at: '?error=sso_email_unverified' },
      { name: 'single sign-on failed', at: '?error=sso_failed', act: (page) => expect(page.getByText('Single sign-on failed.')).toBeVisible() },
      {
        name: 'refused',
        overrides: { 'POST /api/auth/login': refused },
        act: async (page) => {
          await page.getByLabel('Email').fill(f.long.email)
          await page.getByLabel('Password').fill('password')
          await button(page, 'Sign in').click()
          await alertText(page)
        },
      },
    ],
  },
  '/setup': {
    url: '/setup#token',
    heading: 'Set your password',
    cases: [
      { name: 'link used', overrides: { 'POST /api/auth/setup/peek': refused } },
      {
        name: 'passwords differ',
        act: async (page) => {
          await page.getByLabel('Password', { exact: true }).fill('a long password')
          await page.getByLabel('Repeat password').fill('another password')
          await button(page, 'Save and sign in').click()
          await expect(page.getByText('The passwords do not match.')).toBeVisible()
        },
      },
    ],
  },
  '/first-run': {
    url: '/first-run',
    leadsTo: '/login',
    heading: 'Sign in to OpenConsentry',
    cases: [
      {
        name: 'form with errors',
        overrides: { 'GET /api/auth/first-run': { state: 'open', closes_at: '2026-12-20T09:15:00Z' } },
        act: async (page) => {
          await button(page, 'Create administrator and sign in').click()
          await expect(page.getByText('Enter an email address.')).toBeVisible()
        },
      },
      { name: 'timed out', overrides: { 'GET /api/auth/first-run': { state: 'timed_out' } }, act: (page) => expect(page.getByText('Setup timed out').first()).toBeVisible() },
      {
        name: 'opened by a host name',
        overrides: { 'GET /api/auth/first-run': new Refusal(403, 'first_run_host_not_allowed') },
        act: (page) => expect(page.getByText('Open the panel by its address')).toBeVisible(),
      },
    ],
  },
  '/': {
    url: '/',
    leadsTo: `/w/${f.long.slug}`,
    heading: f.long.workspace,
    tables: [['evidence.action']],
    cases: [{ name: 'no workspace', overrides: { 'GET /api/me': { ...f.me(), workspaces: [] } }, act: (page) => expect(page.getByText('No workspace yet')).toBeVisible() }],
  },
  '/$': { url: '/nothing/here', leadsTo: `/w/${f.long.slug}`, heading: f.long.workspace, tables: [['evidence.action']] },
  '/account': {
    url: '/account',
    heading: 'Your account',
    cases: [
      {
        name: 'password refused',
        overrides: { 'POST /api/me/password': refused },
        act: async (page) => {
          await page.getByLabel('Current password').fill('old password')
          await page.getByLabel('New password').fill('a long new password')
          await button(page, 'Change password').click()
          await alertText(page)
        },
      },
    ],
  },
  '/admin': {
    url: '/admin',
    heading: 'Instance administration',
    tables: [['admin.aiTranslation'], ['admin.access'], ['tokens.status']],
    cases: [
      {
        name: 'one list refused',
        overrides: { 'GET /api/v1/tokens': new Refusal(403, 'forbidden') },
        act: async (page) => {
          await expect(page.getByText('The server refused this request')).toHaveCount(1)
          expect(await page.evaluate(() => scrollY), 'only a refused submit scrolls to its error').toBe(0)
        },
      },
      { name: 'new workspace', act: opens('New workspace', 'New workspace') },
      {
        name: 'new workspace, language list',
        act: async (page) => {
          await opens('New workspace', 'New workspace')(page)
          await page.getByLabel('Default language').click()
          await expect(page.getByRole('listbox')).toBeVisible()
        },
      },
      {
        name: 'new account refused',
        overrides: { 'POST /api/v1/users': refused },
        act: async (page) => {
          await opens('New account', 'New account')(page)
          await page.getByLabel('Email').fill(f.long.email)
          await button(page, 'Create account').click()
          await alertText(page)
        },
      },
      { name: 'person menu', act: rowMenu },
      {
        name: 'sign-in link',
        act: async (page) => {
          await rowMenu(page)
          await item(page, 'New sign-in link')
          await dialog(page, new RegExp(f.long.email))
        },
      },
      ...tokenCases('/api/v1', 'New instance token'),
    ],
  },
  '/w/$ws': {
    url: `/w/${f.long.slug}`,
    heading: f.long.workspace,
    tables: [['evidence.action']],
    cases: [
      {
        name: 'test mode',
        act: async (page) => {
          await page.getByRole('radio', { name: 'Test' }).click()
          await expect(page.getByText('Test mode:')).toBeVisible()
        },
      },
      {
        name: 'navigation',
        act: async (page) => {
          await button(page, 'Open navigation').click()
          await expect(page.getByRole('dialog').getByRole('link', { name: 'Settings' })).toBeVisible()
        },
      },
      {
        name: 'account menu',
        act: async (page) => {
          await button(page, 'Open navigation').click()
          await page.getByRole('dialog').getByRole('button', { name: f.long.email }).click()
          await menu(page)
        },
      },
      {
        name: 'workspace menu',
        overrides: { 'GET /api/me': { ...f.me(), workspaces: [f.workspace(), ...Array.from({ length: 30 }, (_, i) => ({ ...f.workspace(), id: `w${i}`, slug: `w${i}`, name: `${f.long.workspace} ${i}` }))] } },
        act: async (page) => {
          await button(page, 'Open navigation').click()
          await page.getByRole('dialog').getByRole('button', { name: f.long.slug }).click()
          await menu(page)
        },
      },
    ],
  },
  '/w/$ws/documents': {
    url: `/w/${f.long.slug}/documents`,
    heading: 'Documents',
    tables: [['documents.inEffect', 'documents.pending']],
    cases: [
      { name: 'without a category', at: '?category=unconfirmed' },
      { name: 'archived, none', state: 'empty', act: (page) => page.getByRole('radio', { name: 'Archived' }).click() },
      {
        name: 'new document refused',
        overrides: { 'POST {ws}/documents': refused },
        act: async (page) => {
          await opens('New document', 'New document')(page)
          await page.getByLabel('Name', { exact: true }).fill(f.long.document)
          await button(page, 'Create and start writing').click()
          await alertText(page)
        },
      },
      {
        name: 'new document, category list',
        act: async (page) => {
          await opens('New document', 'New document')(page)
          await list(page, 'Category')
        },
      },
    ],
  },
  '/w/$ws/documents/$id': {
    url: `/w/${f.long.slug}/documents/${f.ids.document}`,
    heading: f.long.document,
    cases: [
      { name: 'published text', at: '?v=2', act: (page) => expect(page.getByText('Published text cannot be changed.')).toBeVisible() },
      { name: 'customer view', at: docCase('preview'), act: (page) => expect(page.getByRole('button', { name: 'Accept' })).toBeVisible() },
      {
        name: 'customer view, list of texts',
        at: docCase('preview'),
        act: async (page) => {
          await page.getByRole('region').getByRole('button', { name: 'Close' }).click()
          await expect(page.getByText('Before you continue')).toBeVisible()
        },
      },
      {
        name: 'customer view as a page',
        at: docCase('preview'),
        act: async (page) => {
          await page.getByRole('radio', { name: 'As a page' }).click()
          await expect(page.locator('article h1')).toBeVisible()
        },
      },
      { name: 'compare', at: docCase('compare'), act: (page) => expect(page.getByText(/words added/)).toBeVisible() },
      {
        name: 'compare, version list',
        at: docCase('compare'),
        act: (page) => list(page, 'From version'),
      },
      { name: 'version list', act: async (page) => ((page.viewportSize()?.width ?? 0) < 1024 ? list(page, 'Versions') : undefined) },
      {
        name: 'language without text',
        act: async (page) => {
          await page.getByRole('tab', { name: 'German' }).click()
          await expect(page.getByText('No German text in this version')).toBeVisible()
        },
      },
      {
        name: 'translate',
        act: async (page) => {
          await page.getByRole('tab', { name: 'German' }).click()
          await button(page, /with DeepL/).click()
          await dialog(page, 'Translate with DeepL?')
        },
      },
      {
        name: 'link form',
        act: async (page) => {
          await button(page, 'Link').click()
          await expect(page.getByLabel('Link address')).toBeVisible()
        },
      },
      {
        name: 'insert variable',
        act: async (page) => {
          await button(page, 'Insert variable').click()
          await menu(page)
        },
      },
      { name: 'variables', act: opens('Edit', /Variables/) },
      {
        name: 'variables, open',
        act: async (page) => {
          await opens('Edit', /Variables/)(page)
          for (const it of f.placeholders.items) await variable(page, it.name)
        },
      },
      {
        name: 'variables, errors',
        act: async (page) => {
          await opens('Edit', /Variables/)(page)
          await page.getByRole('dialog').getByRole('button', { name: 'Add variable' }).click()
          await button(page, 'Apply').click()
          await expect(page.getByRole('dialog').locator('[aria-invalid=true]').first()).toBeVisible()
        },
      },
      { name: 'variables of a published version', at: '?v=2', act: opens('View', /Variables/) },
      {
        name: 'text refused',
        overrides: { [`PUT {ws}/documents/${f.ids.document}/draft`]: new Refusal(422, 'placeholder_malformed', { reason: 'undeclared', name: f.long.word.toLowerCase().slice(0, 40) }) },
        act: async (page) => {
          await page.getByLabel('What changed').fill('Something else')
          await expect(page.getByRole('alert').first()).toBeVisible()
        },
      },
      {
        name: 'draft changed by someone else',
        overrides: { [`PUT {ws}/documents/${f.ids.document}/draft`]: new Refusal(409, 'stale_revision') },
        act: async (page) => {
          await page.getByLabel('What changed').fill('Something else')
          await expect(button(page, 'Reload')).toBeVisible()
        },
      },
      {
        name: 'leaving with unsaved changes',
        overrides: { [`PUT {ws}/documents/${f.ids.document}/draft`]: refused },
        act: async (page) => {
          await page.getByLabel('What changed').fill('Something else')
          await page.getByRole('main').getByRole('link', { name: 'Documents' }).first().click()
          await dialog(page, 'Your latest changes are not saved')
        },
      },
      { name: 'publish', act: opens('Publish version…', 'Publish version 3') },
      {
        name: 'publish later, refused',
        overrides: { [`POST {ws}/documents/${f.ids.document}/draft/publish`]: refused },
        act: async (page) => {
          await opens('Publish version…', 'Publish version 3')(page)
          await page.getByRole('radio', { name: 'On another date' }).click()
          await button(page, 'Publish for that date').click()
          await alertText(page)
        },
      },
      { name: 'discard draft', act: opens('Discard draft', 'Discard draft v3?') },
      {
        name: 'more actions',
        act: async (page) => {
          await button(page, 'More actions').click()
          await menu(page)
        },
      },
      {
        name: 'edit details refused',
        overrides: { [`PATCH {ws}/documents/${f.ids.document}`]: refused },
        act: async (page) => {
          await button(page, 'More actions').click()
          await item(page, 'Edit details')
          await button(page, 'Save').click()
          await alertText(page)
        },
      },
      {
        name: 'change the public address',
        act: async (page) => {
          await page.getByLabel('Address').fill('new-address')
          await page.locator('form:has(#public-slug)').getByRole('button').click()
          await dialog(page, 'Change the address?')
        },
      },
    ],
  },
  '/w/$ws/gates': { url: `/w/${f.long.slug}/gates`, heading: 'Gates', tables: [['gates.state']], cases: [{ name: 'new gate', act: opens('New gate', 'New gate') }] },
  '/w/$ws/gates/$id': {
    url: `/w/${f.long.slug}/gates/${f.ids.gate}`,
    heading: f.long.gate,
    cases: [
      {
        name: 'try it',
        act: async (page) => {
          await page.getByLabel('Customer id').fill(f.long.customer)
          await button(page, 'Check').click()
          await expect(page.getByText('Consent required: show the documents first')).toBeVisible()
        },
      },
      {
        name: 'try it, refused',
        overrides: { [`POST {ws}/gates/${f.ids.gate}/preview`]: refused },
        act: async (page) => {
          await button(page, 'Check').click()
          await alertText(page)
        },
      },
      { name: 'add a document', act: (page) => list(page, 'Add a document…') },
      { name: 'delete', act: opens('Delete', /^Delete gate/) },
    ],
  },
  '/w/$ws/customers': {
    url: `/w/${f.long.slug}/customers`,
    heading: 'Customers',
    tables: [['customers.accepted', 'customers.outdated', 'customers.declined']],
    cases: [
      { name: 'filtered', at: `?q=${f.long.customer}&status=outdated&document=${f.ids.document}&doc_status=accepted` },
      { name: 'filtered, none', state: 'empty', at: `?q=${f.long.customer}` },
      { name: 'document filter', act: (page) => list(page, 'Document') },
    ],
  },
  '/w/$ws/customers/$id': {
    url: `/w/${f.long.slug}/customers/${f.ids.customer}`,
    heading: f.long.customer,
    tables: [['customers.state']],
    cases: [
      { name: 'decision', act: opens(/#1820400/, /^Decision #/) },
      { name: 'erase', act: opens('Erase personal data', /^Erase this customer/) },
    ],
  },
  '/w/$ws/evidence': {
    url: `/w/${f.long.slug}/evidence`,
    heading: 'Evidence',
    tables: [['evidence.action']],
    cases: [
      { name: 'filtered', at: `?action=accepted&document=${f.ids.document}&days=30` },
      {
        name: 'decision',
        act: async (page) => {
          await page.getByRole('cell', { name: 'Imported' }).first().click()
          await dialog(page, /^Decision #/)
          await page.getByText('The exact data that was fingerprinted').click()
        },
      },
      {
        name: 'verified',
        act: async (page) => {
          await button(page, 'Verify evidence').click()
          await expect(page.getByText(/records are intact/)).toBeVisible()
        },
      },
      {
        name: 'broken',
        overrides: { 'POST {ws}/verify': f.chain(false) },
        act: async (page) => {
          await button(page, 'Verify evidence').click()
          await expect(page.getByText(/The chain breaks/)).toBeVisible()
        },
      },
    ],
  },
  '/w/$ws/developers': {
    url: `/w/${f.long.slug}/developers`,
    heading: 'Developers',
    // The last column of a revoked key says so.
    tables: [['dev.mode', 4]],
    cases: [
      { name: 'new key', act: opens('New key', 'New key') },
      {
        name: 'key created',
        act: async (page) => {
          await opens('New key', 'New key')(page)
          await page.getByRole('dialog').getByLabel('Name').fill(f.long.name)
          await button(page, 'Create key').click()
          await dialog(page, 'Key created')
        },
      },
      {
        name: 'new limited key',
        act: async (page) => {
          await opens('New key', 'New key')(page)
          const d = page.getByRole('dialog')
          // The name first: choosing must not send the form, which would make a full key.
          await d.getByLabel('Name').fill('checkout')
          await d.getByRole('radio', { name: 'Live' }).click()
          await d.getByRole('radio', { name: 'Limited' }).click()
          await expect(d.getByRole('button', { name: 'Create key' })).toBeDisabled()
          await d.getByRole('checkbox', { name: /customers:erase/ }).check()
          await expect(d.getByRole('button', { name: 'Create key' })).toBeEnabled()
        },
      },
      {
        name: 'limited key created',
        act: async (page) => {
          await opens('New key', 'New key')(page)
          const d = page.getByRole('dialog')
          await d.getByLabel('Name').fill('checkout')
          await d.getByRole('radio', { name: 'Live' }).click()
          await d.getByRole('radio', { name: 'Limited' }).click()
          await d.getByRole('checkbox', { name: /consents:write/ }).check()
          await d.getByRole('checkbox', { name: /documents:render/ }).check()
          const sent = page.waitForRequest((r) => r.method() === 'POST' && r.url().endsWith('/keys'))
          await d.getByRole('button', { name: 'Create key' }).click()
          expect((await sent).postDataJSON()).toEqual({ name: 'checkout', mode: 'live', purpose: 'scoped', scopes: ['documents:render', 'consents:write'] })
          await dialog(page, 'Key created')
        },
      },
      { name: 'revoke key', act: opens('Revoke', /^Revoke key/) },
      { name: 'curl', act: (page) => page.getByRole('radio', { name: 'curl' }).click() },
    ],
  },
  '/w/$ws/tokens': { url: `/w/${f.long.slug}/tokens`, heading: 'Tokens', tables: [['tokens.status']], cases: tokenCases('{ws}', 'New token') },
  '/w/$ws/team': {
    url: `/w/${f.long.slug}/team`,
    heading: 'Team',
    tables: [['team.role']],
    cases: [
      { name: 'role list', act: (page) => list(page, 'Role') },
      { name: 'member menu', act: rowMenu },
      {
        name: 'remove member',
        act: async (page) => {
          await rowMenu(page)
          await item(page, 'Remove from workspace')
          await expect(page.getByRole('dialog').getByText(/management token that still works/)).toBeVisible()
        },
      },
      {
        name: 'sign-in link',
        act: async (page) => {
          await rowMenu(page)
          await item(page, 'New sign-in link')
          await dialog(page, new RegExp(f.long.email))
        },
      },
      {
        name: 'add member refused',
        overrides: { 'POST {ws}/members': refused },
        act: async (page) => {
          await opens('Add member', 'Add member')(page)
          await page.getByLabel('Email').fill(f.long.email)
          await page.getByRole('dialog').getByRole('button', { name: 'Add member' }).click()
          await alertText(page)
        },
      },
    ],
  },
  '/w/$ws/settings': {
    url: `/w/${f.long.slug}/settings`,
    heading: 'Settings',
    cases: [
      {
        name: 'refused',
        overrides: { 'PATCH {ws}/settings': refused },
        act: async (page) => {
          await button(page, 'Save').click()
          await alertText(page)
        },
      },
      {
        name: 'add language',
        act: async (page) => {
          await button(page, 'Add language').click()
          await expect(page.getByRole('listbox')).toBeVisible()
        },
      },
    ],
  },
  '/w/$ws/settings/appearance': {
    url: `/w/${f.long.slug}/settings/appearance`,
    heading: 'Settings',
    cases: [
      {
        name: 'invalid colour',
        act: async (page) => {
          await page.getByLabel('Accent', { exact: true }).first().fill('blue')
          await expect(page.getByText('Use a colour like #0E7A6D.')).toBeVisible()
        },
      },
    ],
  },
}
