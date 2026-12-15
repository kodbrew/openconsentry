import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { AlertTriangle, ArrowUpRight } from 'lucide-react'
import { get } from '@/lib/api'
import { useWsApi } from '@/lib/ws'
import { useWorkspace } from '@/lib/session'
import type { ConsentEvent, Role, Stats } from '@/lib/types'
import { useI18n } from '@/i18n'
import { PageHeader } from '@/components/shell'
import { ActionBadge } from '@/components/status'
import { Table, Td, Th, Tr } from '@/components/table'
import { Empty, ErrorNote, Mono, Panel, PanelHeader, Skeleton } from '@/components/ui/misc'

interface Overview {
  stats: Stats
  recent_events: ConsentEvent[]
  role: Role
}

export function OverviewPage() {
  const { t, number } = useI18n()
  const { ws, base } = useWorkspace()
  const api = useWsApi()
  const q = useQuery({ queryKey: ['overview', api.slug, api.mode], queryFn: () => get<Overview>(api.withMode('/overview')) })

  if (q.isError) return <ErrorNote error={q.error} />
  const s = q.data?.stats

  return (
    <div className="space-y-6">
      <PageHeader title={ws.name} description={t('overview.description')} />
      {s && s.misconfigured_gates > 0 && (
        <div className="flex items-start gap-3 rounded-lg border border-rose/30 bg-rose-wash px-4 py-3 text-[13.5px] text-rose">
          <AlertTriangle className="mt-0.5 size-4 shrink-0" />
          <div>
            <p className="font-medium">{t('overview.misconfigured', { n: s.misconfigured_gates })}</p>
            <p className="mt-0.5 text-rose/90">{t('overview.misconfiguredHint')}</p>
            <Link to="/w/$ws/gates" params={{ ws: ws.slug }} className="mt-1 inline-block font-medium underline underline-offset-2">
              {t('overview.reviewGates')}
            </Link>
          </div>
        </div>
      )}

      <div className="grid gap-px overflow-hidden rounded-lg border border-rule bg-rule sm:grid-cols-2 lg:grid-cols-4">
        <Figure label={t('overview.documents')} value={s && number(s.published_documents)} note={s && t('overview.drafts', { n: s.drafts })} to={`${base}/documents`} />
        <Figure label={t('overview.customers')} value={s && number(s.customers)} note={s && t('overview.outdated', { n: s.customers_outdated })} warn={!!s && s.customers_outdated > 0} to={`${base}/customers`} />
        <Figure label={t('overview.decisions30')} value={s && number(s.events_30d)} note={s && t('overview.split', { a: s.accepted_30d, d: s.declined_30d })} to={`${base}/evidence`} />
        <Figure label={t('overview.withdrawn30')} value={s && number(s.withdrawn_30d)} note={s && t('overview.gates', { n: s.gates })} to={`${base}/evidence`} />
      </div>

      <Panel>
        <PanelHeader title={t('overview.activity')} description={t('overview.activityHint')} />
        <div className="px-4 py-4">{s ? <Activity days={s.daily} /> : <Skeleton className="h-32" />}</div>
      </Panel>

      <Panel>
        <PanelHeader
          title={t('overview.recent')}
          actions={
            <Link to="/w/$ws/evidence" params={{ ws: ws.slug }} className="inline-flex items-center gap-1 text-[13px] font-medium text-ink-2 hover:text-ink">
              {t('overview.allEvidence')}
              <ArrowUpRight className="size-3.5" />
            </Link>
          }
        />
        {!q.data ? (
          <div className="space-y-2 p-4">
            <Skeleton className="h-6" />
            <Skeleton className="h-6" />
          </div>
        ) : q.data.recent_events.length === 0 ? (
          <Empty title={t('overview.noEvents')}>{t('overview.noEventsHint')}</Empty>
        ) : (
          <Table>
            <thead>
              <tr>
                <Th>{t('evidence.customer')}</Th>
                <Th>{t('evidence.document')}</Th>
                <Th>{t('evidence.action')}</Th>
                <Th className="text-right">{t('evidence.when')}</Th>
              </tr>
            </thead>
            <tbody>
              {q.data.recent_events.map((e) => (
                <Tr key={e.id}>
                  <Td>
                    {e.customer ? (
                      <Link to="/w/$ws/customers/$id" params={{ ws: ws.slug, id: e.customer_id }} className="hover:underline">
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
                  <Td className="text-right text-muted tabular-nums">
                    <RelTime iso={e.recorded_at} />
                  </Td>
                </Tr>
              ))}
            </tbody>
          </Table>
        )}
      </Panel>
    </div>
  )
}

function RelTime({ iso }: { iso: string }) {
  const { relative, dateTime } = useI18n()
  return <time title={dateTime(iso)}>{relative(iso)}</time>
}

function Figure({ label, value, note, to, warn }: { label: string; value?: string; note?: string; to: string; warn?: boolean }) {
  return (
    <Link to={to} className="group bg-sheet px-4 py-4 hover:bg-wash/50">
      <p className="text-[13px] text-muted">{label}</p>
      <p className="mt-1 text-[26px] leading-none font-semibold tabular-nums">{value ?? <Skeleton className="h-6 w-14" />}</p>
      <p className={`mt-2 text-[12.5px] ${warn ? 'text-amber' : 'text-muted'}`}>{note ?? ' '}</p>
    </Link>
  )
}

/** Daily accepted (seal) and declined (rose) decisions, stacked. */
function Activity({ days }: { days: Stats['daily'] }) {
  const { t, date, number } = useI18n()
  const [hover, setHover] = useState<number | null>(null)
  if (days.length === 0) return <p className="py-8 text-center text-[13px] text-muted">{t('overview.noEvents')}</p>
  const peak = Math.max(1, ...days.map((d) => d.accepted + d.declined))
  // Round the axis up to a readable step so gridlines land on whole numbers.
  const step = Math.pow(10, Math.floor(Math.log10(peak)))
  const max = Math.ceil(peak / step) * step
  const ticks = [max, max / 2, 0]
  const shown = hover === null ? null : days[hover]
  return (
    <div>
      <p className="mb-2 h-5 text-[12.5px] text-muted tabular-nums" aria-live="polite">
        {shown ? `${date(shown.day)} · ${t('overview.chartSplit', { a: number(shown.accepted), d: number(shown.declined) })}` : ''}
      </p>
      <div className="flex gap-2">
        <div className="flex h-32 flex-col justify-between text-right text-[11px] leading-none text-muted tabular-nums" aria-hidden>
          {ticks.map((v) => (
            <span key={v}>{number(v)}</span>
          ))}
        </div>
        <div className="relative h-32 flex-1">
          <div className="pointer-events-none absolute inset-0 flex flex-col justify-between" aria-hidden>
            {ticks.map((v) => (
              <div key={v} className="border-t border-dashed border-rule" />
            ))}
          </div>
          <div className="relative flex h-full items-end gap-[3px]" role="img" aria-label={t('overview.activity')} onMouseLeave={() => setHover(null)}>
            {days.map((d, i) => {
              const total = d.accepted + d.declined
              return (
                <div
                  key={d.day}
                  className={`flex h-full min-w-0 flex-1 flex-col justify-end rounded-t-[2px] ${hover === i ? 'bg-wash' : ''}`}
                  onMouseEnter={() => setHover(i)}
                  title={`${date(d.day)} · ${t('overview.chartSplit', { a: d.accepted, d: d.declined })}`}
                >
                  {d.declined > 0 && <div className="rounded-t-[2px] bg-rose/70" style={{ height: `${(d.declined / max) * 100}%` }} />}
                  <div
                    className={`bg-seal ${d.declined > 0 ? '' : 'rounded-t-[2px]'}`}
                    style={{ height: `${(d.accepted / max) * 100}%`, minHeight: total > 0 ? 2 : 0 }}
                  />
                </div>
              )
            })}
          </div>
        </div>
      </div>
      <div className="mt-2 flex justify-between pl-6 text-[12px] text-muted">
        <span>{date(days[0].day)}</span>
        <span className="flex gap-3">
          <span className="flex items-center gap-1.5">
            <i className="size-2 rounded-sm bg-seal" />
            {t('status.accepted')}
          </span>
          <span className="flex items-center gap-1.5">
            <i className="size-2 rounded-sm bg-rose/70" />
            {t('overview.chartDeclined')}
          </span>
        </span>
        <span>{date(days[days.length - 1].day)}</span>
      </div>
    </div>
  )
}
