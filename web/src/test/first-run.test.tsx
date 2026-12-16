import { describe, expect, it } from 'vitest'
import { renderToStaticMarkup } from 'react-dom/server'
import { ApiError } from '@/lib/api'
import { I18nProvider, type Locale } from '@/i18n'
import { en } from '@/i18n/en'
import { closesAtLabel, firstRunOutcome, isHostNotAllowed, validateFirstAdmin, type FirstAdminForm } from '@/lib/firstrun'
import { FirstRunView, type FirstRunViewProps } from '@/routes/first-run'

const good: FirstAdminForm = {
  email: 'owner@example.org',
  name: 'Owner',
  password: 'a long enough password',
  password_confirm: 'a long enough password',
}

const view = (p: Partial<FirstRunViewProps>, locale: Locale = 'en') =>
  renderToStaticMarkup(
    <I18nProvider locale={locale}>
      <FirstRunView screen="form" form={good} errors={{}} {...p} />
    </I18nProvider>,
  )

describe('first-run screen', () => {
  it('shows the form with every field and when it closes', () => {
    const html = view({ closesAt: '2026-12-17T09:15:00Z' })
    expect(html).toContain('data-first-run="form"')
    expect(html).toContain('Create the first administrator')
    for (const label of ['Email', 'Name', 'Password', 'Repeat the password']) expect(html).toContain(`>${label}</label>`)
    expect(html.toLowerCase()).toContain('autocomplete="new-password"')
    expect(html.toLowerCase()).toContain('minlength="12"')
    expect(html).toContain('At least 12 characters.')
    expect(html).toContain('This screen is open until')
    expect(html).toContain(closesAtLabel('2026-12-17T09:15:00Z', 'en-GB'))
    expect(html).toContain('Create administrator and sign in')
    expect(html).not.toContain(en['firstRun.timedOut'])
    expect(html).not.toContain('aria-invalid="true"')
  })

  it('shows a busy form while the status loads', () => {
    const html = view({ screen: 'loading' })
    expect(html).toContain('aria-busy="true"')
    expect(html).not.toContain('This screen is open until')
  })

  it('shows field errors next to their fields', () => {
    const errors = validateFirstAdmin({ email: 'nope', name: '', password: 'short', password_confirm: 'other' })
    const html = view({ errors })
    expect(html).toContain('This is not an email address.')
    expect(html).toContain('At least 12 characters.')
    expect(html).toContain('The two passwords differ.')
    expect(html.match(/aria-invalid="true"/g)).toHaveLength(3)
  })

  it('shows a server error above the form', () => {
    const html = view({ error: new ApiError(429, 'rate_limited', 'too many attempts; try again in a few minutes') })
    expect(html).toContain('too many attempts; try again in a few minutes')
    expect(html).toContain('<form')
  })

  it('shows the timed-out note instead of the form', () => {
    const html = view({ screen: 'timed_out' })
    expect(html).toContain('data-first-run="timed_out"')
    expect(html).toContain('Setup timed out')
    expect(html).toContain('Setup timed out. Restart the container to open it again.')
    expect(html).not.toContain('<form')
  })

  it('tells to open the panel by IP address or over https on a host name over http', () => {
    const html = view({ screen: 'host' })
    expect(html).toContain('data-first-run="host"')
    expect(html).toContain('For the first setup, open the panel by its IP address or over https.')
    expect(html).not.toContain('<form')
  })

  it('shows "already set up" with the way to the sign-in', () => {
    const html = view({ screen: 'done' })
    expect(html).toContain('data-first-run="done"')
    expect(html).toContain('Already set up')
    expect(html).toContain('href="/login"')
    expect(html).not.toContain('<form')
  })

  it('speaks Turkish too', () => {
    expect(view({}, 'tr')).toContain('İlk yöneticiyi oluşturun')
    expect(view({ screen: 'timed_out' }, 'tr')).toContain('Kurulum süresi doldu.')
  })
})

describe('first-run form checks', () => {
  it('accepts a complete form; the name is optional', () => {
    expect(validateFirstAdmin(good)).toEqual({})
    expect(validateFirstAdmin({ ...good, name: '' })).toEqual({})
  })

  it('needs an email address', () => {
    expect(validateFirstAdmin({ ...good, email: '  ' }).email).toBe('firstRun.emailMissing')
    expect(validateFirstAdmin({ ...good, email: 'owner@' }).email).toBe('firstRun.emailInvalid')
    expect(validateFirstAdmin({ ...good, email: ' owner@example.org ' }).email).toBeUndefined()
  })

  it('needs at least 12 and at most 256 characters, counted as characters', () => {
    const p = (password: string) => validateFirstAdmin({ ...good, password, password_confirm: password }).password
    expect(p('x'.repeat(11))).toBe('firstRun.passwordShort')
    expect(p('x'.repeat(12))).toBeUndefined()
    expect(p('ğ'.repeat(12))).toBeUndefined()
    expect(p('x'.repeat(257))).toBe('firstRun.passwordLong')
  })

  it('needs the same password twice', () => {
    expect(validateFirstAdmin({ ...good, password_confirm: good.password + '!' }).password_confirm).toBe('firstRun.mismatch')
  })

  it('caps the name at 200 characters', () => {
    expect(validateFirstAdmin({ ...good, name: 'n'.repeat(201) }).name).toBe('firstRun.nameTooLong')
  })
})

describe('first-run outcomes', () => {
  it('maps the server refusals to screens', () => {
    expect(firstRunOutcome(new ApiError(409, 'already_set_up', 'x'))).toBe('done')
    expect(firstRunOutcome(new ApiError(410, 'setup_timed_out', 'x'))).toBe('timed_out')
    expect(firstRunOutcome(new ApiError(403, 'first_run_host_not_allowed', 'x'))).toBe('host')
    expect(firstRunOutcome(new ApiError(403, 'forbidden', 'cross-origin request rejected'))).toBe('error')
    expect(firstRunOutcome(new Error('network'))).toBe('error')
    expect(isHostNotAllowed(new ApiError(403, 'first_run_host_not_allowed', 'x'))).toBe(true)
    expect(isHostNotAllowed(new ApiError(403, 'forbidden', 'x'))).toBe(false)
  })

  it('formats the closing time, and nothing for a missing or bad one', () => {
    expect(closesAtLabel(undefined)).toBe('')
    expect(closesAtLabel('not a date')).toBe('')
    expect(closesAtLabel('2026-12-17T09:15:00Z', 'en-GB')).toMatch(/^\d{2}:\d{2}$/)
  })
})
