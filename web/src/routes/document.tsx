import { useEffect, useMemo, useState } from 'react'
import { Link, useNavigate, useParams, useSearch } from '@tanstack/react-router'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { diffWords } from 'diff'
import { Archive, ArrowLeft, CalendarClock, FilePen, GitCompareArrows, MoreHorizontal, Pencil, RotateCcw, Send, Trash2 } from 'lucide-react'
import { ApiError, del, get, patch, post, put } from '@/lib/api'
import { useWsApi } from '@/lib/ws'
import { can, useWorkspace } from '@/lib/session'
import type { Content, Document, DocumentDetail, Version } from '@/lib/types'
import { useI18n } from '@/i18n'
import { cn } from '@/lib/utils'
import { PageHeader } from '@/components/shell'
import { VersionBadge } from '@/components/status'
import { LegalEditor } from '@/components/editor'
import { CopyButton } from '@/components/copy'
import { Button } from '@/components/ui/button'
import { Dialog } from '@/components/ui/dialog'
import { Field, Input, NativeSelect, Textarea } from '@/components/ui/field'
import { Menu, MenuContent, MenuItem, MenuTrigger } from '@/components/ui/menu'
import { Badge, Empty, ErrorNote, Mono, Panel, PanelHeader, Segmented, Skeleton } from '@/components/ui/misc'

type Tab = 'read' | 'edit' | 'compare'
type VState = 'current' | 'draft' | 'scheduled' | 'superseded'

interface VersionData {
  version: Version
  contents: Content[]
}

function versionState(v: Version, currentId: string | null): VState {
  if (v.status === 'draft') return 'draft'
  if (v.id === currentId) return 'current'
  if (v.effective_at && new Date(v.effective_at) > new Date()) return 'scheduled'
  return 'superseded'
}

export function DocumentPage() {
  const { t } = useI18n()
  const { id } = useParams({ strict: false }) as { id: string }
  const search = useSearch({ strict: false }) as { v?: number; tab?: Tab }
  const navigate = useNavigate()
  const { base, role, ws } = useWorkspace()
  const api = useWsApi()
  const detail = useQuery({
    queryKey: ['document', api.slug, id],
    queryFn: () => get<DocumentDetail>(api.path(`/documents/${id}`)),
  })

  if (detail.isError) return <ErrorNote error={detail.error} />
  if (!detail.data) return <Skeleton className="h-96" />
  const d = detail.data
  const draft = d.versions.find((v) => v.status === 'draft') ?? null
  const current = d.versions.find((v) => v.id === d.current_version_id) ?? null
  const fallback = current ?? draft ?? d.versions[0]
  const selected = d.versions.find((v) => v.number === search.v) ?? fallback
  const tab: Tab = search.tab ?? (selected?.status === 'draft' ? 'edit' : 'read')
  const go = (v: number | undefined, next: Tab) => navigate({ to: `${base}/documents/${id}`, search: { v, tab: next }, replace: true })
  const langs = [ws.default_language, ...ws.languages.filter((l) => l !== ws.default_language)]

  return (
    <div className="space-y-6">
      <PageHeader
        back={
          <Link to="/w/$ws/documents" params={{ ws: ws.slug }} className="inline-flex items-center gap-1 text-[13px] text-muted hover:text-ink">
            <ArrowLeft className="size-3.5" />
            {t('nav.documents')}
          </Link>
        }
        title={
          <span className="flex flex-wrap items-center gap-2.5">
            {d.document.name}
            {d.document.archived_at && <Badge tone="amber">{t('common.archived')}</Badge>}
          </span>
        }
        description={
          <span className="flex flex-wrap items-center gap-2">
            <Mono>{d.document.key}</Mono>
            <span>
              ·{' '}
              {(() => {
                const cur = d.versions.find((v) => v.id === d.current_version_id)
                return cur ? t('doc.currentV', { v: cur.number }) : t('documents.notPublished')
              })()}
            </span>
            <span>· {t('doc.inGates', { n: d.gates.length })}</span>
          </span>
        }
        actions={<DocumentActions doc={d.document} role={role} hasDraft={!!draft} onDraft={(v) => go(v, 'edit')} />}
      />

      <div className="grid gap-6 lg:grid-cols-[17rem_minmax(0,1fr)]">
        <aside className="space-y-4">
          <Panel>
            <PanelHeader title={t('doc.versions')} />
            <ol className="divide-y divide-rule">
              {d.versions.map((v) => {
                const st = d.stats.find((s) => s.version_id === v.id)
                const state = versionState(v, d.current_version_id)
                return (
                  <li key={v.id}>
                    <button
                      onClick={() => go(v.number, v.status === 'draft' ? 'edit' : tab === 'edit' ? 'read' : tab)}
                      className={cn(
                        'flex w-full items-start gap-3 px-4 py-2.5 text-left hover:bg-wash/60',
                        selected?.id === v.id && 'bg-wash',
                      )}
                    >
                      <span className="w-8 pt-0.5 font-mono text-[13px] text-ink-2 tabular-nums">v{v.number}</span>
                      <span className="min-w-0 flex-1">
                        <span className="flex items-center gap-1.5">
                          <VersionBadge state={state} />
                        </span>
                        <span className="mt-1 block truncate text-[12.5px] text-muted">
                          {v.change_summary || (v.status === 'draft' ? t('doc.untitledDraft') : t('doc.noSummary'))}
                        </span>
                        {st && st.accepted > 0 && (
                          <span className="mt-1 block text-[12px] text-muted tabular-nums">
                            {t('doc.acceptedBy', { n: st.accepted, s: st.standing })}
                          </span>
                        )}
                      </span>
                    </button>
                  </li>
                )
              })}
            </ol>
          </Panel>
          <Panel>
            <PanelHeader title={t('doc.usedIn')} />
            {d.gates.length === 0 ? (
              <p className="px-4 py-3 text-[13px] text-muted">{t('doc.notInGates')}</p>
            ) : (
              <ul className="divide-y divide-rule">
                {d.gates.map((g) => (
                  <li key={g.id} className="flex items-center justify-between gap-2 px-4 py-2">
                    <Link to="/w/$ws/gates/$id" params={{ ws: ws.slug, id: g.id }} className="truncate text-[13.5px] hover:underline">
                      {g.name}
                    </Link>
                    <Badge tone={g.required ? 'ink' : 'neutral'}>{g.required ? t('gates.required') : t('gates.optional')}</Badge>
                  </li>
                ))}
              </ul>
            )}
          </Panel>
        </aside>

        <section className="min-w-0 space-y-4">
          {!selected ? (
            <Panel>
              <Empty title={t('doc.noVersions')} />
            </Panel>
          ) : (
            <>
              <Segmented
                value={tab}
                onChange={(next) => go(next === 'edit' ? draft?.number : selected.number, next)}
                options={[
                  { value: 'read', label: t('doc.read') },
                  ...(draft || can(role, 'editor') ? [{ value: 'edit' as Tab, label: t('doc.edit') }] : []),
                  ...(d.versions.length > 1 ? [{ value: 'compare' as Tab, label: t('doc.compare') }] : []),
                ]}
              />
              {tab === 'read' && <Reader key={selected.id} docId={id} version={selected} state={versionState(selected, d.current_version_id)} langs={langs} />}
              {tab === 'edit' &&
                (draft ? (
                  <DraftEditor key={draft.id} docId={id} draft={draft} langs={langs} canPublish={can(role, 'publisher')} readOnly={!can(role, 'editor')} onPublished={(n) => go(n, 'read')} />
                ) : (
                  <StartDraft docId={id} disabled={!!d.document.archived_at} onStarted={(n) => go(n, 'edit')} />
                ))}
              {tab === 'compare' && <Compare docId={id} versions={d.versions} langs={langs} initialTo={selected} />}
            </>
          )}
        </section>
      </div>
    </div>
  )
}

function DocumentActions({ doc, role, hasDraft, onDraft }: { doc: Document; role: string; hasDraft: boolean; onDraft: (n: number) => void }) {
  const { t } = useI18n()
  const api = useWsApi()
  const qc = useQueryClient()
  const [editing, setEditing] = useState(false)
  const r = role as 'viewer' | 'editor' | 'publisher' | 'admin'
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
  const startDraft = async () => {
    try {
      const v = await post<Version>(api.path(`/documents/${doc.id}/draft`))
      refresh()
      onDraft(v.number)
    } catch (e) {
      toast.error((e as Error).message)
    }
  }
  if (!can(r, 'editor')) return null
  return (
    <>
      {!hasDraft && !doc.archived_at && (
        <Button variant="primary" onClick={startDraft}>
          <FilePen />
          {t('doc.newVersion')}
        </Button>
      )}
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
          {can(r, 'publisher') &&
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
      <EditDetails doc={doc} open={editing} onOpenChange={setEditing} onSaved={refresh} />
    </>
  )
}

function EditDetails({ doc, open, onOpenChange, onSaved }: { doc: Document; open: boolean; onOpenChange: (o: boolean) => void; onSaved: () => void }) {
  const { t } = useI18n()
  const api = useWsApi()
  const [name, setName] = useState(doc.name)
  const [kind, setKind] = useState(doc.kind)
  const [description, setDescription] = useState(doc.description)
  const [err, setErr] = useState<unknown>(null)
  const save = async () => {
    try {
      await patch(api.path(`/documents/${doc.id}`), { key: doc.key, name, kind, description })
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
        <ErrorNote error={err} />
        <Field label={t('documents.name')}>{(id) => <Input id={id} value={name} onChange={(e) => setName(e.target.value)} />}</Field>
        <Field label={t('documents.key')} hint={t('doc.keyFixed')}>
          {(id) => <Input id={id} value={doc.key} disabled className="font-mono" />}
        </Field>
        <Field label={t('documents.kind')}>{(id) => <Input id={id} value={kind} onChange={(e) => setKind(e.target.value)} />}</Field>
        <Field label={t('documents.descriptionLabel')}>
          {(id) => <Textarea id={id} value={description} onChange={(e) => setDescription(e.target.value)} />}
        </Field>
      </div>
    </Dialog>
  )
}

function useVersion(docId: string, n: number | undefined) {
  const api = useWsApi()
  return useQuery({
    queryKey: ['version', api.slug, docId, n],
    queryFn: () => get<VersionData>(api.path(`/documents/${docId}/versions/${n}`)),
    enabled: n !== undefined,
  })
}

function LangTabs({ langs, value, onChange, has }: { langs: string[]; value: string; onChange: (l: string) => void; has?: (l: string) => boolean }) {
  if (langs.length < 2) return null
  return (
    <div className="flex gap-1" role="tablist">
      {langs.map((l) => (
        <button
          key={l}
          role="tab"
          aria-selected={value === l}
          onClick={() => onChange(l)}
          className={cn(
            'h-7 rounded-md px-2.5 font-mono text-[12.5px] uppercase',
            value === l ? 'bg-ink text-paper' : 'text-muted hover:bg-wash',
            has && !has(l) && value !== l && 'opacity-50',
          )}
        >
          {l}
        </button>
      ))}
    </div>
  )
}

function Reader({ docId, version, state, langs }: { docId: string; version: Version; state: VState; langs: string[] }) {
  const { t, dateTime } = useI18n()
  const q = useVersion(docId, version.number)
  const available = q.data?.contents.map((c) => c.language) ?? []
  const [lang, setLang] = useState(langs[0])
  const c = q.data?.contents.find((x) => x.language === lang) ?? q.data?.contents[0]

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <LangTabs langs={langs.filter((l) => available.includes(l))} value={c?.language ?? lang} onChange={setLang} />
        <p className="text-[12.5px] text-muted">
          {version.status === 'draft'
            ? t('doc.draftEdited', { when: dateTime(version.updated_at), who: version.updated_by || '—' })
            : t(state === 'scheduled' ? 'doc.takesEffect' : 'doc.effectiveSince', { when: dateTime(version.effective_at) })}
          {version.published_by && ` · ${t('doc.publishedBy', { who: version.published_by })}`}
        </p>
      </div>
      {q.isError ? (
        <ErrorNote error={q.error} />
      ) : !c ? (
        <Skeleton className="h-96" />
      ) : (
        <article className="rounded-lg border border-rule bg-sheet shadow-[0_1px_0_var(--rule)]">
          <div className="px-6 py-8 sm:px-12 sm:py-12">
            <h2 className="mb-6 font-serif text-[26px] leading-tight font-semibold">{c.title || t('doc.untitled')}</h2>
            {c.body_html ? (
              <div className="legal" dangerouslySetInnerHTML={{ __html: c.body_html }} />
            ) : (
              <p className="text-muted">{t('doc.emptyBody')}</p>
            )}
          </div>
          {c.sha256 && (
            <footer className="flex flex-wrap items-center gap-2 border-t border-rule px-6 py-3 text-[12px] text-muted sm:px-12">
              <span>{t('doc.fingerprint')}</span>
              <Mono className="truncate text-[11.5px] text-muted">{c.sha256}</Mono>
              <CopyButton value={c.sha256} />
            </footer>
          )}
        </article>
      )}
    </div>
  )
}

function StartDraft({ docId, onStarted, disabled }: { docId: string; onStarted: (n: number) => void; disabled: boolean }) {
  const { t } = useI18n()
  const api = useWsApi()
  const qc = useQueryClient()
  const [busy, setBusy] = useState(false)
  return (
    <Panel>
      <Empty
        icon={<FilePen />}
        title={t('doc.noDraft')}
        action={
          <Button
            variant="primary"
            loading={busy}
            disabled={disabled}
            onClick={async () => {
              setBusy(true)
              try {
                const v = await post<Version>(api.path(`/documents/${docId}/draft`))
                await qc.invalidateQueries({ queryKey: ['document', api.slug, docId] })
                onStarted(v.number)
              } catch (e) {
                toast.error((e as Error).message)
              } finally {
                setBusy(false)
              }
            }}
          >
            {t('doc.newVersion')}
          </Button>
        }
      >
        {t('doc.noDraftHint')}
      </Empty>
    </Panel>
  )
}

function DraftEditor({
  docId,
  draft,
  langs,
  canPublish,
  readOnly,
  onPublished,
}: {
  docId: string
  draft: Version
  langs: string[]
  canPublish: boolean
  readOnly: boolean
  onPublished: (n?: number) => void
}) {
  const { t, relative } = useI18n()
  const api = useWsApi()
  const qc = useQueryClient()
  const q = useVersion(docId, draft.number)
  const [contents, setContents] = useState<Record<string, Content>>({})
  const [summary, setSummary] = useState(draft.change_summary)
  const [revision, setRevision] = useState(draft.revision)
  const [lang, setLang] = useState(langs[0])
  const [dirty, setDirty] = useState(false)
  const [saving, setSaving] = useState(false)
  const [savedAt, setSavedAt] = useState<string | null>(null)
  const [conflict, setConflict] = useState(false)
  const [publishing, setPublishing] = useState(false)
  const [discarding, setDiscarding] = useState(false)

  useEffect(() => {
    if (!q.data) return
    const m: Record<string, Content> = {}
    for (const c of q.data.contents) m[c.language] = c
    setContents(m)
    setRevision(q.data.version.revision)
    setSummary(q.data.version.change_summary)
    setDirty(false)
  }, [q.data])

  // Warn before leaving with unsaved changes.
  useEffect(() => {
    if (!dirty) return
    const h = (e: BeforeUnloadEvent) => e.preventDefault()
    window.addEventListener('beforeunload', h)
    return () => window.removeEventListener('beforeunload', h)
  }, [dirty])

  const cur = contents[lang] ?? { language: lang, title: '', body_html: '' }
  const update = (patchC: Partial<Content>) => {
    setContents((m) => ({ ...m, [lang]: { ...cur, ...patchC } }))
    setDirty(true)
  }

  const save = async (): Promise<number | null> => {
    setSaving(true)
    try {
      const body = {
        revision,
        change_summary: summary,
        contents: Object.values(contents).filter((c) => c.title.trim() !== '' || c.body_html.trim() !== ''),
      }
      const res = await put<VersionData>(api.path(`/documents/${docId}/draft`), body)
      setRevision(res.version.revision)
      const m: Record<string, Content> = {}
      for (const c of res.contents) m[c.language] = c
      setContents(m)
      setDirty(false)
      setSavedAt(new Date().toISOString())
      qc.setQueryData(['version', api.slug, docId, draft.number], res)
      qc.invalidateQueries({ queryKey: ['document', api.slug, docId] })
      return res.version.revision
    } catch (e) {
      if (e instanceof ApiError && e.status === 409 && e.code === 'stale_revision') setConflict(true)
      else toast.error((e as Error).message)
      return null
    } finally {
      setSaving(false)
    }
  }

  // Keyboard: Cmd/Ctrl+S saves.
  useEffect(() => {
    const h = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key === 's') {
        e.preventDefault()
        if (dirty && !saving && !readOnly) void save()
      }
    }
    window.addEventListener('keydown', h)
    return () => window.removeEventListener('keydown', h)
  })

  if (q.isError) return <ErrorNote error={q.error} />
  if (!q.data) return <Skeleton className="h-96" />

  return (
    <div className="space-y-4">
      {conflict && (
        <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-amber/30 bg-amber-wash px-4 py-3 text-[13.5px] text-amber">
          <span>{t('doc.conflict')}</span>
          <Button
            size="sm"
            onClick={() => {
              setConflict(false)
              void q.refetch()
            }}
          >
            {t('doc.reload')}
          </Button>
        </div>
      )}
      <Panel>
        <div className="flex flex-wrap items-end gap-3 px-4 py-3">
          <Field label={t('doc.changeSummary')} className="min-w-64 flex-1">
            {(id) => (
              <Input
                id={id}
                value={summary}
                disabled={readOnly}
                placeholder={t('doc.changeSummaryPlaceholder')}
                onChange={(e) => {
                  setSummary(e.target.value)
                  setDirty(true)
                }}
              />
            )}
          </Field>
          <div className="flex items-center gap-2">
            <span className="text-[12.5px] text-muted">
              {saving ? t('doc.saving') : dirty ? t('doc.unsaved') : savedAt ? t('doc.savedAgo', { when: relative(savedAt) }) : ''}
            </span>
            {!readOnly && (
              <>
                <Button variant="ghost" onClick={() => setDiscarding(true)}>
                  <Trash2 />
                  {t('doc.discard')}
                </Button>
                <Button onClick={() => save()} disabled={!dirty} loading={saving}>
                  {t('common.save')}
                </Button>
              </>
            )}
            {canPublish && (
              <Button
                variant="seal"
                onClick={async () => {
                  if (dirty && (await save()) === null) return
                  setPublishing(true)
                }}
              >
                <Send />
                {t('doc.publish')}
              </Button>
            )}
          </div>
        </div>
      </Panel>

      <div className="flex flex-wrap items-center justify-between gap-3">
        <LangTabs langs={langs} value={lang} onChange={setLang} has={(l) => !!contents[l]?.body_html} />
        <p className="text-[12.5px] text-muted">{lang === langs[0] ? t('doc.defaultLanguage') : t('doc.optionalLanguage')}</p>
      </div>
      <Input
        aria-label={t('doc.title')}
        className="h-11 font-serif text-[20px] font-semibold"
        placeholder={t('doc.titlePlaceholder')}
        value={cur.title}
        disabled={readOnly}
        onChange={(e) => update({ title: e.target.value })}
      />
      <LegalEditor key={lang} value={cur.body_html} readOnly={readOnly} onChange={(html) => update({ body_html: html })} />

      <PublishDialog
        open={publishing}
        onOpenChange={setPublishing}
        docId={docId}
        draft={draft}
        revision={revision}
        missing={langs.filter((l) => !contents[l]?.body_html)}
        onPublished={onPublished}
      />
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
                  await del(api.path(`/documents/${docId}/draft`))
                  setDirty(false)
                  setDiscarding(false)
                  await qc.invalidateQueries({ queryKey: ['document', api.slug, docId] })
                  onPublished(undefined)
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
    </div>
  )
}

function PublishDialog({
  open,
  onOpenChange,
  docId,
  draft,
  revision,
  missing,
  onPublished,
}: {
  open: boolean
  onOpenChange: (o: boolean) => void
  docId: string
  draft: Version
  revision: number
  missing: string[]
  onPublished: (n: number) => void
}) {
  const { t } = useI18n()
  const api = useWsApi()
  const qc = useQueryClient()
  const [when, setWhen] = useState<'now' | 'later'>('now')
  const [at, setAt] = useState('')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<unknown>(null)
  const publish = async () => {
    setBusy(true)
    setErr(null)
    try {
      const effective_at = when === 'later' && at ? new Date(at).toISOString() : null
      await post(api.path(`/documents/${docId}/draft/publish`), { revision, effective_at })
      await qc.invalidateQueries({ queryKey: ['document', api.slug, docId] })
      await qc.invalidateQueries({ queryKey: ['documents', api.slug] })
      toast.success(t('doc.published', { v: draft.number }))
      onOpenChange(false)
      onPublished(draft.number)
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
      title={t('doc.publishTitle', { v: draft.number })}
      description={t('doc.publishHint')}
      footer={
        <>
          <Button onClick={() => onOpenChange(false)}>{t('common.cancel')}</Button>
          <Button variant="seal" onClick={publish} loading={busy} disabled={when === 'later' && !at}>
            {when === 'now' ? t('doc.publishNow') : t('doc.schedule')}
          </Button>
        </>
      }
    >
      <div className="space-y-4 text-[13.5px]">
        <ErrorNote error={err} />
        <Segmented
          value={when}
          onChange={setWhen}
          options={[
            { value: 'now', label: t('doc.effectiveNow') },
            { value: 'later', label: t('doc.effectiveLater') },
          ]}
        />
        {when === 'later' && (
          <Field label={t('doc.effectiveAt')} hint={t('doc.effectiveAtHint')}>
            {(id) => <Input id={id} type="datetime-local" value={at} onChange={(e) => setAt(e.target.value)} />}
          </Field>
        )}
        <ul className="space-y-2 rounded-md border border-rule bg-wash/50 px-4 py-3 text-ink-2">
          <li className="flex gap-2">
            <CalendarClock className="mt-0.5 size-4 shrink-0 text-muted" />
            {t('doc.publishConsequence')}
          </li>
          <li className="flex gap-2">
            <GitCompareArrows className="mt-0.5 size-4 shrink-0 text-muted" />
            {t('doc.publishFrozen')}
          </li>
        </ul>
        {missing.length > 0 && <p className="text-amber">{t('doc.missingLanguages', { langs: missing.join(', ').toUpperCase() })}</p>}
      </div>
    </Dialog>
  )
}

/** Plain text of legal HTML, keeping block boundaries as line breaks. */
function textOf(html: string) {
  const doc = new DOMParser().parseFromString(html, 'text/html')
  doc.querySelectorAll('p, h1, h2, h3, h4, li, tr').forEach((el) => el.append('\n'))
  return (doc.body.textContent ?? '').replace(/\n{3,}/g, '\n\n').trim()
}

function Compare({ docId, versions, langs, initialTo }: { docId: string; versions: Version[]; langs: string[]; initialTo: Version }) {
  const { t } = useI18n()
  const sorted = [...versions].sort((a, b) => a.number - b.number)
  const toIdx = sorted.findIndex((v) => v.id === initialTo.id)
  const [toN, setToN] = useState(initialTo.number)
  const [fromN, setFromN] = useState(sorted[Math.max(0, toIdx - 1)]?.number ?? initialTo.number)
  const [lang, setLang] = useState(langs[0])
  const a = useVersion(docId, fromN)
  const b = useVersion(docId, toN)
  const parts = useMemo(() => {
    if (!a.data || !b.data) return null
    const pick = (d: VersionData) => d.contents.find((c) => c.language === lang) ?? { title: '', body_html: '' }
    const ca = pick(a.data)
    const cb = pick(b.data)
    return diffWords(`${ca.title}\n\n${textOf(ca.body_html)}`, `${cb.title}\n\n${textOf(cb.body_html)}`)
  }, [a.data, b.data, lang])
  const changes = parts?.filter((p) => p.added || p.removed).length ?? 0

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-3">
        <NativeSelect aria-label={t('doc.from')} className="w-auto" value={fromN} onChange={(e) => setFromN(Number(e.target.value))}>
          {sorted.map((v) => (
            <option key={v.id} value={v.number}>
              v{v.number}
              {v.status === 'draft' ? ` (${t('version.draft')})` : ''}
            </option>
          ))}
        </NativeSelect>
        <span className="text-muted">→</span>
        <NativeSelect aria-label={t('doc.to')} className="w-auto" value={toN} onChange={(e) => setToN(Number(e.target.value))}>
          {sorted.map((v) => (
            <option key={v.id} value={v.number}>
              v{v.number}
              {v.status === 'draft' ? ` (${t('version.draft')})` : ''}
            </option>
          ))}
        </NativeSelect>
        <LangTabs langs={langs} value={lang} onChange={setLang} />
        {parts && <span className="text-[12.5px] text-muted">{changes === 0 ? t('doc.identical') : t('doc.changes', { n: changes })}</span>}
      </div>
      {!parts ? (
        <Skeleton className="h-96" />
      ) : (
        <article className="legal rounded-lg border border-rule bg-sheet px-6 py-8 whitespace-pre-wrap sm:px-12">
          {parts.map((p, i) =>
            p.added ? <ins key={i}>{p.value}</ins> : p.removed ? <del key={i}>{p.value}</del> : <span key={i}>{p.value}</span>,
          )}
        </article>
      )}
    </div>
  )
}
