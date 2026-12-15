import { useState, type FormEvent } from 'react'
import { Link, useNavigate } from '@tanstack/react-router'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Archive, FileText, Plus } from 'lucide-react'
import { get, post } from '@/lib/api'
import { useWsApi } from '@/lib/ws'
import { cn } from '@/lib/utils'
import { can, useWorkspace } from '@/lib/session'
import type { Document, DocumentSummary } from '@/lib/types'
import { useI18n } from '@/i18n'
import { PageHeader } from '@/components/shell'
import { VersionBadge } from '@/components/status'
import { Table, TableSkeleton, Td, Th, Tr } from '@/components/table'
import { Button } from '@/components/ui/button'
import { Dialog } from '@/components/ui/dialog'
import { Field, Input, Textarea } from '@/components/ui/field'
import { Badge, Empty, ErrorNote, Mono, Panel, Segmented } from '@/components/ui/misc'

export function DocumentsPage() {
  const { t, date } = useI18n()
  const { role, base, ws } = useWorkspace()
  const api = useWsApi()
  const navigate = useNavigate()
  const [archived, setArchived] = useState<'active' | 'archived'>('active')
  const [creating, setCreating] = useState(false)
  const q = useQuery({
    queryKey: ['documents', api.slug, archived],
    queryFn: () => get<{ documents: DocumentSummary[] }>(api.path('/documents' + (archived === 'archived' ? '?archived=1' : ''))),
    // Switching between active and archived keeps the old rows until the new ones arrive.
    placeholderData: (prev, prevQuery) => (prevQuery?.queryKey[1] === api.slug ? prev : undefined),
  })

  return (
    <div className="space-y-6">
      <PageHeader
        title={t('nav.documents')}
        description={t('documents.description')}
        actions={
          can(role, 'editor') && (
            <Button variant="primary" onClick={() => setCreating(true)}>
              <Plus />
              {t('documents.new')}
            </Button>
          )
        }
      />
      <Segmented
        value={archived}
        onChange={setArchived}
        options={[
          { value: 'active', label: t('documents.active') },
          { value: 'archived', label: t('documents.archived') },
        ]}
      />
      <Panel className={cn('transition-opacity', q.isPlaceholderData && 'opacity-60')}>
        {q.isError ? (
          <div className="p-4">
            <ErrorNote error={q.error} />
          </div>
        ) : !q.data ? (
          <TableSkeleton
            rows={3}
            columns={[
              { label: t('documents.name'), bar: 'w-44', sub: 'w-24' },
              { label: t('documents.inEffect'), bar: 'w-36' },
              { label: t('documents.pending'), bar: 'w-24' },
              { label: t('documents.gates'), className: 'text-right', bar: 'w-4' },
            ]}
          />
        ) : q.data.documents.length === 0 ? (
          archived === 'archived' ? (
            <Empty icon={<Archive />} title={t('documents.noArchived')}>
              {t('documents.noArchivedHint')}
            </Empty>
          ) : (
            <Empty
              icon={<FileText />}
              title={t('documents.empty')}
              action={
                can(role, 'editor') && (
                  <Button variant="primary" size="sm" onClick={() => setCreating(true)}>
                    <Plus />
                    {t('documents.new')}
                  </Button>
                )
              }
            >
              {can(role, 'editor') ? t('documents.emptyHint') : t('documents.emptyHintViewer')}
            </Empty>
          )
        ) : (
          <Table>
            <thead>
              <tr>
                <Th>{t('documents.name')}</Th>
                <Th>{t('documents.inEffect')}</Th>
                <Th>{t('documents.pending')}</Th>
                <Th className="text-right">{t('documents.gates')}</Th>
              </tr>
            </thead>
            <tbody>
              {q.data.documents.map((d) => (
                <Tr key={d.id} onClick={() => navigate({ to: `${base}/documents/${d.id}` })}>
                  <Td>
                    <Link to="/w/$ws/documents/$id" params={{ ws: ws.slug, id: d.id }} className="font-medium hover:underline" onClick={(e) => e.stopPropagation()}>
                      {d.name}
                    </Link>
                    <div className="mt-0.5 flex items-center gap-2 text-[12.5px] text-muted">
                      <Mono className="text-muted">{d.key}</Mono>
                      {d.kind && <span>{d.kind}</span>}
                    </div>
                  </Td>
                  <Td>
                    {d.current ? (
                      <span className="flex items-center gap-2">
                        <VersionBadge state="current" />
                        <span className="tabular-nums">v{d.current.number}</span>
                        <span className="text-[12.5px] text-muted">{t('documents.since', { date: date(d.current.effective_at) })}</span>
                      </span>
                    ) : (
                      <Badge tone="amber">{t('documents.notPublished')}</Badge>
                    )}
                  </Td>
                  <Td>
                    <span className="flex flex-wrap gap-1.5">
                      {d.scheduled && (
                        <Badge tone="amber">{t('documents.scheduledFor', { v: d.scheduled.number, date: date(d.scheduled.effective_at) })}</Badge>
                      )}
                      {d.draft && <Badge>{t('documents.draftV', { v: d.draft.number })}</Badge>}
                      {!d.scheduled && !d.draft && <span className="text-muted">—</span>}
                    </span>
                  </Td>
                  <Td className="text-right tabular-nums">{d.gate_count}</Td>
                </Tr>
              ))}
            </tbody>
          </Table>
        )}
      </Panel>
      <CreateDocumentDialog open={creating} onOpenChange={setCreating} />
    </div>
  )
}

function CreateDocumentDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const { t } = useI18n()
  const { base } = useWorkspace()
  const api = useWsApi()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const [name, setName] = useState('')
  const [key, setKey] = useState('')
  const [keyTouched, setKeyTouched] = useState(false)
  const [kind, setKind] = useState('')
  const [description, setDescription] = useState('')
  const [err, setErr] = useState<unknown>(null)
  const [busy, setBusy] = useState(false)

  const slugify = (s: string) =>
    s
      .toLowerCase()
      .normalize('NFKD')
      .replace(/[̀-ͯ]/g, '')
      .replace(/ı/g, 'i')
      .replace(/[^a-z0-9]+/g, '-')
      .replace(/^-+|-+$/g, '')
      .slice(0, 60)

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setErr(null)
    try {
      const d = await post<Document>(api.path('/documents'), { name, key, kind, description })
      await qc.invalidateQueries({ queryKey: ['documents', api.slug] })
      onOpenChange(false)
      navigate({ to: `${base}/documents/${d.id}`, search: { tab: 'edit' } })
    } catch (e) {
      setErr(e)
    } finally {
      setBusy(false)
    }
  }

  return (
    <Dialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('documents.new')}
      description={t('documents.newHint')}
      footer={
        <>
          <Button onClick={() => onOpenChange(false)}>{t('common.cancel')}</Button>
          <Button variant="primary" type="submit" form="new-doc" loading={busy}>
            {t('documents.create')}
          </Button>
        </>
      }
    >
      <form id="new-doc" onSubmit={submit} className="space-y-4">
        <ErrorNote error={err} />
        <Field label={t('documents.name')}>
          {(id) => (
            <Input
              id={id}
              required
              autoFocus
              value={name}
              placeholder={t('documents.namePlaceholder')}
              onChange={(e) => {
                setName(e.target.value)
                if (!keyTouched) setKey(slugify(e.target.value))
              }}
            />
          )}
        </Field>
        <Field label={t('documents.key')} hint={t('documents.keyHint')}>
          {(id) => (
            <Input
              id={id}
              required
              className="font-mono"
              value={key}
              pattern="[a-z0-9]([a-z0-9_\-]{0,62}[a-z0-9])?"
              onChange={(e) => {
                setKeyTouched(true)
                setKey(e.target.value)
              }}
            />
          )}
        </Field>
        <Field label={t('documents.kind')} hint={t('documents.kindHint')}>
          {(id) => <Input id={id} value={kind} onChange={(e) => setKind(e.target.value)} />}
        </Field>
        <Field label={t('documents.descriptionLabel')}>
          {(id) => <Textarea id={id} value={description} onChange={(e) => setDescription(e.target.value)} />}
        </Field>
      </form>
    </Dialog>
  )
}
