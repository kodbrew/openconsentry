import { useEffect, useMemo, useState, type ReactNode } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { AlertTriangle, CalendarClock, Check, Circle, Lock, Users, Zap } from 'lucide-react'
import { ApiError, post } from '@/lib/api'
import { useWsApi } from '@/lib/ws'
import { languageName } from '@/lib/languages'
import type { DocumentDetail, Version } from '@/lib/types'
import { useI18n } from '@/i18n'
import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import { Dialog } from '@/components/ui/dialog'
import { Input, Textarea } from '@/components/ui/field'
import { ErrorNote } from '@/components/ui/misc'
import { countWords } from '@/components/editor'
import { hasContent, isBlank, type DraftModel } from './use-draft'
import { isPlaceholderError, mapServerError } from '@/lib/placeholders'
import { phText } from './variables'

type When = 'now' | 'later'

const pad = (n: number) => String(n).padStart(2, '0')
const dateValue = (d: Date) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
const timeValue = (d: Date) => `${pad(d.getHours())}:${pad(d.getMinutes())}`
function startOfDayIn(days: number) {
  const d = new Date()
  d.setDate(d.getDate() + days)
  d.setHours(0, 0, 0, 0)
  return d
}
function textOf(html: string) {
  return new DOMParser().parseFromString(html, 'text/html').body.textContent ?? ''
}

/**
 * Publishing a draft: what is ready, when it takes effect and who will be asked
 * to accept it again. Mirrors the server's gate rules: a required document
 * blocks the customer until they accept the new version; an optional one is
 * offered once and can be skipped.
 */
export function PublishDialog({
  open,
  onOpenChange,
  detail,
  draft,
  model,
  langs,
  onPublished,
}: {
  open: boolean
  onOpenChange: (o: boolean) => void
  detail: DocumentDetail
  draft: Version
  model: DraftModel
  langs: string[]
  onPublished: (n: number) => void
}) {
  const { t, locale, dateTime, relative, number } = useI18n()
  const api = useWsApi()
  const qc = useQueryClient()
  const [when, setWhen] = useState<When>('now')
  const [day, setDay] = useState('')
  const [time, setTime] = useState('00:00')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<unknown>(null)
  const name = (code: string) => languageName(code, locale)
  const def = langs[0]

  // The new version may not take effect before the latest published one.
  const earliest = useMemo(() => {
    const times = detail.versions.filter((v) => v.status === 'published' && v.effective_at).map((v) => new Date(v.effective_at!).getTime())
    return times.length ? new Date(Math.max(...times)) : null
  }, [detail.versions])
  const scheduledBefore = earliest && earliest.getTime() > Date.now() ? earliest : null

  useEffect(() => {
    if (!open) return
    setErr(null)
    setBusy(false)
    const start = scheduledBefore && scheduledBefore > startOfDayIn(1) ? new Date(scheduledBefore.getTime() + 60_000) : startOfDayIn(1)
    setDay(dateValue(start))
    setTime(timeValue(start))
    setWhen(scheduledBefore ? 'later' : 'now')
  }, [open])

  const at = when === 'later' && day && time ? new Date(`${day}T${time}`) : null
  const tooEarly = at !== null && earliest !== null && at <= earliest
  // A past date is for a text an earlier system showed since then; the server
  // allows it only while no decision about the document was recorded here.
  const backdated = at !== null && !tooEarly && at.getTime() < Date.now()

  // What is ready and what blocks publishing.
  const rows = langs.map((l) => {
    const c = model.contents[l]
    const written = hasContent(c)
    const bodyMissing = written && isBlank(c!.body_html)
    return { lang: l, written, bodyMissing, words: written ? countWords(textOf(c!.body_html)) : 0 }
  })
  const defaultMissing = !rows[0]?.written || rows[0].bodyMissing
  const bodyMissing = rows.filter((r) => r.lang !== def && r.bodyMissing)
  const blocked = defaultMissing || bodyMissing.length > 0 || model.state.kind === 'needsTitle'

  // Who is affected.
  const current = detail.versions.find((v) => v.id === detail.current_version_id) ?? null
  const standing = (id: string) => detail.stats.find((s) => s.version_id === id)?.standing ?? 0
  const onCurrent = current ? standing(current.id) : 0
  const onOlder = detail.versions.filter((v) => v.status === 'published' && v.id !== current?.id).reduce((n, v) => n + standing(v.id), 0)
  const required = detail.gates.filter((g) => g.required)
  const optional = detail.gates.filter((g) => !g.required)

  const publish = async () => {
    setBusy(true)
    setErr(null)
    try {
      if (!(await model.flush())) {
        setErr(new Error(t('doc.pubSaveFirst')))
        return
      }
      await post(api.path(`/documents/${detail.document.id}/draft/publish`), {
        revision: model.getRevision(),
        effective_at: at ? at.toISOString() : null,
      })
      await qc.invalidateQueries({ queryKey: ['document', api.slug, detail.document.id] })
      await qc.invalidateQueries({ queryKey: ['documents', api.slug] })
      toast.success(
        at && !backdated ? t('doc.pubScheduledToast', { v: draft.number, when: dateTime(at.toISOString()) }) : t('doc.published', { v: draft.number }),
      )
      onOpenChange(false)
      onPublished(draft.number)
    } catch (e) {
      if (e instanceof ApiError && e.code === 'effective_order' && typeof e.details?.earliest === 'string')
        setErr(new Error(t('doc.pubTooEarly', { when: dateTime(e.details.earliest) })))
      else if (e instanceof ApiError && e.code === 'backdate_not_allowed') setErr(new Error(t('doc.pubBackdateRefused')))
      else if (e instanceof ApiError && e.code === 'backdate_before_imports' && typeof e.details?.earliest === 'string')
        setErr(new Error(t('doc.pubBeforeImports', { when: dateTime(e.details.earliest) })))
      else if (e instanceof ApiError && e.code === 'effective_at_out_of_range') setErr(new Error(t('doc.pubYearOutOfRange')))
      else if (isPlaceholderError(e)) setErr(new Error(phText(mapServerError(e, [])!.error, { t, locale, number })))
      else setErr(e)
    } finally {
      setBusy(false)
    }
  }

  const g = (list: { name: string }[]) => list.map((x) => x.name).join(', ')

  return (
    <Dialog
      open={open}
      onOpenChange={onOpenChange}
      wide
      title={t('doc.pubTitle', { v: draft.number })}
      description={t('doc.pubIntro')}
      footer={
        <div className="flex w-full flex-wrap items-center justify-between gap-3">
          <p className="flex items-center gap-1.5 text-[12.5px] text-muted">
            <Lock className="size-3.5 shrink-0" />
            {t('doc.pubFrozen')}
          </p>
          <div className="flex gap-2">
            <Button onClick={() => onOpenChange(false)}>{t('common.cancel')}</Button>
            <Button variant="seal" onClick={publish} loading={busy} disabled={blocked || (when === 'later' && (!at || tooEarly))}>
              {when === 'now' ? t('doc.pubNowButton', { v: draft.number }) : t('doc.pubLaterButton', { v: draft.number })}
            </Button>
          </div>
        </div>
      }
    >
      <div className="space-y-6 text-[13.5px]">
        <ErrorNote reveal error={err} />

        <Section n={1} title={t('doc.pubWhatChanged')}>
          <Textarea
            value={model.summary}
            onChange={(e) => model.setSummary(e.target.value)}
            placeholder={t('doc.changeSummaryPlaceholder')}
            className="min-h-16"
            aria-label={t('doc.pubWhatChanged')}
          />
          <p className="mt-1.5 text-[12.5px] text-muted">{t('doc.summaryHint')}</p>
        </Section>

        <Section n={2} title={t('doc.pubLanguages')}>
          <ul className="divide-y divide-rule rounded-md border border-rule">
            {rows.map((r) => (
              <li key={r.lang} className="flex items-start gap-2.5 px-3 py-2">
                {r.written && !r.bodyMissing ? (
                  <Check className="mt-0.5 size-4 shrink-0 text-seal" />
                ) : r.lang === def || r.bodyMissing ? (
                  <AlertTriangle className="mt-0.5 size-4 shrink-0 text-rose" />
                ) : (
                  <Circle className="mt-0.5 size-4 shrink-0 text-muted" />
                )}
                <div className="min-w-0 flex-1">
                  <span className="font-medium">{name(r.lang)}</span>
                  {r.lang === def && <span className="text-muted"> · {t('doc.defaultShort')}</span>}
                  <p className="text-[12.5px] text-muted">
                    {r.bodyMissing
                      ? t('doc.pubBodyMissing')
                      : r.written
                        ? t('doc.words', { n: number(r.words) })
                        : r.lang === def
                          ? t('doc.pubDefaultMissing')
                          : t('doc.pubLangFallback', { lang: name(def) })}
                  </p>
                </div>
              </li>
            ))}
          </ul>
        </Section>

        <Section n={3} title={t('doc.pubWhen')}>
          <div role="radiogroup" className="grid grid-cols-1 gap-2 sm:grid-cols-2">
            <Choice
              checked={when === 'now'}
              disabled={!!scheduledBefore}
              onClick={() => setWhen('now')}
              icon={<Zap />}
              title={t('doc.pubNow')}
              hint={scheduledBefore ? t('doc.pubNowBlocked', { when: dateTime(scheduledBefore.toISOString()) }) : t('doc.pubNowHint')}
            />
            <Choice checked={when === 'later'} onClick={() => setWhen('later')} icon={<CalendarClock />} title={t('doc.pubLater')} hint={t('doc.pubLaterHint')} />
          </div>
          {when === 'later' && (
            <div className="mt-3 space-y-2.5 rounded-md border border-rule bg-wash/40 p-3">
              <div className="flex flex-wrap items-end gap-2">
                <label className="space-y-1">
                  <span className="block text-[12.5px] font-medium">{t('doc.pubDate')}</span>
                  <Input type="date" value={day} min={earliest ? dateValue(earliest) : undefined} onChange={(e) => setDay(e.target.value)} className="w-40" />
                </label>
                <label className="space-y-1">
                  <span className="block text-[12.5px] font-medium">{t('doc.pubTime')}</span>
                  <Input type="time" value={time} onChange={(e) => setTime(e.target.value)} className="w-28" />
                </label>
                <div className="flex flex-wrap gap-1.5">
                  {[
                    { label: t('doc.pubTomorrow'), days: 1 },
                    { label: t('doc.pubInWeek'), days: 7 },
                    { label: t('doc.pubIn30'), days: 30 },
                  ].map((o) => (
                    <button
                      key={o.days}
                      type="button"
                      onClick={() => {
                        const d = startOfDayIn(o.days)
                        setDay(dateValue(d))
                        setTime('00:00')
                      }}
                      className="h-9 rounded-md border border-rule-strong bg-sheet px-2.5 text-[12.5px] text-ink-2 hover:bg-wash touch:h-10"
                    >
                      {o.label}
                    </button>
                  ))}
                </div>
              </div>
              <p className="text-[12.5px] text-muted">{t('doc.pubTimezone', { tz: Intl.DateTimeFormat().resolvedOptions().timeZone })}</p>
              {at &&
                (tooEarly ? (
                  <p className="text-rose">{t('doc.pubTooEarly', { when: dateTime(earliest!.toISOString()) })}</p>
                ) : backdated ? (
                  <p className="flex gap-2 text-amber">
                    <AlertTriangle className="mt-0.5 size-4 shrink-0" />
                    <span>{t('doc.pubBackdated', { v: draft.number, when: dateTime(at.toISOString()) })}</span>
                  </p>
                ) : (
                  <p className="text-ink-2">
                    {current
                      ? t('doc.pubLaterResult', { v: draft.number, when: dateTime(at.toISOString()), rel: relative(at.toISOString()), cur: current.number })
                      : t('doc.pubLaterResultFirst', { v: draft.number, when: dateTime(at.toISOString()), rel: relative(at.toISOString()) })}
                  </p>
                ))}
            </div>
          )}
        </Section>

        <Section n={4} title={t('doc.pubWho')}>
          <div className="space-y-2.5 rounded-md border border-rule px-3.5 py-3 text-ink-2">
            {detail.gates.length === 0 ? (
              <p>{t('doc.pubNoGates', { v: draft.number })}</p>
            ) : (
              <>
                <p className="flex gap-2">
                  <Users className="mt-0.5 size-4 shrink-0 text-muted" />
                  <span>
                    {current ? (
                      <>
                        {t('doc.pubOnCurrent', { n: number(onCurrent), cur: current.number })}
                        {onOlder > 0 && ' ' + t('doc.pubOnOlder', { n: number(onOlder) })}
                        {api.mode === 'test' && ' ' + t('doc.pubTestCounts')}
                      </>
                    ) : (
                      t('doc.pubFirstVersion')
                    )}
                  </span>
                </p>
                {required.length > 0 && (
                  <Rule tone="ink" label={t('gates.required')}>
                    {t('doc.pubRequired', { gates: g(required), v: draft.number })}
                  </Rule>
                )}
                {optional.length > 0 && (
                  <Rule tone="neutral" label={t('gates.optional')}>
                    {t('doc.pubOptional', { gates: g(optional), v: draft.number })}
                  </Rule>
                )}
                <p className="text-[12.5px] text-muted">
                  {at && !backdated ? t('doc.pubTimingLater', { when: dateTime(at.toISOString()) }) : t('doc.pubTimingNow')}
                </p>
              </>
            )}
          </div>
        </Section>
      </div>
    </Dialog>
  )
}

function Section({ n, title, children }: { n: number; title: string; children: ReactNode }) {
  return (
    <section>
      <h3 className="mb-2 flex items-center gap-2 text-[13.5px] font-semibold">
        <span className="grid size-5 place-items-center rounded-full bg-wash font-mono text-[11px] text-ink-2">{n}</span>
        {title}
      </h3>
      {children}
    </section>
  )
}

function Rule({ tone, label, children }: { tone: 'ink' | 'neutral'; label: string; children: ReactNode }) {
  return (
    <p className="flex items-start gap-2">
      <span
        className={cn(
          'mt-px inline-flex h-5 shrink-0 items-center rounded border px-1.5 text-xs font-medium',
          tone === 'ink' ? 'border-ink bg-ink text-paper' : 'border-rule bg-wash text-ink-2',
        )}
      >
        {label}
      </span>
      <span>{children}</span>
    </p>
  )
}

function Choice({
  checked,
  disabled,
  onClick,
  icon,
  title,
  hint,
}: {
  checked: boolean
  disabled?: boolean
  onClick: () => void
  icon: ReactNode
  title: string
  hint: string
}) {
  return (
    <button
      type="button"
      role="radio"
      aria-checked={checked}
      disabled={disabled}
      onClick={onClick}
      className={cn(
        'flex items-start gap-2.5 rounded-md border px-3 py-2.5 text-left transition-colors disabled:opacity-55',
        checked ? 'border-ink bg-wash/60 shadow-[inset_0_0_0_1px_var(--ink)]' : 'border-rule-strong hover:bg-wash/50',
      )}
    >
      <span className={cn('mt-0.5 [&_svg]:size-4', checked ? 'text-ink' : 'text-muted')}>{icon}</span>
      <span>
        <span className="block font-medium">{title}</span>
        <span className="block text-[12.5px] text-muted">{hint}</span>
      </span>
    </button>
  )
}
