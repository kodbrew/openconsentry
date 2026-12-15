import { useState } from 'react'
import { Link, useNavigate, useSearch } from '@tanstack/react-router'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { Fingerprint, Link2, ShieldAlert, ShieldCheck } from 'lucide-react'
import { get, post } from '@/lib/api'
import { useWsApi } from '@/lib/ws'
import { can, useWorkspace } from '@/lib/session'
import type { ChainReport, ConsentEvent, DocumentSummary } from '@/lib/types'
import { useI18n } from '@/i18n'
import { PageHeader } from '@/components/shell'
import { ActionBadge } from '@/components/status'
import { Table, Td, Th, Tr } from '@/components/table'
import { CopyButton } from '@/components/copy'
import { Button } from '@/components/ui/button'
import { Dialog } from '@/components/ui/dialog'
import { NativeSelect } from '@/components/ui/field'
import { Badge, Empty, ErrorNote, Mono, Panel, Skeleton } from '@/components/ui/misc'

type EvSearch = { action?: string; document?: string }

export function EvidencePage() {
  const { t, dateTime } = useI18n()
  const { base, role, ws } = useWorkspace()
  const api = useWsApi()
  const navigate = useNavigate()
  const search = useSearch({ strict: false }) as EvSearch
  const [open, setOpen] = useState<ConsentEvent | null>(null)
  const docs = useQuery({
    queryKey: ['documents', api.slug, 'active'],
    queryFn: () => get<{ documents: DocumentSummary[] }>(api.path('/documents')),
  })
  const q = useInfiniteQuery({
    queryKey: ['events', api.slug, api.mode, search],
    initialPageParam: 0,
    queryFn: ({ pageParam }) =>
      get<{ events: ConsentEvent[] }>(
        api.withMode('/events', { action: search.action, document: search.document, before: pageParam ? String(pageParam) : undefined }),
      ),
    getNextPageParam: (last) => (last.events.length === 50 ? last.events[last.events.length - 1].seq : undefined),
  })
  const rows = q.data?.pages.flatMap((p) => p.events) ?? []
  const setSearch = (patch: Partial<EvSearch>) => navigate({ to: `${base}/evidence`, search: { ...search, ...patch }, replace: true })

  return (
    <div className="space-y-6">
      <PageHeader title={t('nav.evidence')} description={t('evidence.description')} />
      {can(role, 'publisher') && <ChainCheck />}
      <div className="flex flex-wrap gap-2">
        <NativeSelect aria-label={t('evidence.action')} className="w-auto" value={search.action ?? ''} onChange={(e) => setSearch({ action: e.target.value || undefined })}>
          <option value="">{t('evidence.allActions')}</option>
          <option value="accepted">{t('status.accepted')}</option>
          <option value="declined">{t('status.declined')}</option>
          <option value="withdrawn">{t('status.withdrawn')}</option>
        </NativeSelect>
        <NativeSelect aria-label={t('evidence.document')} className="w-auto" value={search.document ?? ''} onChange={(e) => setSearch({ document: e.target.value || undefined })}>
          <option value="">{t('customers.anyDocument')}</option>
          {docs.data?.documents.map((d) => (
            <option key={d.id} value={d.id}>
              {d.name}
            </option>
          ))}
        </NativeSelect>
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
          </div>
        ) : rows.length === 0 ? (
          <Empty icon={<Fingerprint />} title={t('evidence.empty')}>
            {t('evidence.emptyHint')}
          </Empty>
        ) : (
          <>
            <Table>
              <thead>
                <tr>
                  <Th className="w-16">#</Th>
                  <Th>{t('evidence.customer')}</Th>
                  <Th>{t('evidence.document')}</Th>
                  <Th>{t('evidence.action')}</Th>
                  <Th>{t('evidence.source')}</Th>
                  <Th className="text-right">{t('evidence.when')}</Th>
                </tr>
              </thead>
              <tbody>
                {rows.map((e) => (
                  <Tr key={e.id} onClick={() => setOpen(e)}>
                    <Td className="font-mono text-[12.5px] text-muted">{e.seq}</Td>
                    <Td>
                      {e.customer ? (
                        <Link to="/w/$ws/customers/$id" params={{ ws: ws.slug, id: e.customer_id }} className="hover:underline" onClick={(ev) => ev.stopPropagation()}>
                          <Mono>{e.customer}</Mono>
                        </Link>
                      ) : (
                        <span className="text-muted">{t('evidence.erased')}</span>
                      )}
                    </Td>
                    <Td>
                      {e.document_name || e.document} <span className="text-muted">v{e.version}</span>
                    </Td>
                    <Td>
                      <ActionBadge action={e.action} />
                    </Td>
                    <Td className="text-muted">{t(`evidence.source.${e.source}`)}</Td>
                    <Td className="text-right whitespace-nowrap text-muted">{dateTime(e.occurred_at)}</Td>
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
      <Dialog open={!!open} onOpenChange={(o) => !o && setOpen(null)} title={t('evidence.eventTitle', { seq: open?.seq ?? '' })} wide>
        {open && <EventDetail event={open} />}
      </Dialog>
    </div>
  )
}

function ChainCheck() {
  const { t, dateTime, number } = useI18n()
  const api = useWsApi()
  const [rep, setRep] = useState<ChainReport | null>(null)
  const [err, setErr] = useState<unknown>(null)
  const [busy, setBusy] = useState(false)
  const run = async () => {
    setBusy(true)
    setErr(null)
    try {
      setRep(await post<ChainReport>(api.withMode('/verify')))
    } catch (e) {
      setErr(e)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Panel>
      <div className="flex flex-wrap items-center gap-4 px-4 py-3">
        <div className={`grid size-9 place-items-center rounded-full ${!rep ? 'bg-wash text-muted' : rep.ok ? 'bg-seal-wash text-seal' : 'bg-rose-wash text-rose'}`}>
          {rep && !rep.ok ? <ShieldAlert className="size-5" /> : <ShieldCheck className="size-5" />}
        </div>
        <div className="min-w-0 flex-1">
          <p className="text-[14px] font-medium">
            {!rep ? t('evidence.chainTitle') : rep.ok ? t('evidence.chainOk', { n: number(rep.events) }) : t('evidence.chainBroken', { seq: rep.first_bad_seq ?? '?' })}
          </p>
          <p className="mt-0.5 text-[12.5px] text-muted">
            {!rep ? t('evidence.chainHint') : rep.ok ? t('evidence.chainOkHint', { n: number(rep.personal_checked), when: dateTime(rep.checked_at) }) : rep.problem}
          </p>
          {rep && (
            <p className="mt-1 flex items-center gap-1 text-[12px] text-muted">
              {t('evidence.head')} <Mono className="truncate text-[11.5px] text-muted">{rep.head_hash.slice(0, 24)}…</Mono>
              <CopyButton value={rep.head_hash} />
            </p>
          )}
          <ErrorNote error={err} />
        </div>
        <Button onClick={run} loading={busy}>
          {t('evidence.verify')}
        </Button>
      </div>
    </Panel>
  )
}

/** Everything recorded for one decision, including what makes it verifiable. */
export function EventDetail({ event: e }: { event: ConsentEvent }) {
  const { t, dateTime } = useI18n()
  const row = (label: string, value: React.ReactNode) => (
    <div className="grid grid-cols-[9rem_minmax(0,1fr)] gap-3 border-b border-rule py-2 last:border-b-0">
      <dt className="text-[13px] text-muted">{label}</dt>
      <dd className="min-w-0 text-[13.5px] break-words">{value}</dd>
    </div>
  )
  const hash = (h: string) => (
    <span className="flex items-center gap-1">
      <Mono className="truncate text-[12px]">{h}</Mono>
      <CopyButton value={h} />
    </span>
  )
  return (
    <div className="space-y-5">
      <dl>
        {row(t('evidence.action'), <ActionBadge action={e.action} />)}
        {row(t('evidence.customer'), e.customer ? <Mono>{e.customer}</Mono> : <span className="text-muted">{t('evidence.erased')}</span>)}
        {row(
          t('evidence.document'),
          <span>
            {e.document_name || e.document} v{e.version} ({e.language.toUpperCase()}) <Mono className="text-muted">{e.document}</Mono>
          </span>,
        )}
        {row(t('evidence.textHash'), hash(e.sha256))}
        {e.gate &&
          row(
            t('evidence.gate'),
            <span>
              {e.gate_name || e.gate} <Mono className="text-muted">{e.gate}</Mono>
            </span>,
          )}
        {row(
          t('evidence.source'),
          e.source === 'import' && e.import_system ? (
            <span>
              {t('evidence.importedFrom', { system: e.import_system })} <Mono className="text-muted">{e.import_id}</Mono>
            </span>
          ) : (
            t(`evidence.source.${e.source}`)
          ),
        )}
        {row(t('evidence.occurred'), dateTime(e.occurred_at))}
        {row(t('evidence.recorded'), dateTime(e.recorded_at))}
        {row(
          t('evidence.network'),
          e.network_erased_at ? (
            <span className="text-muted">{t('evidence.networkErased', { when: dateTime(e.network_erased_at) })}</span>
          ) : e.personal_erased_at ? (
            <span className="text-muted">{t('evidence.erased')}</span>
          ) : (
            <span>
              <Mono>{e.ip || '—'}</Mono>
              <span className="mt-0.5 block text-[12.5px] text-muted">{e.user_agent || '—'}</span>
            </span>
          ),
        )}
        {e.metadata && Object.keys(e.metadata).length > 0 && row(t('evidence.metadata'), <Mono className="whitespace-pre-wrap">{JSON.stringify(e.metadata, null, 2)}</Mono>)}
      </dl>
      <div className="rounded-md border border-rule bg-wash/50 px-4 py-3">
        <p className="flex items-center gap-1.5 text-[13px] font-medium">
          <Link2 className="size-4 text-muted" />
          {t('evidence.chainPosition', { seq: e.seq })}
        </p>
        <dl className="mt-2">
          {row(t('evidence.prevHash'), hash(e.prev_hash))}
          {row(t('evidence.hash'), hash(e.hash))}
        </dl>
        <p className="mt-2 text-[12px] text-muted">{t('evidence.chainExplain')}</p>
      </div>
      <details>
        <summary className="cursor-pointer text-[13px] text-muted">{t('evidence.canonical')}</summary>
        <pre className="mt-2 overflow-x-auto rounded bg-wash p-3 font-mono text-[11.5px] leading-relaxed">{e.canonical}</pre>
      </details>
      <Badge tone="neutral">{e.mode === 'test' ? t('mode.test') : t('mode.live')}</Badge>
    </div>
  )
}
