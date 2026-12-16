import { useEffect, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { ExternalLink, Globe } from 'lucide-react'
import { put } from '@/lib/api'
import { useWsApi } from '@/lib/ws'
import { can } from '@/lib/session'
import type { DocumentDetail, Role } from '@/lib/types'
import { useI18n } from '@/i18n'
import { CopyButton } from '@/components/copy'
import { Button } from '@/components/ui/button'
import { Dialog } from '@/components/ui/dialog'
import { Input } from '@/components/ui/field'
import { Panel, PanelHeader } from '@/components/ui/misc'
import { Switch } from '@/components/ui/switch'

// The same shape as a workspace slug.
const slugRe = /^[a-z0-9]([a-z0-9-]{0,38}[a-z0-9])?$/

/**
 * The document's public page, /doc/{workspace}/{slug}: a page anyone with the
 * link can read, off by default. Changing the slug breaks the old link, so the
 * panel asks first.
 */
export function PublicLinkCard({ detail: d, role }: { detail: DocumentDetail; role: Role }) {
  const { t } = useI18n()
  const api = useWsApi()
  const qc = useQueryClient()
  const doc = d.document
  const url = doc.public_url
  const [busy, setBusy] = useState(false)
  const [slug, setSlug] = useState(doc.public_slug ?? '')
  const [confirming, setConfirming] = useState(false)
  useEffect(() => setSlug(doc.public_slug ?? ''), [doc.public_slug])
  const canChange = can(role, 'publisher') && !doc.archived_at
  const changed = doc.public_slug !== null && slug !== doc.public_slug
  const valid = slugRe.test(slug)
  // The address up to the slug, from the link itself when it is on.
  const prefix = url && doc.public_slug ? url.slice(0, url.length - doc.public_slug.length) : `/doc/${api.slug}/`

  const refresh = () => {
    void qc.invalidateQueries({ queryKey: ['document', api.slug, doc.id] })
    void qc.invalidateQueries({ queryKey: ['documents', api.slug] })
  }
  const send = async (body: { enabled?: boolean; slug?: string }, done: string) => {
    setBusy(true)
    try {
      await put(api.path(`/documents/${doc.id}/public-link`), body)
      toast.success(done)
      setConfirming(false)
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
            checked={doc.public_enabled}
            disabled={!canChange || busy}
            onCheckedChange={(on) => void send({ enabled: on }, on ? t('publicLink.turnedOn') : t('publicLink.turnedOff'))}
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
          </>
        ) : (
          <p className="text-[12.5px] text-muted">{t('publicLink.offHint')}</p>
        )}
        {doc.public_slug !== null && (
          <form
            className="space-y-1.5"
            onSubmit={(e) => {
              e.preventDefault()
              if (changed && valid) setConfirming(true)
            }}
          >
            <label htmlFor="public-slug" className="block text-[12.5px] font-medium">
              {t('publicLink.slug')}
            </label>
            <div className="flex items-center gap-2">
              <div className="flex min-w-0 flex-1 items-center rounded-md border border-rule-strong bg-sheet focus-within:outline-2 focus-within:outline-focus">
                <span className="max-w-[45%] shrink truncate pl-2.5 font-mono text-[12px] text-muted" title={prefix}>
                  {prefix.replace(/^https?:\/\//, '')}
                </span>
                <Input
                  id="public-slug"
                  value={slug}
                  onChange={(e) => setSlug(e.target.value.toLowerCase())}
                  disabled={!canChange || busy}
                  maxLength={40}
                  spellCheck={false}
                  autoComplete="off"
                  aria-invalid={changed && !valid}
                  className="h-8 min-w-0 flex-1 border-0 bg-transparent pl-0.5 font-mono text-[12px] focus-visible:outline-none"
                />
              </div>
              {canChange && (
                <Button size="sm" type="submit" disabled={!changed || !valid || busy}>
                  {t('common.save')}
                </Button>
              )}
            </div>
            <p className={changed && !valid ? 'text-[12px] text-rose' : 'text-[12px] text-muted'}>
              {changed && !valid ? t('publicLink.slugInvalid') : t('publicLink.slugHint')}
            </p>
          </form>
        )}
        {!can(role, 'publisher') && <p className="text-[12px] text-muted">{t('publicLink.publisherOnly')}</p>}
      </div>
      <Dialog
        open={confirming}
        onOpenChange={setConfirming}
        title={t('publicLink.slugChangeTitle')}
        description={t('publicLink.slugChangeHint')}
        footer={
          <>
            <Button onClick={() => setConfirming(false)}>{t('common.cancel')}</Button>
            <Button variant="danger" loading={busy} onClick={() => void send({ slug }, t('publicLink.slugChanged'))}>
              {t('publicLink.slugChangeConfirm')}
            </Button>
          </>
        }
      >
        <p className="font-mono text-[12px] break-all">
          <span className="text-muted line-through">{prefix.replace(/^https?:\/\//, '') + doc.public_slug}</span>
          <br />
          {prefix.replace(/^https?:\/\//, '') + slug}
        </p>
      </Dialog>
    </Panel>
  )
}
