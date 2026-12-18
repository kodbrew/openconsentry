import { describe, expect, it } from 'vitest'
import { renderToStaticMarkup } from 'react-dom/server'
import { I18nProvider } from '@/i18n'
import { PeopleTable } from '@/routes/admin'
import type { User } from '@/lib/types'

const user = (p: Partial<User>): User => ({
  id: '00000000-0000-4000-8000-000000000001',
  email: 'sam@example.com',
  name: 'Sam Patel',
  has_password: true,
  is_superadmin: false,
  sso: false,
  disabled_at: null,
  last_login_at: null,
  created_at: '2026-12-01T09:00:00Z',
  ...p,
})

describe('PeopleTable', () => {
  const html = renderToStaticMarkup(
    <I18nProvider locale="en">
      <PeopleTable
        users={[user({}), user({ id: '00000000-0000-4000-8000-000000000002', email: 'ada@example.com', name: 'Ada', is_superadmin: true })]}
        meId="00000000-0000-4000-8000-000000000002"
        localAuth
        onUpdate={() => {}}
        onReset={() => {}}
      />
    </I18nProvider>,
  )

  it('renders a card list below md and a table from md up', () => {
    expect(html).toContain('data-people-cards')
    expect(html).toContain('md:hidden')
    expect(html).toContain('<table')
    expect(html).toContain('hidden md:block')
    expect(html.match(/<li /g)).toHaveLength(2)
    expect(html.match(/<tr/g)).toHaveLength(3)
  })

  it('keeps the actions in both views, but not on your own row', () => {
    // Sam's row has a menu in the card and in the table; the signed-in row has none.
    expect(html.match(/aria-label="More actions"/g) ?? []).toHaveLength(2)
  })
})
