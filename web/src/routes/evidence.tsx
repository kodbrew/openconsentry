import { useState } from 'react'
import { Link, useNavigate, useSearch } from '@tanstack/react-router'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { Fingerprint, KeyRound, Link2, ShieldAlert, ShieldCheck } from 'lucide-react'
import { get, post } from '@/lib/api'
import { keepWhileFiltering, useWsApi } from '@/lib/ws'
import { languageName } from '@/lib/languages'
import { cn } from '@/lib/utils'
import { can, useWorkspace } from '@/lib/session'
import type { ChainReport, ConsentEvent, DocumentSummary } from '@/lib/types'
import { useI18n } from '@/i18n'
import { PageHeader } from '@/components/shell'
import { ActionBadge } from '@/components/status'
import { Table, TableSkeleton, Td, Th, Tr } from '@/components/table'
import { CopyButton } from '@/components/copy'
import { Button } from '@/components/ui/button'
import { Dialog } from '@/components/ui/dialog'
import { Select } from '@/components/ui/select'
import { Badge, Empty, ErrorNote, Mono, Panel } from '@/components/ui/misc'

type EvSearch = { action?: string; document?: string; days?: number }

const periods = [7, 30, 90, 365] as const

export function EvidencePage() {
  const { t, dateTime, number } = useI18n()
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
        api.withMode('/events', {
          action: search.action,
          document: search.document,
          days: search.days ? String(search.days) : undefined,
          before: pageParam ? String(pageParam) : undefined,
        }),
      ),
    getNextPageParam: (last) => (last.events.length === 50 ? last.events[last.events.length - 1].seq : undefined),
    placeholderData: keepWhileFiltering(api.slug, api.mode),
  })
  const filtered = !!(search.action || search.document || search.days)
  const rows = q.data?.pages.flatMap((p) => p.events) ?? []
  const setSearch = (patch: Partial<EvSearch>) => navigate({ to: `${base}/evidence`, search: { ...search, ...patch }, replace: true })

  return (
    <div className="space-y-6">
      <PageHeader title={t('nav.evidence')} description={t('evidence.description')} />
      {can(role, 'publisher') && <ChainCheck />}
      <div className="flex flex-wrap gap-2">
        <Select
          aria-label={t('evidence.period')}
          className="min-w-40 flex-1 sm:w-auto sm:flex-none"
          value={search.days ? String(search.days) : ''}
          onChange={(v) => setSearch({ days: v ? Number(v) : undefined })}
          options={[
            { value: '', label: t('evidence.anyTime') },
            ...periods.map((d) => ({ value: String(d), label: t(d === 365 ? 'evidence.lastYear' : 'evidence.lastDays', { n: d }) })),
            // A period typed into the address that is not in the list still shows.
            ...(search.days && !(periods as readonly number[]).includes(search.days) ? [{ value: String(search.days), label: t('evidence.lastDays', { n: number(search.days) }) }] : []),
          ]}
        />
        <Select
          aria-label={t('evidence.action')}
          className="min-w-40 flex-1 sm:w-auto sm:flex-none"
          value={search.action ?? ''}
          onChange={(v) => setSearch({ action: v || undefined })}
          options={[
            { value: '', label: t('evidence.allActions') },
            { value: 'accepted', label: t('status.accepted') },
            { value: 'declined', label: t('status.declined') },
            { value: 'withdrawn', label: t('status.withdrawn') },
          ]}
        />
        <Select
          aria-label={t('evidence.document')}
          className="min-w-40 flex-1 sm:w-auto sm:flex-none"
          value={search.document ?? ''}
          onChange={(v) => setSearch({ document: v || undefined })}
          options={[{ value: '', label: t('customers.anyDocument') }, ...(docs.data?.documents.map((d) => ({ value: d.id, label: d.name })) ?? [])]}
        />
        {filtered && !(q.data && rows.length === 0) && (
          <Button variant="ghost" onClick={() => navigate({ to: `${base}/evidence`, search: {}, replace: true })}>
            {t('common.clearFilters')}
          </Button>
        )}
      </div>
      <Panel className={cn('transition-opacity', q.isPlaceholderData && 'opacity-60')}>
        {q.isError && !q.data ? (
          <div className="p-4">
            <ErrorNote error={q.error} />
          </div>
        ) : !q.data ? (
          <TableSkeleton
            rows={8}
            columns={[
              { label: '#', className: 'w-16', bar: 'w-6' },
              { label: t('evidence.customer'), cell: 'title', bar: 'w-20' },
              { label: t('evidence.action'), cell: 'status', shape: 'badge' },
              { label: t('evidence.document'), bar: 'w-44' },
              { label: t('evidence.source'), bar: 'w-24' },
              { label: t('evidence.when'), className: 'text-right', bar: 'w-28' },
            ]}
          />
        ) : rows.length === 0 ? (
          filtered ? (
            <Empty
              icon={<Fingerprint />}
              title={t('evidence.noMatch')}
              action={
                <Button size="sm" onClick={() => navigate({ to: `${base}/evidence`, search: {}, replace: true })}>
                  {t('common.clearFilters')}
                </Button>
              }
            >
              {t('evidence.noMatchHint')}
            </Empty>
          ) : (
            <Empty
              icon={<Fingerprint />}
              title={t('evidence.empty')}
              action={
                <Button asChild size="sm">
                  <Link to="/w/$ws/developers" params={{ ws: ws.slug }}>
                    <KeyRound />
                    {t('empty.connectApp')}
                  </Link>
                </Button>
              }
            >
              {t('evidence.emptyHint')}
            </Empty>
          )
        ) : (
          <>
            <Table>
              <thead>
                <tr role="row">
                  <Th className="w-16">#</Th>
                  <Th>{t('evidence.customer')}</Th>
                  <Th>{t('evidence.action')}</Th>
                  <Th>{t('evidence.document')}</Th>
                  <Th>{t('evidence.source')}</Th>
                  <Th className="text-right">{t('evidence.when')}</Th>
                </tr>
              </thead>
              <tbody>
                {rows.map((e) => (
                  <Tr key={e.id} onClick={() => setOpen(e)}>
                    <Td label="#" className="font-mono text-[12.5px] text-muted">
                      {e.seq}
                    </Td>
                    <Td cell="title">
                      {e.customer ? (
                        <Link to="/w/$ws/customers/$id" params={{ ws: ws.slug, id: e.customer_id }} className="touch:inline-block tap hover:underline" onClick={(ev) => ev.stopPropagation()}>
                          <Mono>{e.customer}</Mono>
                        </Link>
                      ) : (
                        <span className="text-muted">{t('evidence.erased')}</span>
                      )}
                    </Td>
                    <Td cell="status">
                      <span className="inline-flex flex-wrap items-center gap-1.5 max-sm:flex-col max-sm:items-end">
                        <ActionBadge action={e.action} />
                        {e.presentation_method === 'clickwrap' && <Badge tone="neutral">{t('evidence.clickwrap')}</Badge>}
                      </span>
                    </Td>
                    <Td label={t('evidence.document')} className="min-w-40 wrap-anywhere">
                      {e.document_name || e.document} <span className="text-muted">v{e.version}</span>
                    </Td>
                    <Td label={t('evidence.source')} className="text-muted">
                      {t(`evidence.source.${e.source}`)}
                    </Td>
                    <Td label={t('evidence.when')} className="text-right text-muted @4xl/table:whitespace-nowrap">
                      {dateTime(e.occurred_at)}
                    </Td>
                  </Tr>
                ))}
              </tbody>
            </Table>
            {q.isError && (
              <div className="border-t border-rule p-4">
                <ErrorNote error={q.error} />
              </div>
            )}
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
        <div className="min-w-0 flex-1 basis-52">
          <p className="text-[14px] font-medium">
            {!rep ? t('evidence.chainTitle') : rep.ok ? t('evidence.chainOk', { n: number(rep.events) }) : t('evidence.chainBroken', { seq: rep.first_bad_seq ?? '?' })}
          </p>
          {!rep ? (
            <>
              <p className="mt-0.5 text-[12.5px] text-muted">{t('evidence.chainHint')}</p>
              <p className="mt-1 text-[12.5px] text-muted">{t('evidence.chainWhen')}</p>
            </>
          ) : rep.ok ? (
            <p className="mt-0.5 text-[12.5px] text-muted">{t('evidence.chainOkHint', { n: number(rep.personal_checked), when: dateTime(rep.checked_at) })}</p>
          ) : (
            <p className="mt-0.5 text-[12.5px] text-muted">
              {t('evidence.chainBrokenHint')} <span className="font-mono text-[12px] text-ink-2">{rep.problem}</span>
            </p>
          )}
          {rep && (
            <p className="mt-1 flex flex-wrap items-center gap-1 text-[12px] text-muted">
              {t('evidence.head')} <Mono className="truncate text-[11.5px] text-muted">{rep.head_hash.slice(0, 24)}…</Mono>
              <CopyButton value={rep.head_hash} />
            </p>
          )}
          <ErrorNote reveal error={err} />
        </div>
        <Button onClick={run} loading={busy}>
          {t('evidence.verify')}
        </Button>
      </div>
    </Panel>
  )
}

/** Everything recorded for one decision, including what makes it verifiable. */
// Presentation says how the decision was asked for: the method, the button's
// words and place, whether this document was opened and read to the end, and whether that was required.
function Presentation({ event: e }: { event: ConsentEvent }) {
  const { t } = useI18n()
  const name = e.document_name || e.document
  return (
    <span className="block space-y-0.5">
      <span className="block font-medium">
        {e.presentation_method === 'clickwrap' ? t('evidence.presentation.clickwrap') : t('evidence.presentation.explicit')}
      </span>
      {e.action_label && (
        <span className="block">
          {e.surface
            ? t('evidence.presentation.labelOn', { label: e.action_label, surface: e.surface })
            : t('evidence.presentation.label', { label: e.action_label })}
        </span>
      )}
      {!e.action_label && e.surface && <span className="block">{t('evidence.presentation.surface', { surface: e.surface })}</span>}
      {e.document_opened !== undefined && (
        <span className="block">
          {e.document_opened ? t('evidence.presentation.opened', { name }) : t('evidence.presentation.notOpened', { name })}
        </span>
      )}
      {e.document_scrolled_to_end !== undefined && e.document_opened && (
        <span className="block">
          {e.document_scrolled_to_end ? t('evidence.presentation.scrolled') : t('evidence.presentation.notScrolled')}
        </span>
      )}
      {e.scroll_required !== undefined && (
        <span className="block">
          {e.scroll_required ? t('evidence.presentation.scrollRequired') : t('evidence.presentation.scrollNotRequired')}
        </span>
      )}
    </span>
  )
}

export function EventDetail({ event: e }: { event: ConsentEvent }) {
  const { t, dateTime, locale } = useI18n()
  const row = (label: string, value: React.ReactNode, hint?: string) => (
    <div className="grid grid-cols-1 gap-x-3 gap-y-0.5 border-b border-rule py-2 last:border-b-0 sm:grid-cols-[10rem_minmax(0,1fr)]">
      <dt className="text-[13px] text-muted">{label}</dt>
      <dd className="min-w-0 text-[13.5px] break-words">
        {value}
        {hint && <span className="mt-1 block text-[12px] leading-snug text-muted">{hint}</span>}
      </dd>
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
            {e.document_name || e.document} v{e.version} · {languageName(e.language, locale)} <Mono className="text-muted">{e.document}</Mono>
          </span>,
        )}
        {row(t('evidence.textHash'), hash(e.sha256), t('evidence.textHashHint'))}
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
        {e.presentation_method && row(t('evidence.presentation'), <Presentation event={e} />, t('evidence.presentationHint'))}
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
        <p className="mt-1 text-[12px] leading-snug text-muted">{t('evidence.chainPositionHint')}</p>
        <dl className="mt-2">
          {row(t('evidence.prevHash'), hash(e.prev_hash))}
          {row(t('evidence.hash'), hash(e.hash))}
        </dl>
        <p className="mt-2 text-[12px] text-muted">{t('evidence.chainExplain')}</p>
      </div>
      <details>
        <summary className="cursor-pointer text-[13px] text-muted touch:py-2.5">{t('evidence.canonical')}</summary>
        <p className="mt-2 text-[12px] leading-snug text-muted">{t('evidence.canonicalHint')}</p>
        <pre className="mt-2 overflow-x-auto rounded bg-wash p-3 font-mono text-[11.5px] leading-relaxed">{e.canonical}</pre>
      </details>
      <Badge tone="neutral">{e.mode === 'test' ? t('mode.test') : t('mode.live')}</Badge>
    </div>
  )
}
