import { Navigate, Link } from '@tanstack/react-router'
import { Building2 } from 'lucide-react'
import { useMe } from '@/lib/session'
import { useI18n } from '@/i18n'
import { Button } from '@/components/ui/button'
import { Empty, Panel } from '@/components/ui/misc'

export function HomePage() {
  const { t } = useI18n()
  const me = useMe().data!
  let last: string | null = null
  try {
    last = localStorage.getItem('oc.lastWorkspace')
  } catch {
    /* ignore */
  }
  const target = me.workspaces.find((w) => w.slug === last && !w.archived_at) ?? me.workspaces.find((w) => !w.archived_at)
  if (target) return <Navigate to="/w/$ws" params={{ ws: target.slug }} replace />
  return (
    <Panel className="mx-auto mt-10 max-w-xl">
      <Empty
        icon={<Building2 />}
        title={t('home.emptyTitle')}
        action={
          me.user.is_superadmin ? (
            <Button asChild variant="primary">
              <Link to="/admin">{t('home.createWorkspace')}</Link>
            </Button>
          ) : undefined
        }
      >
        {me.user.is_superadmin ? t('home.emptyAdmin') : t('home.emptyMember')}
      </Empty>
    </Panel>
  )
}
