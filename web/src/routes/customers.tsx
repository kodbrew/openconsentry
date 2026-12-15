import { useState } from 'react'
import { Link, useNavigate, useParams, useSearch } from '@tanstack/react-router'
import { useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { ArrowLeft, Download, Search, ShieldOff, UsersRound } from 'lucide-react'
import { get, post } from '@/lib/api'
import { useWsApi } from '@/lib/ws'
import { can, useWorkspace } from '@/lib/session'
import type { ConsentEvent, Customer, CustomerRow, DocumentState, DocumentSummary } from '@/lib/types'
import { useI18n } from '@/i18n'
import { PageHeader } from '@/components/shell'
import { ActionBadge, DocStatusBadge } from '@/components/status'
import { Table, Td, Th, Tr } from '@/components/table'
import { EventDetail } from '@/routes/evidence'
import { Button } from '@/components/ui/button'
import { Dialog } from '@/components/ui/dialog'
import { Field, Input, NativeSelect } from '@/components/ui/field'
import { Badge, Empty, ErrorNote, Mono, Panel, PanelHeader, Skeleton } from '@/components/ui/misc'

type ListSearch = { q?: string; status?: 'outdated' | 'current'; document?: string; doc_status?: string }

export function CustomersPage() {
  const { t, relative, number } = useI18n()
  const { base } = useWorkspace()
  const api = useWsApi()
  const navigate = useNavigate()
  const search = useSearch({ strict: false }) as ListSearch
  const [text, setText] = useState(search.q ?? '')
  const setSearch = (patch: Partial<ListSearch>) =>
    navigate({ to: `${base}/customers`, search: { ...search, ...patch }, replace: true })
  const docs = useQuery({
    queryKey: ['documents', api.slug, 'active'],
    queryFn: () => get<{ documents: DocumentSummary[] }>(api.path('/documents')),
  })
  const q = useInfiniteQuery({
    queryKey: ['customers', api.slug, api.mode, search],
    initialPageParam: '',
    queryFn: ({ pageParam }) =>
      get<{ customers: CustomerRow[] }>(
        api.withMode('/customers', { q: search.q, status: search.status, document: search.document, doc_status: search.doc_status, before: pageParam || undefined }),
      ),
    getNextPageParam: (last) => (last.customers.length === 50 ? last.customers[last.customers.length - 1].last_seen_at : undefined),
  })
  const rows = q.data?.pages.flatMap((p) => p.customers) ?? []
  const filtered = !!(search.q || search.status || search.document)

  return (
    <div className="space-y-6">
      <PageHeader title={t('nav.customers')} description={t('customers.description')} />
      <div className="flex flex-wrap items-center gap-2">
        <form
          className="relative min-w-64 flex-1"
          onSubmit={(e) => {
            e.preventDefault()
            setSearch({ q: text.trim() || undefined })
          }}
        >
          <Search className="pointer-events-none absolute top-2.5 left-3 size-4 text-muted" />
          <Input className="pl-9" placeholder={t('customers.searchPlaceholder')} value={text} onChange={(e) => setText(e.target.value)} />
        </form>
        <NativeSelect
          aria-label={t('customers.filterStatus')}
          className="w-auto"
          value={search.status ?? ''}
          onChange={(e) => setSearch({ status: (e.target.value || undefined) as ListSearch['status'] })}
        >
          <option value="">{t('customers.allStatuses')}</option>
          <option value="current">{t('customers.upToDate')}</option>
          <option value="outdated">{t('customers.needsUpdate')}</option>
        </NativeSelect>
        <NativeSelect
          aria-label={t('customers.filterDocument')}
          className="w-auto"
          value={search.document ?? ''}
          onChange={(e) => setSearch({ document: e.target.value || undefined, doc_status: e.target.value ? search.doc_status ?? 'accepted' : undefined })}
        >
          <option value="">{t('customers.anyDocument')}</option>
          {docs.data?.documents.map((d) => (
            <option key={d.id} value={d.id}>
              {d.name}
            </option>
          ))}
        </NativeSelect>
        {search.document && (
          <NativeSelect
            aria-label={t('customers.filterDocStatus')}
            className="w-auto"
            value={search.doc_status ?? 'accepted'}
            onChange={(e) => setSearch({ doc_status: e.target.value })}
          >
            <option value="accepted">{t('status.accepted')}</option>
            <option value="outdated">{t('status.outdated')}</option>
            <option value="declined">{t('status.declined')}</option>
            <option value="withdrawn">{t('status.withdrawn')}</option>
            <option value="none">{t('status.missing')}</option>
          </NativeSelect>
        )}
      </div>
      <Panel>
        {q.isError ? (
          <div className="p-4">
            <ErrorNote error={q.error} />
          </div>
        ) : !q.data ? (
          <div className="space-y-2 p-4">
            <Skeleton className="h-8" />
            <Skeleton className="h-8" />
            <Skeleton className="h-8" />
          </div>
        ) : rows.length === 0 ? (
          <Empty icon={<UsersRound />} title={filtered ? t('customers.noMatch') : t('customers.empty')}>
            {!filtered && t('customers.emptyHint')}
          </Empty>
        ) : (
          <>
            <Table>
              <thead>
                <tr>
                  <Th>{t('customers.customer')}</Th>
                  <Th className="text-right">{t('customers.accepted')}</Th>
                  <Th className="text-right">{t('customers.outdated')}</Th>
                  <Th className="text-right">{t('customers.declined')}</Th>
                  <Th className="text-right">{t('customers.lastSeen')}</Th>
                </tr>
              </thead>
              <tbody>
                {rows.map((c) => (
                  <Tr key={c.id} onClick={() => navigate({ to: `${base}/customers/${c.id}` })}>
                    <Td>
                      <Mono className="text-ink">{c.external_id}</Mono>
                      {(c.display_name || c.email) && (
                        <div className="mt-0.5 text-[12.5px] text-muted">{[c.display_name, c.email].filter(Boolean).join(' · ')}</div>
                      )}
                    </Td>
                    <Td className="text-right tabular-nums">{number(c.accepted)}</Td>
                    <Td className={`text-right tabular-nums ${c.outdated > 0 ? 'text-amber' : 'text-muted'}`}>{number(c.outdated)}</Td>
                    <Td className={`text-right tabular-nums ${c.declined > 0 ? 'text-rose' : 'text-muted'}`}>{number(c.declined)}</Td>
                    <Td className="text-right text-muted">{relative(c.last_seen_at)}</Td>
                  </Tr>
                ))}
              </tbody>
            </Table>
            {q.hasNextPage && (
              <div className="border-t border-rule p-3 text-center">
                <Button size="sm" loading={q.isFetchingNextPage} onClick={() => q.fetchNextPage()}>
                  {t('common.loadMore')}
                </Button>
              </div>
            )}
          </>
        )}
      </Panel>
    </div>
  )
}

interface CustomerDetail {
  customer: Customer
  documents: DocumentState[]
  events: ConsentEvent[]
}

function stateOf(d: DocumentState) {
  if (d.action === 'accepted' && !d.is_current) return 'outdated' as const
  return d.action === '' ? ('missing' as const) : d.action
}

export function CustomerPage() {
  const { t, dateTime, relative } = useI18n()
  const { id } = useParams({ strict: false }) as { id: string }
  const { base, role, ws } = useWorkspace()
  const api = useWsApi()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const [erasing, setErasing] = useState(false)
  const [open, setOpen] = useState<ConsentEvent | null>(null)
  const q = useQuery({ queryKey: ['customer', api.slug, id], queryFn: () => get<CustomerDetail>(api.path(`/customers/${id}`)) })

  const exportJSON = async () => {
    try {
      const data = await get<unknown>(api.path(`/customers/${id}/export`))
      const url = URL.createObjectURL(new Blob([JSON.stringify(data, null, 2)], { type: 'application/json' }))
      const a = document.createElement('a')
      a.href = url
      a.download = `openconsentry-${api.slug}-${id}.json`
      a.click()
      URL.revokeObjectURL(url)
    } catch (e) {
      toast.error((e as Error).message)
    }
  }

  if (q.isError) return <ErrorNote error={q.error} />
  if (!q.data) return <Skeleton className="h-96" />
  const { customer: c, documents, events } = q.data
  const erased = !!c.erased_at

  return (
    <div className="space-y-6">
      <PageHeader
        back={
          <Link to="/w/$ws/customers" params={{ ws: ws.slug }} className="inline-flex items-center gap-1 text-[13px] text-muted hover:text-ink">
            <ArrowLeft className="size-3.5" />
            {t('nav.customers')}
          </Link>
        }
        title={
          <span className="flex flex-wrap items-center gap-2.5">
            {erased ? t('customers.erasedTitle') : <span className="font-mono text-[20px]">{c.external_id}</span>}
            {c.mode === 'test' && <Badge tone="amber">{t('mode.test')}</Badge>}
            {erased && <Badge tone="rose">{t('customers.erased')}</Badge>}
          </span>
        }
        description={
          erased
            ? t('customers.erasedHint', { when: dateTime(c.erased_at) })
            : [c.display_name, c.email, t('customers.firstSeen', { when: dateTime(c.created_at) })].filter(Boolean).join(' · ')
        }
        actions={
          !erased && (
            <>
              <Button onClick={exportJSON}>
                <Download />
                {t('customers.export')}
              </Button>
              {can(role, 'admin') && (
                <Button variant="dangerOutline" onClick={() => setErasing(true)}>
                  <ShieldOff />
                  {t('customers.erase')}
                </Button>
              )}
            </>
          )
        }
      />

      <Panel>
        <PanelHeader title={t('customers.standing')} description={t('customers.standingHint')} />
        {/* Phones: one stacked row per document instead of a wrapping table. */}
        <ul className="divide-y divide-rule sm:hidden">
          {documents.map((d) => (
            <li key={d.document_id} className="space-y-1.5 px-4 py-3">
              <Link to="/w/$ws/documents/$id" params={{ ws: ws.slug, id: d.document_id }} className="block text-[14px] font-medium hover:underline">
                {d.document_name}
              </Link>
              <div className="flex flex-wrap items-center gap-x-2.5 gap-y-1 text-[13px]">
                <DocStatusBadge status={stateOf(d)} />
                {d.version_number ? (
                  <span className="tabular-nums">
                    v{d.version_number}
                    {d.current_version && d.current_version !== d.version_number && (
                      <span className="text-muted"> {t('customers.currentIs', { v: d.current_version })}</span>
                    )}
                  </span>
                ) : null}
                {d.decided_at && <span className="text-muted">· {relative(d.decided_at)}</span>}
              </div>
            </li>
          ))}
        </ul>
        <Table className="hidden sm:block">
          <thead>
            <tr>
              <Th>{t('evidence.document')}</Th>
              <Th>{t('customers.state')}</Th>
              <Th>{t('customers.version')}</Th>
              <Th className="text-right">{t('customers.decided')}</Th>
            </tr>
          </thead>
          <tbody>
            {documents.map((d) => (
              <Tr key={d.document_id}>
                <Td>
                  <Link to="/w/$ws/documents/$id" params={{ ws: ws.slug, id: d.document_id }} className="hover:underline">
                    {d.document_name}
                  </Link>
                </Td>
                <Td>
                  <DocStatusBadge status={stateOf(d)} />
                </Td>
                <Td className="tabular-nums">
                  {d.version_number ? (
                    <span>
                      v{d.version_number}
                      {d.current_version && d.current_version !== d.version_number && (
                        <span className="text-muted"> {t('customers.currentIs', { v: d.current_version })}</span>
                      )}
                    </span>
                  ) : (
                    <span className="text-muted">—</span>
                  )}
                </Td>
                <Td className="text-right text-muted">{d.decided_at ? relative(d.decided_at) : '—'}</Td>
              </Tr>
            ))}
          </tbody>
        </Table>
      </Panel>

      <Panel>
        <PanelHeader title={t('customers.history')} description={t('customers.historyHint')} />
        {events.length === 0 ? (
          <Empty title={t('customers.noHistory')} />
        ) : (
          <ol className="divide-y divide-rule">
            {events.map((e) => (
              <li key={e.id}>
                <button onClick={() => setOpen(e)} className="flex w-full flex-wrap items-center gap-3 px-4 py-2.5 text-left hover:bg-wash/60">
                  <span className="font-mono sm:w-14 text-[12px] text-muted">#{e.seq}</span>
                  <ActionBadge action={e.action} />
                  <span className="min-w-0 flex-1 text-[13.5px] sm:truncate">
                    {e.document_name || e.document} <span className="text-muted">v{e.version}</span>
                    {e.gate && <span className="text-muted"> · {t('customers.atGate', { gate: e.gate_name || e.gate })}</span>}
                  </span>
                  <span className="w-full text-[12.5px] text-muted sm:w-auto">{dateTime(e.occurred_at)}</span>
                </button>
              </li>
            ))}
          </ol>
        )}
      </Panel>

      <Dialog open={!!open} onOpenChange={(o) => !o && setOpen(null)} title={t('evidence.eventTitle', { seq: open?.seq ?? '' })} wide>
        {open && <EventDetail event={open} />}
      </Dialog>
      <EraseDialog
        open={erasing}
        onOpenChange={setErasing}
        externalId={c.external_id}
        onErased={async () => {
          await qc.invalidateQueries({ queryKey: ['customer', api.slug, id] })
          await qc.invalidateQueries({ queryKey: ['customers', api.slug] })
          navigate({ to: `${base}/customers/${id}`, replace: true })
        }}
        id={id}
      />
    </div>
  )
}

function EraseDialog({
  open,
  onOpenChange,
  externalId,
  id,
  onErased,
}: {
  open: boolean
  onOpenChange: (o: boolean) => void
  externalId: string
  id: string
  onErased: () => void
}) {
  const { t } = useI18n()
  const api = useWsApi()
  const [typed, setTyped] = useState('')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<unknown>(null)
  return (
    <Dialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('customers.eraseTitle')}
      description={t('customers.eraseHint')}
      footer={
        <>
          <Button onClick={() => onOpenChange(false)}>{t('common.cancel')}</Button>
          <Button
            variant="danger"
            disabled={typed !== externalId}
            loading={busy}
            onClick={async () => {
              setBusy(true)
              setErr(null)
              try {
                await post(api.path(`/customers/${id}/erase`), { confirm: 'erase' })
                toast.success(t('customers.erasedToast'))
                onOpenChange(false)
                onErased()
              } catch (e) {
                setErr(e)
              } finally {
                setBusy(false)
              }
            }}
          >
            {t('customers.eraseConfirm')}
          </Button>
        </>
      }
    >
      <div className="space-y-4 text-[13.5px]">
        <ErrorNote error={err} />
        <ul className="list-disc space-y-1 pl-5 text-ink-2">
          <li>{t('customers.eraseRemoves')}</li>
          <li>{t('customers.eraseKeeps')}</li>
          <li>{t('customers.eraseReturning')}</li>
        </ul>
        <Field label={t('customers.eraseType', { id: externalId })}>
          {(fid) => <Input id={fid} className="font-mono" autoComplete="off" value={typed} onChange={(e) => setTyped(e.target.value)} />}
        </Field>
      </div>
    </Dialog>
  )
}
