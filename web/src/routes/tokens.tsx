import { useI18n } from '@/i18n'
import { can, useWorkspace } from '@/lib/session'
import { PageHeader } from '@/components/shell'
import { TokensPanel } from '@/components/tokens'
import { Panel } from '@/components/ui/misc'

/** The workspace's management tokens, for its admins. */
export function TokensPage() {
  const { t } = useI18n()
  const { ws, role } = useWorkspace()
  return (
    <div className="space-y-6">
      <PageHeader title={t('nav.tokens')} description={t('tokens.description')} />
      {can(role, 'admin') ? (
        <TokensPanel kind="workspace" slug={ws.slug} role={role} />
      ) : (
        <Panel>
          <p className="px-4 py-3 text-[13px] text-muted">{t('tokens.adminOnly')}</p>
        </Panel>
      )}
    </div>
  )
}
