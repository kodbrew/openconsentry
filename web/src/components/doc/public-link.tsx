import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { ExternalLink, Globe, RefreshCw } from 'lucide-react'
import { post, put } from '@/lib/api'
import { useWsApi } from '@/lib/ws'
import { can } from '@/lib/session'
import type { DocumentDetail, Role } from '@/lib/types'
import { useI18n } from '@/i18n'
import { CopyButton } from '@/components/copy'
import { Button } from '@/components/ui/button'
import { Dialog } from '@/components/ui/dialog'
import { Panel, PanelHeader } from '@/components/ui/misc'
import { Switch } from '@/components/ui/switch'

/**
 * The document's public page: a link anyone can open to read the versions in
 * effect, off by default. A new link replaces the old one, which stops working.
 */
export function PublicLinkCard({ detail: d, role }: { detail: DocumentDetail; role: Role }) {
  const { t } = useI18n()
  const api = useWsApi()
  const qc = useQueryClient()
  const [busy, setBusy] = useState(false)
  const [confirming, setConfirming] = useState(false)
  const doc = d.document
  const url = doc.public_url
  const canChange = can(role, 'publisher') && !doc.archived_at
  const refresh = () => {
    void qc.invalidateQueries({ queryKey: ['document', api.slug, doc.id] })
    void qc.invalidateQueries({ queryKey: ['documents', api.slug] })
  }
  const toggle = async (on: boolean) => {
    setBusy(true)
    try {
      await put(api.path(`/documents/${doc.id}/public-link`), { enabled: on })
      toast.success(on ? t('publicLink.turnedOn') : t('publicLink.turnedOff'))
      refresh()
    } catch (e) {
      toast.error((e as Error).message)
    } finally {
      setBusy(false)
    }
  }
  const regenerate = async () => {
    setBusy(true)
    try {
      await post(api.path(`/documents/${doc.id}/public-link/regenerate`))
      setConfirming(false)
      toast.success(t('publicLink.regenerated'))
      refresh()
    } catch (e) {
      toast.error((e as Error).message)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Panel>
      <PanelHeader
        title={
          <span className="inline-flex items-center gap-1.5">
            <Globe className="size-3.5 text-muted" />
            {t('publicLink.title')}
          </span>
        }
        actions={
          <Switch
            checked={!!url}
            disabled={!canChange || busy}
            onCheckedChange={(on) => void toggle(on)}
            aria-label={t('publicLink.title')}
          />
        }
      />
      <div className="space-y-3 px-4 py-3 text-[13px]">
        {url ? (
          <>
            <div className="flex items-center gap-1 rounded-md border border-rule bg-wash/60 py-1 pr-1 pl-2.5">
              <a href={url} target="_blank" rel="noopener noreferrer" className="min-w-0 flex-1 truncate font-mono text-[12px] text-ink-2 hover:underline" title={url}>
                {url.replace(/^https?:\/\//, '')}
              </a>
              <CopyButton value={url} />
              <a
                href={url}
                target="_blank"
                rel="noopener noreferrer"
                className="inline-flex items-center rounded px-1.5 py-1 text-muted hover:bg-wash hover:text-ink"
                aria-label={t('publicLink.open')}
              >
                <ExternalLink className="size-3.5" />
              </a>
            </div>
            <p className="text-[12.5px] text-muted">{d.current_version_id ? t('publicLink.onHint') : t('publicLink.noVersionHint')}</p>
            {canChange && (
              <Button size="sm" onClick={() => setConfirming(true)} disabled={busy}>
                <RefreshCw />
                {t('publicLink.regenerate')}
              </Button>
            )}
          </>
        ) : (
          <p className="text-[12.5px] text-muted">{t('publicLink.offHint')}</p>
        )}
        {!can(role, 'publisher') && <p className="text-[12px] text-muted">{t('publicLink.publisherOnly')}</p>}
      </div>
      <Dialog
        open={confirming}
        onOpenChange={setConfirming}
        title={t('publicLink.regenerateTitle')}
        description={t('publicLink.regenerateHint')}
        footer={
          <>
            <Button onClick={() => setConfirming(false)}>{t('common.cancel')}</Button>
            <Button variant="danger" loading={busy} onClick={() => void regenerate()}>
              {t('publicLink.regenerateConfirm')}
            </Button>
          </>
        }
      />
    </Panel>
  )
}
