import { describe, expect, it, vi } from 'vitest'
import { renderToStaticMarkup } from 'react-dom/server'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { I18nProvider } from '@/i18n'
import { WorkspaceTable } from '@/routes/admin'
import { TokensPanel } from '@/components/tokens'
import type { MgmtToken } from '@/lib/tokens'
import type { Workspace } from '@/lib/types'

// Links need a router; a plain anchor is enough for markup checks.
vi.mock('@tanstack/react-router', async (orig) => ({
  ...(await orig<typeof import('@tanstack/react-router')>()),
  Link: ({ children, className }: { children: React.ReactNode; className?: string }) => <a className={className}>{children}</a>,
}))

const workspace = (p: Partial<Workspace>): Workspace => ({
  id: '00000000-0000-4000-8000-000000000001',
  slug: 'acme-demo',
  name: 'Acme Demo',
  default_language: 'en',
  languages: ['en', 'de'],
  allowed_origins: [],
  network_retention_days: null,
  ai_translation: false,
  appearance: {},
  created_at: '2026-12-01T09:00:00Z',
  archived_at: null,
  ...p,
})

describe('WorkspaceTable', () => {
  const html = renderToStaticMarkup(
    <I18nProvider locale="en">
      <WorkspaceTable
        workspaces={[workspace({}), workspace({ id: '00000000-0000-4000-8000-000000000002', slug: 'old', name: 'Old', archived_at: '2026-12-02T09:00:00Z' })]}
        toggling={null}
        onTranslate={() => {}}
        onArchive={() => {}}
      />
    </I18nProvider>,
  )

  it('renders a card list below md and a table from md up', () => {
    expect(html).toContain('data-workspace-cards')
    expect(html).toContain('md:hidden')
    expect(html).toContain('<table')
    expect(html).toContain('hidden md:block')
    expect(html.match(/<li /g)).toHaveLength(2)
    expect(html.match(/<tr/g)).toHaveLength(3)
  })

  it('keeps the row actions in both views', () => {
    expect(html.match(/Archive<\/button>/g)).toHaveLength(2)
    expect(html.match(/Restore<\/button>/g)).toHaveLength(2)
  })
})

describe('TokensPanel new token button', () => {
  const token: MgmtToken = {
    id: '00000000-0000-4000-8000-000000000001',
    workspace_id: null,
    name: 'provisioner',
    prefix: 'oc_mgmt_aaaaaa',
    scopes: ['read'],
    created_by_user: null,
    created_by_email: 'owner@example.org',
    created_via: 'panel',
    created_at: '2026-12-01T09:00:00Z',
    expires_at: null,
    last_used_at: null,
    revoked_at: null,
  } as MgmtToken
  const render = (kind: 'instance' | 'workspace', tokens: MgmtToken[]) => {
    const qc = new QueryClient()
    qc.setQueryData(kind === 'instance' ? ['instance-tokens'] : ['tokens', 'acme-demo'], { tokens })
    return renderToStaticMarkup(
      <QueryClientProvider client={qc}>
        <I18nProvider locale="en">
          <TokensPanel kind={kind} slug="acme-demo" role="admin" />
        </I18nProvider>
      </QueryClientProvider>,
    )
  }
  const count = (h: string) => h.match(/New token/g)?.length ?? 0

  it.each(['instance', 'workspace'] as const)('shows exactly one on the %s list, empty or not', (kind) => {
    expect(count(render(kind, []))).toBe(1)
    expect(count(render(kind, [token]))).toBe(1)
  })
})
