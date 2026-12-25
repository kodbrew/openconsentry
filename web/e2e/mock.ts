// The panel's API, answered in the browser. A request it does not know is recorded, and the test fails on it.
import type { Page, Route } from '@playwright/test'
import type { Role } from '../src/lib/types'
import * as f from './fixtures'

/**
 * full: long data everywhere. empty: lists without rows. error: the data requests are refused. loading: they are never
 * answered. viewer: like full, signed in with the least role.
 */
export type State = 'full' | 'empty' | 'error' | 'loading' | 'viewer'

/** Answers for one case that differ from the state's, by "METHOD /path" ({ws} is the workspace's root). */
export type Overrides = Record<string, unknown>

export class Refusal {
  constructor(
    readonly status: number,
    readonly code: string,
    readonly details?: Record<string, unknown>,
  ) {}
}

const ws = `/api/v1/workspaces/${f.long.slug}`
/** Requests the shell and the sign-in pages need in every state. */
const always = /^\/api\/(me|auth\/.*)$/

function answers(state: State): Record<string, unknown> {
  const role: Role = state === 'viewer' ? 'viewer' : 'admin'
  const none = state === 'empty'
  const list = <T>(rows: T[]) => (none ? [] : rows)
  const version = (n: number) => ({ version: f.versions.find((v) => v.number === n), contents: f.contents(n) })
  return {
    'GET /api/me': none ? { ...f.me(role), user: f.user({ name: '' }) } : f.me(role),
    'GET /api/auth/config': { local: true, oidc: true, oidc_label: 'Sign in with the single sign-on of your company', version: '0.3.0' },
    'GET /api/auth/first-run': { state: 'done' },
    'POST /api/auth/setup/peek': { email: f.long.email, name: f.long.person, purpose: 'setup' },

    'GET /api/v1/workspaces': { workspaces: list([f.workspace(), { ...f.workspace(), id: 'old', name: 'Old', slug: 'old', archived_at: '2026-12-01T09:00:00Z' }]) },
    'GET /api/v1/users': { users: none ? [f.user()] : f.users },
    'GET /api/v1/tokens': { tokens: list(f.tokens) },
    'POST /api/v1/tokens': { token: f.tokens[0], secret: f.secret },
    [`POST /api/v1/users/${f.ids.member}/password-link`]: { password_link: f.passwordLink },

    'GET {ws}/overview': { stats: none ? f.emptyStats : f.stats, recent_events: list(f.events.slice(0, 8)), role },
    'GET {ws}/documents': { documents: list(f.documents) },
    [`GET {ws}/documents/${f.ids.document}`]: f.documentDetail(role),
    [`GET {ws}/documents/${f.ids.document}/versions/1`]: version(1),
    [`GET {ws}/documents/${f.ids.document}/versions/2`]: version(2),
    [`GET {ws}/documents/${f.ids.document}/versions/3`]: version(3),
    'POST /api/panel/workspaces/{slug}/placeholder-preview': {
      body_html: f.contents(3)[0].body_html.replace(/\{\{(\w+)\}\}/g, (_, name: string) => f.previewValues[name]),
      values: f.previewValues,
    },
    'GET {ws}/gates': { gates: list(f.gates) },
    [`GET {ws}/gates/${f.ids.gate}`]: none ? { ...f.gates[0], documents: [] } : f.gates[0],
    [`POST {ws}/gates/${f.ids.gate}/preview`]: f.gateResult,
    'GET {ws}/customers': { customers: list(f.customers) },
    [`GET {ws}/customers/${f.ids.customer}`]: { customer: f.customer, documents: list(f.customerDocuments), events: list(f.events.slice(0, 6)) },
    'GET {ws}/events': { events: list(f.events) },
    'POST {ws}/verify': f.chain(true),
    'GET {ws}/keys': { keys: list(f.keys) },
    'POST {ws}/keys': { key: f.keys[0], secret: f.secret },
    'GET {ws}/tokens': { tokens: list(f.tokens) },
    'POST {ws}/tokens': { token: f.tokens[0], secret: f.secret },
    [`POST {ws}/tokens/${f.tokens[0].id}/rotate`]: { token: f.tokens[0], secret: f.secret, rotated_from: f.tokens[1], workspaces_moved: 0 },
    'GET {ws}/members': { members: none ? f.members.slice(0, 1) : f.members, role, local_auth: true, oidc: true },
    [`GET {ws}/members/${f.ids.member}/created`]: {
      accounts: [{ id: 'a', email: f.long.email, name: '', created_at: '2026-12-01T09:00:00Z', last_login_at: null, still_member: true }],
      keys: f.keys.slice(0, 1),
      tokens: f.tokens.slice(0, 1),
    },
    [`POST {ws}/members/${f.ids.member}/password-link`]: { password_link: f.passwordLink },
    'GET {ws}/audit': { entries: list(f.entries) },
    'GET {ws}/appearance': { appearance: none ? {} : { light: { accent: '#EEEEEE', secondary_text: '#DDDDDD' }, corner_radius: 24, font_family: 'A font with a long family name' } },
  }
}

/** The answer with texts of ordinary length: the longest first, because an address holds the workspace's name. */
const shorten = (answer: unknown) => {
  const pairs = (Object.keys(f.long) as (keyof typeof f.long)[]).map((k) => [f.long[k], f.ordinary[k]]).sort((a, b) => b[0].length - a[0].length)
  return JSON.parse(pairs.reduce((s, [from, to]) => s.replaceAll(from, to), JSON.stringify(answer)))
}

/** Answers every API request of the page, and returns the ones it had no answer for. */
export async function mockAPI(page: Page, state: State, overrides: Overrides = {}, ordinary = false): Promise<string[]> {
  const missed: string[] = []
  const known = Object.fromEntries(
    Object.entries({ ...answers(state), ...overrides }).map(([k, v]) => [k.replace('{ws}', ws).replace('{slug}', f.long.slug), v]),
  )
  const refuse = (route: Route, r: Refusal) =>
    route.fulfill({ status: r.status, json: { error: { code: r.code, message: `The server refused this request: ${f.long.word}`, details: r.details } } })
  await page.route(/^https?:\/\/[^/]+\/(api|auth)\//, async (route) => {
    const path = new URL(route.request().url()).pathname.replace(f.ordinary.slug, f.long.slug)
    const key = `${route.request().method()} ${path}`
    const overridden = Object.keys(overrides).some((k) => k.replace('{ws}', ws) === key)
    if (!overridden && !always.test(path) && state === 'loading') return // never answered
    if (!overridden && !always.test(path) && state === 'error') return refuse(route, new Refusal(403, 'forbidden'))
    const answer = known[key]
    if (answer === undefined) {
      missed.push(key)
      return refuse(route, new Refusal(400, 'not_mocked'))
    }
    if (answer instanceof Refusal) return refuse(route, answer)
    return route.fulfill({ json: ordinary ? shorten(answer) : answer })
  })
  return missed
}
