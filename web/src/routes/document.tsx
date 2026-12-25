import { useCallback, useEffect, useMemo, useRef, useState, type CSSProperties, type ReactNode } from 'react'
import { Link, useBlocker, useNavigate, useParams, useSearch } from '@tanstack/react-router'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import {
  AlertTriangle,
  ArrowDown,
  Archive,
  ArrowLeft,
  Check,
  Copy,
  FilePen,
  FilePlus2,
  History,
  Loader2,
  Lock,
  MoreHorizontal,
  Pencil,
  RotateCcw,
  Send,
  Trash2,
  X,
} from 'lucide-react'
import { ApiError, del, get, patch, post } from '@/lib/api'
import { useWsApi } from '@/lib/ws'
import { can, useWorkspace } from '@/lib/session'
import { languageName } from '@/lib/languages'
import type { Category, Content, Document, DocumentDetail, Role, Version } from '@/lib/types'
import { useI18n } from '@/i18n'
import { cn } from '@/lib/utils'
import { PageHeader } from '@/components/shell'
import { VersionBadge } from '@/components/status'
import { countWords, LegalEditor } from '@/components/editor'
import { CopyButton } from '@/components/copy'
import { Button } from '@/components/ui/button'
import { Dialog } from '@/components/ui/dialog'
import { Field, Input, Textarea } from '@/components/ui/field'
import { Menu, MenuContent, MenuItem, MenuTrigger } from '@/components/ui/menu'
import { Select } from '@/components/ui/select'
import { Badge, ErrorNote, Mono, Panel, PanelHeader, Segmented, Skeleton, Tip } from '@/components/ui/misc'
import { hasContent, isBlank, useDraft, useVersion, type DraftModel } from '@/components/doc/use-draft'
import { LanguageTabs } from '@/components/doc/language-tabs'
import { PublishDialog } from '@/components/doc/publish-dialog'
import { CustomerPreview } from '@/components/doc/preview'
import { Compare } from '@/components/doc/compare'
import { CategoryBadge, CategorySelect } from '@/components/doc/category'
import { RetentionFields, fromRetentionForm, sameRetention, toRetentionForm } from '@/components/doc/retention'
import type { MessageKey } from '@/i18n/en'
import { PublicLinkCard } from '@/components/doc/public-link'
import { phText, VariablesCard, VariablesSheet } from '@/components/doc/variables'
import { isPlaceholderError, labelTokens, mapServerError, toForm, type Declaration } from '@/lib/placeholders'
import { MachineNotice, TranslateMenu, TranslateOptions, TranslateProgress, useMachineTranslation, useTranslateFlow } from '@/components/doc/translate'

type UrlTab = 'edit' | 'read' | 'preview' | 'compare'
type Tab = 'text' | 'preview' | 'compare'
type VState = 'current' | 'draft' | 'scheduled' | 'superseded'

function versionState(v: Version, currentId: string | null): VState {
  if (v.status === 'draft') return 'draft'
  if (v.id === currentId) return 'current'
  if (v.effective_at && new Date(v.effective_at) > new Date()) return 'scheduled'
  return 'superseded'
}

export function DocumentPage() {
  const { id } = useParams({ strict: false }) as { id: string }
  const api = useWsApi()
  const detail = useQuery({
    queryKey: ['document', api.slug, id, api.mode],
    queryFn: () => get<DocumentDetail>(api.withMode(`/documents/${id}`)),
  })
  // Each save reads the document again. When that fails, the editor stays: it can hold text that is not saved yet.
  if (!detail.data) return detail.isError ? <ErrorNote error={detail.error} /> : <Skeleton className="h-96" />
  return <DocumentWorkspace key={id} detail={detail.data} />
}

function DocumentWorkspace({ detail: d }: { detail: DocumentDetail }) {
  const { t } = useI18n()
  const search = useSearch({ strict: false }) as { v?: number; tab?: UrlTab }
  const navigate = useNavigate()
  const { base, role, ws } = useWorkspace()
  const api = useWsApi()
  const qc = useQueryClient()
  const docId = d.document.id
  const draft = d.versions.find((v) => v.status === 'draft') ?? null
  const current = d.versions.find((v) => v.id === d.current_version_id) ?? null
  const scheduled = d.versions.find((v) => versionState(v, d.current_version_id) === 'scheduled') ?? null
  const canEdit = can(role, 'editor') && !d.document.archived_at
  const fallback = (canEdit ? draft : null) ?? current ?? scheduled ?? draft ?? d.versions[0]
  const selected = d.versions.find((v) => v.number === search.v) ?? fallback
  const tab: Tab = search.tab === 'preview' ? 'preview' : search.tab === 'compare' && d.versions.length > 1 ? 'compare' : 'text'
  const go = (v: number | undefined, next: Tab) =>
    navigate({ to: `${base}/documents/${docId}`, search: { v, tab: next === 'text' ? undefined : next }, replace: true })
  const langs = [ws.default_language, ...ws.languages.filter((l) => l !== ws.default_language)]
  const [lang, setLang] = useState(langs[0])
  const model = useDraft(docId, draft)
  const [publishing, setPublishing] = useState(false)
  // On a wide screen the bar above the text sticks, and so does the editor's toolbar right below it. The bar's height
  // depends on the width: its controls wrap when they do not fit beside each other.
  const [barHeight, setBarHeight] = useState(52)
  const bar = useCallback((el: HTMLDivElement | null) => {
    if (!el) return
    const watch = new ResizeObserver(() => setBarHeight(el.getBoundingClientRect().height))
    watch.observe(el)
    return () => watch.disconnect()
  }, [])
  const details = useRef<HTMLElement>(null)
  // The variables sheet: add opens it with a new variable (a string fills in
  // its name); insert puts that variable at the editor's cursor once declared.
  const [sheet, setSheet] = useState<{ open: boolean; add?: string | boolean; insert?: (name: string) => void }>({ open: false })

  // Leaving the page saves first; only a failed save asks before leaving.
  const dirtyRef = useRef(false)
  dirtyRef.current = model.dirty
  const flushRef = useRef(model.flush)
  flushRef.current = model.flush
  const blocker = useBlocker({
    shouldBlockFn: async ({ current: from, next }) => {
      if (from.pathname === next.pathname || !dirtyRef.current) return false
      return !(await flushRef.current())
    },
    enableBeforeUnload: () => dirtyRef.current,
    withResolver: true,
  })

  // Cmd/Ctrl+S saves at once instead of waiting for the autosave.
  useEffect(() => {
    const h = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 's') {
        e.preventDefault()
        void flushRef.current()
      }
    }
    window.addEventListener('keydown', h)
    return () => window.removeEventListener('keydown', h)
  }, [])

  const startDraft = async () => {
    try {
      const v = await post<Version>(api.path(`/documents/${docId}/draft`))
      await qc.invalidateQueries({ queryKey: ['document', api.slug, docId] })
      go(v.number, 'text')
    } catch (e) {
      toast.error((e as Error).message)
    }
  }

  const isDraft = selected?.status === 'draft'
  const state = selected ? versionState(selected, d.current_version_id) : null
  // A published version's variables are frozen with it.
  const shownVersion = useVersion(docId, selected && !isDraft ? selected.number : undefined)
  const declaration: Declaration | null = isDraft ? model.placeholders : (shownVersion.data?.version.placeholders ?? null)
  const saveError = model.state.kind === 'error' ? (model.state.error ?? new Error(model.state.message)) : undefined
  const phForms = useMemo(() => (model.placeholders?.items ?? []).map(toForm), [model.placeholders])
  const phError = isDraft ? mapServerError(saveError, phForms) : null
  const phErrorName = phError?.id ? phForms.find((f) => f.id === phError.id)?.name : undefined
  const statusLine = [
    current ? t('doc.currentV', { v: current.number }) : t('documents.notPublished'),
    scheduled ? t('doc.scheduledV', { v: scheduled.number }) : null,
    draft ? t('doc.draftV', { v: draft.number }) : null,
  ].filter((s): s is string => !!s)

  return (
    <div>
      <PageHeader
        back={
          <Link to="/w/$ws/documents" params={{ ws: ws.slug }} className="tap inline-flex items-center gap-1 text-[13px] text-muted hover:text-ink">
            <ArrowLeft className="size-3.5" />
            {t('nav.documents')}
          </Link>
        }
        title={
          <span className="flex flex-wrap items-center gap-2.5 *:min-w-0">
            <span>{d.document.name}</span>
            {d.document.archived_at && <Badge tone="amber">{t('common.archived')}</Badge>}
          </span>
        }
        description={
          <span className="flex flex-wrap items-center gap-x-2 gap-y-1">
            <Mono>{d.document.key}</Mono>
            <CategoryBadge category={d.document.category} confirmed={!!d.document.category_confirmed_at} />
            {statusLine.map((s) => (
              <span key={s}>· {s}</span>
            ))}
          </span>
        }
        actions={<DocumentActions doc={d.document} role={role} />}
      />

      <div className="grid grid-cols-1 gap-6 lg:grid-cols-[minmax(0,1fr)_16rem]" style={{ '--doc-bar': `${barHeight}px` } as CSSProperties}>
        <div className="min-w-0">
          {!selected ? (
            <Panel className="px-6 py-10 text-center text-muted">{t('doc.noVersions')}</Panel>
          ) : (
            <>
              {/* Which version, which view, and the one next step. */}
              <div ref={bar} className="mb-3 flex flex-wrap items-center gap-2 lg:sticky lg:top-[calc(var(--band)+3.5rem)] lg:z-20 lg:-mx-2 lg:mb-1 lg:min-h-[52px] lg:bg-paper/95 lg:px-2 lg:py-2 lg:backdrop-blur">
                <div className="lg:hidden">
                  <Select
                    size="sm"
                    aria-label={t('doc.versions')}
                    className="w-auto min-w-36"
                    value={String(selected.number)}
                    onChange={(v) => go(Number(v), tab)}
                    options={d.versions.map((v) => ({
                      value: String(v.number),
                      label: `v${v.number} · ${t(`version.${versionState(v, d.current_version_id)}`)}`,
                    }))}
                  />
                </div>
                <span className="hidden items-center gap-2 lg:inline-flex">
                  <span className="font-mono text-[13px] text-ink-2 tabular-nums">v{selected.number}</span>
                  <VersionBadge state={state!} />
                </span>
                <Segmented
                  className="lg:ml-2"
                  value={tab}
                  onChange={(next) => go(selected.number, next)}
                  options={[
                    { value: 'text', label: isDraft && canEdit ? t('doc.tabWrite') : t('doc.tabText') },
                    { value: 'preview', label: t('doc.tabPreview') },
                    ...(d.versions.length > 1 ? [{ value: 'compare' as Tab, label: t('doc.compare') }] : []),
                  ]}
                />
                {/* On a narrow screen the cards beside the text are below it, however long it is. */}
                <Button
                  size="sm"
                  variant="ghost"
                  className="lg:hidden"
                  onClick={() => {
                    details.current?.focus({ preventScroll: true })
                    details.current?.scrollIntoView()
                  }}
                >
                  <ArrowDown />
                  {t('doc.details')}
                </Button>
                <span className="flex-1 max-sm:hidden" />
                {isDraft ? (
                  <div className="flex flex-wrap items-center gap-3">
                    {canEdit && <SaveIndicator model={model} />}
                    {can(role, 'publisher') ? (
                      <Button
                        variant="seal"
                        size="sm"
                        disabled={!model.ready || model.state.kind === 'conflict' || !!d.document.archived_at}
                        onClick={async () => {
                          await model.flush()
                          setPublishing(true)
                        }}
                      >
                        <Send />
                        {t('doc.publishEllipsis')}
                      </Button>
                    ) : (
                      canEdit && (
                        <Tip tap content={t('doc.publishNeedsRole')}>
                          <span>
                            <Button variant="seal" size="sm" disabled>
                              <Send />
                              {t('doc.publishEllipsis')}
                            </Button>
                          </span>
                        </Tip>
                      )
                    )}
                  </div>
                ) : draft ? (
                  <Button size="sm" onClick={() => go(draft.number, 'text')}>
                    <FilePen />
                    {t('doc.openDraft', { v: draft.number })}
                  </Button>
                ) : (
                  canEdit && (
                    <Button size="sm" variant="primary" onClick={startDraft}>
                      <FilePlus2 />
                      {t('doc.newVersion')}
                    </Button>
                  )
                )}
              </div>

              {isDraft && model.state.kind === 'conflict' && (
                <div className="mb-3 flex flex-wrap items-center justify-between gap-3 rounded-lg border border-amber/30 bg-amber-wash px-4 py-3 text-[13.5px] text-amber">
                  <span>{t('doc.conflict')}</span>
                  <Button size="sm" onClick={() => void model.reload()}>
                    {t('doc.reload')}
                  </Button>
                </div>
              )}

              {tab === 'text' &&
                (isDraft ? (
                  <DraftView
                    docId={docId}
                    model={model}
                    langs={langs}
                    lang={lang}
                    setLang={setLang}
                    readOnly={!canEdit}
                    docName={d.document.name}
                    previous={current?.number ?? null}
                    onVariables={(add, insert) => setSheet({ open: true, add, insert })}
                  />
                ) : (
                  <ReadView docId={docId} version={selected} state={state!} langs={langs} lang={lang} setLang={setLang} />
                ))}
              {tab === 'preview' && (
                <PreviewView
                  docId={docId}
                  version={selected}
                  model={isDraft ? model : null}
                  langs={langs}
                  lang={lang}
                  setLang={setLang}
                  previous={current?.number ?? null}
                  optional={d.gates.length > 0 && d.gates.every((g) => !g.required)}
                  canSanitize={can(role, 'editor')}
                  placeholders={declaration}
                />
              )}
              {tab === 'compare' && (
                <Compare
                  key={selected.id}
                  docId={docId}
                  versions={d.versions}
                  langs={langs}
                  initialFrom={compareFrom(d.versions, selected, current)}
                  initialTo={selected.number}
                  liveDraft={draft && model.ready ? { number: draft.number, contents: model.contents } : undefined}
                />
              )}
            </>
          )}
        </div>

        <aside ref={details} tabIndex={-1} aria-label={t('doc.details')} className="scroll-mt-24 space-y-4 lg:pt-[calc(var(--doc-bar)+0.5rem)]">
          {selected && isDraft && draft && (
            <DraftCard
              draft={draft}
              model={model}
              langs={langs}
              readOnly={!canEdit}
              canDiscard={!!current || !!scheduled}
              onDiscarded={() => go(undefined, 'text')}
            />
          )}
          {selected && isDraft && draft && model.ready && (
            <VariablesCard
              declaration={model.placeholders}
              readOnly={!canEdit}
              error={phErrorName && phError ? { name: phErrorName, error: phError.error } : null}
              onOpen={(add) => setSheet({ open: true, add })}
            />
          )}
          {selected && !isDraft && declaration && <VariablesCard declaration={declaration} readOnly frozen onOpen={() => setSheet({ open: true })} />}
          {selected && !isDraft && <VersionCard version={selected} state={state!} detail={d} />}
          <VersionList detail={d} selected={selected} onSelect={(v) => go(v.number, tab)} />
          <PublicLinkCard detail={d} role={role} />
          <GatesCard detail={d} />
        </aside>
      </div>

      <VariablesSheet
        open={sheet.open}
        onOpenChange={(open) => setSheet((s) => (open ? s : { open: false }))}
        declaration={declaration}
        readOnly={!isDraft || !canEdit}
        frozen={!isDraft}
        langs={langs}
        contents={isDraft ? Object.fromEntries(Object.entries(model.contents).map(([l, c]) => [l, c.body_html])) : {}}
        saveError={isDraft ? saveError : undefined}
        saving={model.state.kind === 'pending' || model.state.kind === 'saving'}
        addName={sheet.add}
        onApply={(decl, added) => {
          model.setPlaceholders(decl)
          if (sheet.insert && added.length > 0) sheet.insert(added[0])
          // Save now rather than after the autosave pause: the sheet waits for the answer.
          setTimeout(() => void model.flush(), 0)
        }}
      />

      {draft && model.ready && (
        <PublishDialog open={publishing} onOpenChange={setPublishing} detail={d} draft={draft} model={model} langs={langs} onPublished={(n) => go(n, 'text')} />
      )}

      <Dialog
        open={blocker.status === 'blocked'}
        onOpenChange={(o) => !o && blocker.reset?.()}
        title={t('doc.leaveTitle')}
        description={t('doc.leaveHint')}
        footer={
          <>
            <Button onClick={() => blocker.reset?.()}>{t('doc.leaveStay')}</Button>
            <Button variant="danger" onClick={() => blocker.proceed?.()}>
              {t('doc.leaveAnyway')}
            </Button>
          </>
        }
      />
    </div>
  )
}

/** Compare a draft with what is in effect; a published version with the one before it. */
function compareFrom(versions: Version[], selected: Version, current: Version | null) {
  if (selected.status === 'draft' && current) return current.number
  const older = versions.filter((v) => v.number < selected.number).sort((a, b) => b.number - a.number)[0]
  return older?.number ?? selected.number
}

function SaveIndicator({ model }: { model: DraftModel }) {
  const { t, locale, dateTime } = useI18n()
  const s = model.state
  const base = 'inline-flex items-center gap-1.5 text-[12.5px] sm:whitespace-nowrap'
  switch (s.kind) {
    case 'saving':
      return (
        <span className={cn(base, 'text-muted')} role="status">
          <Loader2 className="size-3.5 animate-spin" />
          {t('doc.saving')}
        </span>
      )
    case 'pending':
      return (
        <span className={cn(base, 'text-muted')} role="status">
          <span className="size-1.5 rounded-full bg-amber" />
          {t('doc.editing')}
        </span>
      )
    case 'needsTitle':
      return (
        <span className={cn(base, 'text-rose')} role="status">
          <AlertTriangle className="size-3.5" />
          {t('doc.needsTitle', { lang: languageName(s.language, locale) })}
        </span>
      )
    case 'empty':
      return (
        <span className={cn(base, 'text-rose')} role="status">
          <AlertTriangle className="size-3.5" />
          {t('doc.emptyDraft')}
        </span>
      )
    case 'error':
      return (
        <span className={cn(base, 'text-rose')} role="status">
          <Tip tap content={s.message}>
            <span className="tap inline-flex items-center gap-1.5">
              <AlertTriangle className="size-3.5" />
              {t('doc.saveFailed')}
            </span>
          </Tip>
          <button type="button" className="tap underline underline-offset-2 hover:text-ink" onClick={() => void model.flush()}>
            {t('doc.retry')}
          </button>
        </span>
      )
    case 'conflict':
      return (
        <span className={cn(base, 'text-amber')} role="status">
          <AlertTriangle className="size-3.5" />
          {t('doc.notSaved')}
        </span>
      )
    default:
      return (
        <span className={cn(base, 'text-muted')} role="status">
          <Check className="size-3.5 text-seal" />
          {s.at ? (
            <Tip tap content={dateTime(s.at)}>
              <span>{t('doc.saved')}</span>
            </Tip>
          ) : (
            t('doc.allSaved')
          )}
        </span>
      )
  }
}

/** The writing surface for the draft, one language at a time. */
function DraftView({
  docId,
  model,
  langs,
  lang,
  setLang,
  readOnly,
  docName,
  previous,
  onVariables,
}: {
  docId: string
  model: DraftModel
  langs: string[]
  lang: string
  setLang: (l: string) => void
  readOnly: boolean
  docName: string
  /** The version in effect: an empty language can start from its text. */
  previous: number | null
  /** Opens the variables sheet, with a new variable when add is set. */
  onVariables: (add?: string | boolean, insert?: (name: string) => void) => void
}) {
  const { t, tn, locale } = useI18n()
  const [words, setWords] = useState(0)
  const prev = useVersion(docId, previous ?? undefined)
  const def = langs[0]
  const mt = useMachineTranslation()
  const flow = useTranslateFlow({ docId, def, model })
  if (model.error) return <ErrorNote error={model.error} />
  if (!model.ready) return <Skeleton className="h-[32rem]" />
  const c = model.contents[lang]
  const name = (l: string) => languageName(l, locale)
  // Machine translation starts from the default language's text, as it is now.
  const canTranslate = mt.enabled && !readOnly && lang !== def && hasContent(model.contents[def])
  const translating = flow.running?.lang === lang ? flow.running : null

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <LanguageTabs langs={langs} value={lang} onChange={setLang} filled={(l) => hasContent(model.contents[l])} />
        <div className="flex items-center gap-3 text-[12.5px] text-muted">
          {c && <span className="tabular-nums">{tn('doc.words', words)}</span>}
          {c && lang !== def && !readOnly && (
            <button type="button" className="tap inline-flex items-center gap-1 text-left hover:text-rose" onClick={() => model.removeLanguage(lang)}>
              <X className="size-3.5" />
              {t('doc.removeLanguage', { lang: name(lang) })}
            </button>
          )}
        </div>
      </div>

      {c && lang !== def && <p className="-mt-1 text-[12.5px] text-muted">{t('doc.otherLangNote', { lang: name(lang), def: name(def) })}</p>}

      {c && !translating && flow.machine[lang] && <MachineNotice onDismiss={() => flow.dismiss(lang)} />}

      {model.state.kind === 'error' && isPlaceholderError(model.state.error) && (
        <TextProblem error={model.state.error} declaration={model.placeholders} readOnly={readOnly} onVariables={onVariables} />
      )}

      {translating ? (
        <TranslateProgress provider={translating.provider} def={def} />
      ) : !c ? (
        <EmptyLanguage
          lang={lang}
          def={def}
          readOnly={readOnly}
          source={model.contents[def]}
          previous={previous !== null ? { number: previous, content: prev.data?.contents.find((x) => x.language === lang) } : undefined}
          onPrevious={(from) => model.startLanguage(lang, from)}
          onCopy={() => model.startLanguage(lang, model.contents[def])}
          onBlank={() => model.startLanguage(lang, { language: lang, title: lang === def ? docName : '', body_html: '' })}
          translate={canTranslate ? <TranslateOptions providers={mt.providers} def={def} lang={lang} flow={flow} /> : undefined}
        />
      ) : (
        <div className="rounded-lg border border-rule bg-sheet shadow-[0_1px_2px_rgb(14_18_34/0.04)] transition-colors focus-within:border-rule-strong">
          <LegalEditor
            key={lang}
            value={c.body_html}
            readOnly={readOnly}
            onChange={(html) => model.setBody(lang, html)}
            onWords={setWords}
            variables={{ items: model.placeholders?.items ?? [], language: lang, onNew: readOnly ? undefined : (insert) => onVariables(true, insert) }}
            placeholder={t('doc.bodyPlaceholder')}
            stickyClassName="top-[calc(var(--band)+3.5rem)] lg:top-[calc(var(--band)+3.5rem+var(--doc-bar))] rounded-t-lg"
            bodyClassName="px-5 pb-16 sm:px-12"
            toolbarEnd={canTranslate ? <TranslateMenu providers={mt.providers} def={def} lang={lang} flow={flow} /> : undefined}
            header={
              <div className="mx-auto max-w-[68ch] px-5 pt-8 pb-4 sm:box-content sm:px-12 sm:pt-10">
                {/* One line of text that wraps, so a long title stays inside the page on a phone. */}
                <textarea
                  aria-label={t('doc.title')}
                  rows={1}
                  value={c.title}
                  readOnly={readOnly}
                  onChange={(e) => model.setTitle(lang, e.target.value.replace(/[\r\n]+/g, ' '))}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter') e.preventDefault()
                  }}
                  placeholder={t('doc.titlePlaceholder')}
                  className={cn(
                    'field-sizing-content block w-full resize-none overflow-hidden bg-transparent font-serif text-[24px] leading-tight font-semibold text-ink outline-none placeholder:text-muted/60 sm:text-[30px]',
                    model.state.kind === 'needsTitle' && model.state.language === lang && 'placeholder:text-rose/70',
                  )}
                />
              </div>
            }
          />
        </div>
      )}
      {flow.dialog}
    </div>
  )
}

/** Why the last save was refused, when it is about variables, and the way to fix it. */
function TextProblem({
  error,
  declaration,
  readOnly,
  onVariables,
}: {
  error: unknown
  declaration: Declaration | null
  readOnly: boolean
  onVariables: (add?: string | boolean) => void
}) {
  const i18n = useI18n()
  const { t } = i18n
  const forms = useMemo(() => (declaration?.items ?? []).map(toForm), [declaration])
  const m = mapServerError(error, forms)
  if (!m) return null
  const undeclared = error instanceof ApiError && error.details?.reason === 'undeclared' && typeof error.details?.name === 'string' ? error.details.name : null
  return (
    <div role="alert" className="flex flex-wrap items-center justify-between gap-x-3 gap-y-2 rounded-lg border border-rose/30 bg-rose-wash px-4 py-2.5 text-[13px] text-rose">
      <span className="flex min-w-0 items-start gap-2">
        <AlertTriangle className="mt-0.5 size-3.5 shrink-0" />
        <span>
          <span className="font-medium">{t('ph.notSaved')}</span> {phText(m.error, i18n)}
        </span>
      </span>
      {!readOnly && (
        <Button size="sm" onClick={() => onVariables(undeclared ?? undefined)}>
          {undeclared ? t('ph.declare', { token: `{{${undeclared}}}` }) : t('ph.open')}
        </Button>
      )}
    </div>
  )
}

function EmptyLanguage({
  lang,
  def,
  readOnly,
  source,
  previous,
  onPrevious,
  onCopy,
  onBlank,
  translate,
}: {
  lang: string
  def: string
  readOnly: boolean
  source?: Content
  previous?: { number: number; content?: Content }
  onPrevious: (from: Content) => void
  onCopy: () => void
  onBlank: () => void
  /** Machine translation buttons, when this person may use them. */
  translate?: ReactNode
}) {
  const { t, locale } = useI18n()
  const name = (l: string) => languageName(l, locale)
  return (
    <div className="flex flex-col items-center rounded-lg border border-dashed border-rule-strong bg-sheet px-6 py-14 text-center">
      <p className="text-[15px] font-medium">{t('doc.langMissingTitle', { lang: name(lang) })}</p>
      <p className="mt-1 max-w-md text-[13px] text-muted">
        {lang === def ? t('doc.defaultMissingHint') : t('doc.langMissingHint', { lang: name(lang), def: name(def) })}
      </p>
      {!readOnly && (
        <div className="mt-5 flex flex-wrap justify-center gap-2">
          {previous?.content && hasContent(previous.content) && (
            <Button variant="primary" onClick={() => onPrevious(previous.content!)}>
              <History />
              {t('doc.startFromPrevious', { v: previous.number })}
            </Button>
          )}
          {lang !== def && hasContent(source) && (
            <Button variant={previous?.content ? 'secondary' : 'primary'} onClick={onCopy}>
              <Copy />
              {t('doc.copyFrom', { lang: name(def) })}
            </Button>
          )}
          {translate}
          <Button onClick={onBlank}>
            <FilePen />
            {t('doc.startBlank')}
          </Button>
        </div>
      )}
    </div>
  )
}

/** A published version as the reader will see it. Published text cannot change. */
function ReadView({
  docId,
  version,
  state,
  langs,
  lang,
  setLang,
}: {
  docId: string
  version: Version
  state: VState
  langs: string[]
  lang: string
  setLang: (l: string) => void
}) {
  const { t, dateTime } = useI18n()
  const q = useVersion(docId, version.number)
  const has = (l: string) => !!q.data?.contents.some((c) => c.language === l)
  const c = q.data?.contents.find((x) => x.language === lang) ?? q.data?.contents.find((x) => x.language === langs[0]) ?? q.data?.contents[0]

  return (
    <div className="space-y-3">
      <LanguageTabs langs={langs} value={c?.language ?? lang} onChange={setLang} available={q.data ? has : undefined} />
      {q.isError ? (
        <ErrorNote error={q.error} />
      ) : !c ? (
        <Skeleton className="h-[32rem]" />
      ) : (
        <article className="rounded-lg border border-rule bg-sheet">
          <div className="flex flex-wrap items-center gap-x-2 gap-y-1 rounded-t-lg border-b border-rule bg-wash/50 px-5 py-2.5 text-[12.5px] text-muted sm:px-12">
            <Lock className="size-3.5" />
            <span>
              {t(state === 'scheduled' ? 'doc.takesEffect' : state === 'current' ? 'doc.effectiveSince' : 'doc.wasInEffect', {
                when: dateTime(version.effective_at),
              })}
            </span>
            <span aria-hidden>·</span>
            <span>{t('doc.frozenNote')}</span>
          </div>
          <div className="px-5 py-8 sm:px-12 sm:py-10">
            <div className="mx-auto max-w-[68ch]">
              <h2 className="mb-6 font-serif text-[26px] leading-tight font-semibold sm:text-[30px]">{c.title || t('doc.untitled')}</h2>
              {c.body_html ? (
                <div className="legal" dangerouslySetInnerHTML={{ __html: labelTokens(c.body_html, q.data?.version.placeholders, c.language) }} />
              ) : (
                <p className="text-muted">{t('doc.emptyBody')}</p>
              )}
            </div>
          </div>
          {c.sha256 && (
            <footer className="flex flex-wrap items-center gap-2 border-t border-rule px-5 py-3 text-[12px] text-muted sm:px-12">
              <Tip tap content={t('doc.fingerprintHint')}>
                <span tabIndex={0} className="tap cursor-help underline decoration-dotted underline-offset-2">
                  {t('doc.fingerprint')}
                </span>
              </Tip>
              <Mono className="min-w-0 truncate text-[11.5px] text-muted">{c.sha256}</Mono>
              <CopyButton value={c.sha256} />
            </footer>
          )}
        </article>
      )}
    </div>
  )
}

function PreviewView({
  docId,
  version,
  model,
  langs,
  lang,
  setLang,
  previous,
  optional,
  canSanitize,
  placeholders,
}: {
  docId: string
  version: Version
  model: DraftModel | null
  langs: string[]
  lang: string
  setLang: (l: string) => void
  previous: number | null
  optional: boolean
  canSanitize: boolean
  placeholders: Declaration | null
}) {
  const { t, locale } = useI18n()
  const q = useVersion(docId, model ? undefined : version.number)
  const pick = (l: string): Content | undefined =>
    model ? (hasContent(model.contents[l]) ? model.contents[l] : undefined) : q.data?.contents.find((c) => c.language === l)
  const def = langs[0]
  if (!model && !q.data) return q.isError ? <ErrorNote error={q.error} /> : <Skeleton className="h-[32rem]" />
  if (model && !model.ready) return <Skeleton className="h-[32rem]" />
  const own = pick(lang)
  const shown = own ?? pick(def)
  return (
    <div className="space-y-3">
      {!own && lang !== def && shown && (
        <p className="rounded-md border border-rule bg-wash/60 px-3 py-2 text-[13px] text-ink-2">
          {t('doc.previewFallback', { lang: languageName(lang, locale), def: languageName(def, locale) })}
        </p>
      )}
      <CustomerPreview
        title={shown?.title ?? ''}
        html={shown?.body_html ?? ''}
        language={shown?.language ?? lang}
        version={version.number}
        previous={previous}
        optional={optional}
        sanitize={!!model && canSanitize}
        placeholders={placeholders}
        controls={<LanguageTabs langs={langs} value={lang} onChange={setLang} filled={(l) => !!pick(l)} />}
      />
    </div>
  )
}

function textOf(html: string) {
  return new DOMParser().parseFromString(html, 'text/html').body.textContent ?? ''
}

function DraftCard({
  draft,
  model,
  langs,
  readOnly,
  canDiscard,
  onDiscarded,
}: {
  draft: Version
  model: DraftModel
  langs: string[]
  readOnly: boolean
  canDiscard: boolean
  onDiscarded: () => void
}) {
  const { t, tn, locale, relative } = useI18n()
  const api = useWsApi()
  const qc = useQueryClient()
  const [discarding, setDiscarding] = useState(false)
  return (
    <Panel>
      <PanelHeader title={t('doc.thisDraft', { v: draft.number })} />
      <div className="space-y-4 px-4 py-3">
        <Field label={t('doc.changeSummary')} hint={t('doc.summaryHint')}>
          {(id) => (
            <Textarea
              id={id}
              className="min-h-[4.5rem] text-[13px]"
              value={model.summary}
              disabled={readOnly || !model.ready}
              placeholder={t('doc.changeSummaryPlaceholder')}
              onChange={(e) => model.setSummary(e.target.value)}
            />
          )}
        </Field>
        <div>
          <p className="mb-1.5 text-[13px] font-medium">{t('doc.languages')}</p>
          <ul className="space-y-1">
            {langs.map((l, i) => {
              const c = model.contents[l]
              const ok = hasContent(c) && !isBlank(c!.body_html)
              return (
                <li key={l} className="flex items-center gap-2 text-[13px]">
                  {ok ? <Check className="size-3.5 text-seal" /> : <span className="mx-[3px] size-2 rounded-full border border-muted" />}
                  <span className={cn(!ok && 'text-muted')}>{languageName(l, locale)}</span>
                  <span className="ml-auto text-[12px] text-muted tabular-nums">
                    {ok ? tn('doc.words', countWords(textOf(c!.body_html))) : i === 0 ? t('doc.required') : t('doc.notWritten')}
                  </span>
                </li>
              )
            })}
          </ul>
        </div>
        <p className="text-[12px] text-muted">{t('doc.draftEditedShort', { when: relative(draft.updated_at), who: draft.updated_by || '—' })}</p>
        {canDiscard && !readOnly && (
          <button type="button" className="tap inline-flex items-center gap-1.5 text-[12.5px] text-muted hover:text-rose" onClick={() => setDiscarding(true)}>
            <Trash2 className="size-3.5" />
            {t('doc.discard')}
          </button>
        )}
      </div>
      <Dialog
        open={discarding}
        onOpenChange={setDiscarding}
        title={t('doc.discardTitle', { v: draft.number })}
        description={t('doc.discardHint')}
        footer={
          <>
            <Button onClick={() => setDiscarding(false)}>{t('common.cancel')}</Button>
            <Button
              variant="danger"
              onClick={async () => {
                try {
                  await del(api.path(`/documents/${draft.document_id}/draft`))
                  setDiscarding(false)
                  await qc.invalidateQueries({ queryKey: ['document', api.slug, draft.document_id] })
                  onDiscarded()
                } catch (e) {
                  toast.error((e as Error).message)
                }
              }}
            >
              {t('doc.discard')}
            </Button>
          </>
        }
      />
    </Panel>
  )
}

function VersionCard({ version, state, detail }: { version: Version; state: VState; detail: DocumentDetail }) {
  const { t, dateTime, number } = useI18n()
  const st = detail.stats.find((s) => s.version_id === version.id)
  return (
    <Panel>
      <PanelHeader title={t('doc.versionN', { v: version.number })} actions={<VersionBadge state={state} />} />
      <dl className="space-y-2.5 px-4 py-3 text-[13px]">
        <Row label={state === 'scheduled' ? t('doc.takesEffectLabel') : t('doc.effectiveLabel')}>{dateTime(version.effective_at)}</Row>
        {version.published_at && <Row label={t('doc.publishedAtLabel')}>{dateTime(version.published_at)}</Row>}
        {version.backdated && (
          <Row label={t('doc.backdatedLabel')}>
            <Badge tone="amber">{t('doc.backdated')}</Badge>
            <p className="mt-1 text-[12.5px] text-muted">{t('doc.backdatedHint')}</p>
          </Row>
        )}
        {version.published_by && <Row label={t('doc.publishedByLabel')}>{version.published_by}</Row>}
        <Row label={t('doc.changeSummary')}>{version.change_summary || <span className="text-muted">{t('doc.noSummary')}</span>}</Row>
        {st && state !== 'scheduled' && <Row label={t('doc.acceptances')}>{t('doc.acceptedStanding', { n: number(st.accepted), s: number(st.standing) })}</Row>}
      </dl>
    </Panel>
  )
}

function Row({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div>
      <dt className="text-[12px] text-muted">{label}</dt>
      <dd className="mt-0.5 break-words text-ink">{children}</dd>
    </div>
  )
}

function VersionList({ detail: d, selected, onSelect }: { detail: DocumentDetail; selected: Version | undefined; onSelect: (v: Version) => void }) {
  const { t, tn, date } = useI18n()
  return (
    <Panel>
      <PanelHeader title={t('doc.versions')} />
      <ol className="divide-y divide-rule">
        {d.versions.map((v) => {
          const state = versionState(v, d.current_version_id)
          const st = d.stats.find((s) => s.version_id === v.id)
          return (
            <li key={v.id}>
              <button
                type="button"
                onClick={() => onSelect(v)}
                aria-current={selected?.id === v.id || undefined}
                className={cn(
                  'flex w-full items-start gap-3 px-4 py-2.5 text-left hover:bg-wash/60',
                  selected?.id === v.id && 'bg-wash shadow-[inset_2px_0_0_var(--ink)]',
                )}
              >
                <span className="w-7 pt-0.5 font-mono whitespace-nowrap text-[13px] text-ink-2 tabular-nums">v{v.number}</span>
                <span className="min-w-0 flex-1">
                  <span className="flex flex-wrap items-center gap-1.5">
                    <VersionBadge state={state} />
                    {v.effective_at && <span className="text-[12px] text-muted">{date(v.effective_at)}</span>}
                    {v.backdated && (
                      <Tip content={t('doc.backdatedTip', { when: date(v.published_at!) })}>
                        <span>
                          <Badge tone="amber">{t('doc.backdated')}</Badge>
                        </span>
                      </Tip>
                    )}
                  </span>
                  <span className="mt-1 block truncate text-[12.5px] text-muted">
                    {v.change_summary || (v.status === 'draft' ? t('doc.untitledDraft') : t('doc.noSummary'))}
                  </span>
                  {st && st.standing > 0 && <span className="mt-0.5 block text-[12px] text-muted tabular-nums">{tn('doc.standingShort', st.standing)}</span>}
                </span>
              </button>
            </li>
          )
        })}
      </ol>
    </Panel>
  )
}

function GatesCard({ detail: d }: { detail: DocumentDetail }) {
  const { t } = useI18n()
  const { ws } = useWorkspace()
  return (
    <Panel>
      <PanelHeader title={t('doc.usedIn')} />
      {d.gates.length === 0 ? (
        <p className="px-4 py-3 text-[13px] text-muted">{t('doc.notInGates')}</p>
      ) : (
        <ul className="divide-y divide-rule">
          {d.gates.map((g) => (
            <li key={g.id} className="px-4 py-2.5">
              <div className="flex items-center justify-between gap-2">
                <Link to="/w/$ws/gates/$id" params={{ ws: ws.slug, id: g.id }} className="tap min-w-0 truncate text-[13.5px] hover:underline">
                  {g.name}
                </Link>
                <Badge tone={g.required ? 'ink' : 'neutral'}>{g.required ? t('gates.required') : t('gates.optional')}</Badge>
              </div>
              <p className="mt-0.5 text-[12px] text-muted">{g.required ? t('doc.gateRequiredHint') : t('doc.gateOptionalHint')}</p>
            </li>
          ))}
        </ul>
      )}
    </Panel>
  )
}

function DocumentActions({ doc, role }: { doc: Document; role: Role }) {
  const { t } = useI18n()
  const api = useWsApi()
  const qc = useQueryClient()
  const [editing, setEditing] = useState(false)
  const refresh = () => {
    qc.invalidateQueries({ queryKey: ['document', api.slug, doc.id] })
    qc.invalidateQueries({ queryKey: ['documents', api.slug] })
  }
  const setArchived = async (archive: boolean) => {
    try {
      await post(api.path(`/documents/${doc.id}/${archive ? 'archive' : 'restore'}`))
      toast.success(archive ? t('doc.archivedToast') : t('doc.restoredToast'))
      refresh()
    } catch (e) {
      toast.error((e as Error).message)
    }
  }
  if (!can(role, 'editor')) return null
  return (
    <>
      <Menu>
        <MenuTrigger asChild>
          <Button size="icon" aria-label={t('common.more')}>
            <MoreHorizontal />
          </Button>
        </MenuTrigger>
        <MenuContent>
          <MenuItem onSelect={() => setEditing(true)}>
            <Pencil />
            {t('doc.editDetails')}
          </MenuItem>
          {can(role, 'publisher') &&
            (doc.archived_at ? (
              <MenuItem onSelect={() => setArchived(false)}>
                <RotateCcw />
                {t('doc.restore')}
              </MenuItem>
            ) : (
              <MenuItem danger onSelect={() => setArchived(true)}>
                <Archive />
                {t('doc.archive')}
              </MenuItem>
            ))}
        </MenuContent>
      </Menu>
      <EditDetails doc={doc} role={role} open={editing} onOpenChange={setEditing} onSaved={refresh} />
    </>
  )
}

function EditDetails({
  doc,
  role,
  open,
  onOpenChange,
  onSaved,
}: {
  doc: Document
  role: Role
  open: boolean
  onOpenChange: (o: boolean) => void
  onSaved: () => void
}) {
  const { t } = useI18n()
  const api = useWsApi()
  const [name, setName] = useState(doc.name)
  const [kind, setKind] = useState(doc.kind)
  const [description, setDescription] = useState(doc.description)
  const [category, setCategory] = useState<Category>(doc.category)
  const [retention, setRetention] = useState(() => toRetentionForm(doc.evidence_retention))
  const [retentionErr, setRetentionErr] = useState<MessageKey | undefined>()
  const [err, setErr] = useState<unknown>(null)
  // The category decides whether the document may be accepted with clickwrap, so only a publisher sets it.
  const canCategorise = can(role, 'publisher')
  // How long evidence outlives an erasure is a legal choice of the workspace: admins only.
  const canRetain = can(role, 'admin')
  const save = async () => {
    const r = fromRetentionForm(retention)
    if ('error' in r && canRetain) {
      setRetentionErr(r.error)
      return
    }
    setRetentionErr(undefined)
    const retentionChange = canRetain && 'value' in r && !sameRetention(r.value, doc.evidence_retention) ? { evidence_retention: r.value } : {}
    try {
      await patch(api.path(`/documents/${doc.id}`), {
        key: doc.key,
        name,
        kind,
        description,
        ...(canCategorise ? { category } : {}),
        ...retentionChange,
      })
      onSaved()
      onOpenChange(false)
    } catch (e) {
      setErr(e)
    }
  }
  return (
    <Dialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('doc.editDetails')}
      footer={
        <>
          <Button onClick={() => onOpenChange(false)}>{t('common.cancel')}</Button>
          <Button variant="primary" onClick={save}>
            {t('common.save')}
          </Button>
        </>
      }
    >
      <div className="space-y-4">
        <ErrorNote reveal error={err} />
        <Field label={t('documents.name')}>{(id) => <Input id={id} value={name} onChange={(e) => setName(e.target.value)} />}</Field>
        <Field label={t('documents.key')} hint={t('doc.keyFixed')}>
          {(id) => <Input id={id} value={doc.key} disabled className="font-mono" />}
        </Field>
        <Field
          label={t('category.label')}
          hint={!canCategorise ? t('category.publisherOnly') : doc.category_confirmed_at ? t('category.hint') : t('category.confirmHint')}
        >
          {(id) => <CategorySelect id={id} value={category} onChange={setCategory} disabled={!canCategorise} />}
        </Field>
        <Field label={t('documents.kind')}>{(id) => <Input id={id} value={kind} onChange={(e) => setKind(e.target.value)} />}</Field>
        <Field label={t('documents.descriptionLabel')}>
          {(id) => <Textarea id={id} value={description} onChange={(e) => setDescription(e.target.value)} />}
        </Field>
        <RetentionFields value={retention} onChange={setRetention} disabled={!canRetain} error={retentionErr} />
      </div>
    </Dialog>
  )
}
