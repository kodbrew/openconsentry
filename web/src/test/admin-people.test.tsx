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

  it('renders each person once, at every width', () => {
    expect(html.match(/<tr/g)).toHaveLength(3)
    expect(html.match(/sam@example\.com/g)).toHaveLength(1)
  })

  it('shows when each account was created, with the column and in a card', () => {
    expect(html.match(/<th[^>]*>Created<\/th>/g)).toHaveLength(1)
    expect(html.match(/>Created<\/span>/g)).toHaveLength(2)
    expect(html.match(/1 Dec 2026/g)).toHaveLength(2)
  })

  it('has the actions, but not on your own row', () => {
    expect(html.match(/aria-label="More actions"/g) ?? []).toHaveLength(1)
  })
})
