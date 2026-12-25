import { useEffect, useState, type FormEvent } from 'react'
import { Link, useNavigate, useParams } from '@tanstack/react-router'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { AlertTriangle, ArrowDown, ArrowLeft, ArrowUp, Plus, ShieldCheck, Trash2, X } from 'lucide-react'
import { del, get, post, put } from '@/lib/api'
import { useWsApi } from '@/lib/ws'
import { can, useWorkspace } from '@/lib/session'
import type { DocumentSummary, Gate, GateResult } from '@/lib/types'
import { useI18n } from '@/i18n'
import { PageHeader } from '@/components/shell'
import { DocStatusBadge } from '@/components/status'
import { Table, TableSkeleton, Td, Th, Tr } from '@/components/table'
import { Button } from '@/components/ui/button'
import { Dialog } from '@/components/ui/dialog'
import { Field, Input, Textarea } from '@/components/ui/field'
import { Select } from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { LanguageLabel } from '@/components/ui/language-picker'
import { Badge, Bar, Empty, ErrorNote, Mono, Panel, PanelHeader } from '@/components/ui/misc'

function useGateList() {
  const api = useWsApi()
  return useQuery({ queryKey: ['gates', api.slug], queryFn: () => get<{ gates: Gate[] }>(api.path('/gates')) })
}

function useDocumentList() {
  const api = useWsApi()
  return useQuery({ queryKey: ['documents', api.slug, 'active'], queryFn: () => get<{ documents: DocumentSummary[] }>(api.path('/documents')) })
}

export function GatesPage() {
  const { t } = useI18n()
  const { role, base } = useWorkspace()
  const navigate = useNavigate()
  const q = useGateList()
  const docs = useDocumentList()
  const [creating, setCreating] = useState(false)
  const unpublished = new Set(docs.data?.documents.filter((d) => !d.current).map((d) => d.id))

  return (
    <div className="space-y-6">
      <PageHeader
        title={t('nav.gates')}
        description={t('gates.description')}
        actions={
          can(role, 'publisher') && (
            <Button variant="primary" onClick={() => setCreating(true)}>
              <Plus />
              {t('gates.new')}
            </Button>
          )
        }
      />
      <Panel>
        {q.isError && (
          <div className="p-4">
            <ErrorNote error={q.error} />
          </div>
        )}
        {q.isError && !q.data ? null : !q.data ? (
          <TableSkeleton
            rows={3}
            columns={[
              { label: t('gates.name'), cell: 'title', bar: 'w-32', sub: 'w-16' },
              { label: t('gates.state'), cell: 'status', shape: 'badge' },
              { label: t('gates.documents'), bar: 'w-56', shape: 'badge' },
            ]}
          />
        ) : q.data.gates.length === 0 ? (
          <Empty
            icon={<ShieldCheck />}
            title={t('gates.empty')}
            action={
              can(role, 'publisher') && (
                <Button variant="primary" size="sm" onClick={() => setCreating(true)}>
                  <Plus />
                  {t('gates.new')}
                </Button>
              )
            }
          >
            {can(role, 'publisher') ? t('gates.emptyHint') : t('gates.emptyHintViewer')}
          </Empty>
        ) : (
          <Table>
            <thead>
              <tr role="row">
                <Th>{t('gates.name')}</Th>
                <Th>{t('gates.state')}</Th>
                <Th>{t('gates.documents')}</Th>
              </tr>
            </thead>
            <tbody>
              {q.data.gates.map((g) => {
                // The server refuses to check a gate with no documents, so it stops everyone too.
                const broken = g.documents.length === 0 || g.documents.some((d) => d.required && unpublished.has(d.document_id))
                return (
                  <Tr key={g.id} onClick={() => navigate({ to: `${base}/gates/${g.id}` })}>
                    <Td cell="title">
                      <span className="font-medium">{g.name}</span>
                      <div className="mt-0.5">
                        <Mono className="text-muted">{g.key}</Mono>
                      </div>
                    </Td>
                    <Td cell="status">
                      {broken ? <Badge tone="rose">{t('gates.misconfigured')}</Badge> : <Badge tone="seal">{t('gates.ready')}</Badge>}
                    </Td>
                    <Td label={t('gates.documents')} className="min-w-44 wrap-anywhere">
                      <span className="flex flex-wrap gap-1.5">
                        {g.documents.map((d) => (
                          <Badge key={d.document_id} tone={d.required ? 'ink' : 'neutral'} className="h-auto min-h-5 whitespace-normal">
                            {d.name}
                          </Badge>
                        ))}
                        {g.documents.length === 0 && <span className="text-muted">—</span>}
                      </span>
                    </Td>
                  </Tr>
                )
              })}
            </tbody>
          </Table>
        )}
      </Panel>
      <CreateGateDialog open={creating} onOpenChange={setCreating} />
    </div>
  )
}

function CreateGateDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const { t } = useI18n()
  const { base } = useWorkspace()
  const api = useWsApi()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const [name, setName] = useState('')
  const [key, setKey] = useState('')
  const [err, setErr] = useState<unknown>(null)
  const submit = async (e: FormEvent) => {
    e.preventDefault()
    try {
      const g = await post<Gate>(api.path('/gates'), { name, key, description: '', documents: [] })
      await qc.invalidateQueries({ queryKey: ['gates', api.slug] })
      onOpenChange(false)
      navigate({ to: `${base}/gates/${g.id}` })
    } catch (e) {
      setErr(e)
    }
  }
  return (
    <Dialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('gates.new')}
      description={t('gates.newHint')}
      footer={
        <>
          <Button onClick={() => onOpenChange(false)}>{t('common.cancel')}</Button>
          <Button variant="primary" type="submit" form="new-gate">
            {t('gates.create')}
          </Button>
        </>
      }
    >
      <form id="new-gate" onSubmit={submit} className="space-y-4">
        <ErrorNote reveal error={err} />
        <Field label={t('gates.name')}>
          {(id) => <Input id={id} required autoFocus value={name} placeholder={t('gates.namePlaceholder')} onChange={(e) => setName(e.target.value)} />}
        </Field>
        <Field label={t('gates.key')} hint={t('gates.keyHint')}>
          {(id) => (
            <Input
              id={id}
              required
              className="font-mono"
              placeholder="signup"
              pattern="[a-z0-9]([a-z0-9_\-]{0,62}[a-z0-9])?"
              value={key}
              onChange={(e) => setKey(e.target.value)}
            />
          )}
        </Field>
      </form>
    </Dialog>
  )
}

interface Row {
  document_id: string
  required: boolean
}

export function GatePage() {
  const { t } = useI18n()
  const { id } = useParams({ strict: false }) as { id: string }
  const { role, base, ws } = useWorkspace()
  const api = useWsApi()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const q = useQuery({ queryKey: ['gate', api.slug, id], queryFn: () => get<Gate>(api.path(`/gates/${id}`)) })
  const docs = useDocumentList()
  const editable = can(role, 'publisher')
  const [name, setName] = useState('')
  const [description, setDescription] = useState('')
  const [rows, setRows] = useState<Row[]>([])
  const [scroll, setScroll] = useState(false)
  const [dirty, setDirty] = useState(false)
  const [err, setErr] = useState<unknown>(null)
  const [deleting, setDeleting] = useState(false)

  useEffect(() => {
    if (!q.data) return
    setName(q.data.name)
    setDescription(q.data.description)
    setRows(q.data.documents.map((d) => ({ document_id: d.document_id, required: d.required })))
    setScroll(q.data.require_scroll_to_end)
    setDirty(false)
  }, [q.data])

  if (q.isError) return <ErrorNote error={q.error} />
  if (!q.data) return <GateSkeleton editable={editable} />
  const g = q.data
  const byId = new Map(docs.data?.documents.map((d) => [d.id, d]))
  const available = docs.data?.documents.filter((d) => !rows.some((r) => r.document_id === d.id)) ?? []
  const change = (next: Row[]) => {
    setRows(next)
    setDirty(true)
  }
  const move = (i: number, by: number) => {
    const next = [...rows]
    const [r] = next.splice(i, 1)
    next.splice(i + by, 0, r)
    change(next)
  }
  const save = async () => {
    setErr(null)
    try {
      await put(api.path(`/gates/${id}`), { key: g.key, name, description, documents: rows, require_scroll_to_end: scroll })
      await qc.invalidateQueries({ queryKey: ['gate', api.slug, id] })
      await qc.invalidateQueries({ queryKey: ['gates', api.slug] })
      toast.success(t('gates.saved'))
    } catch (e) {
      setErr(e)
    }
  }

  return (
    <div className="space-y-6">
      <PageHeader
        back={
          <Link to="/w/$ws/gates" params={{ ws: ws.slug }} className="tap inline-flex items-center gap-1 text-[13px] text-muted hover:text-ink">
            <ArrowLeft className="size-3.5" />
            {t('nav.gates')}
          </Link>
        }
        title={g.name}
        description={<Mono>{g.key}</Mono>}
        actions={
          editable && (
            <>
              <Button variant="ghost" onClick={() => setDeleting(true)}>
                <Trash2 />
                {t('common.delete')}
              </Button>
              <Button variant="primary" disabled={!dirty} onClick={save}>
                {t('common.save')}
              </Button>
            </>
          )
        }
      />
      <ErrorNote reveal error={err} />
      <div className="grid grid-cols-1 gap-6 xl:grid-cols-[minmax(0,1fr)_24rem]">
        <div className="space-y-6">
          <Panel>
            <PanelHeader title={t('gates.documents')} description={t('gates.documentsHint')} />
            {rows.length === 0 ? (
              <p className="flex items-start justify-center gap-2 px-4 py-6 text-center text-[13px] text-rose">
                <AlertTriangle className="mt-0.5 size-4 shrink-0" />
                {t('gates.noDocuments')}
              </p>
            ) : (
              <ol className="divide-y divide-rule">
                {rows.map((r, i) => {
                  const d = byId.get(r.document_id)
                  return (
                    <li key={r.document_id} className="flex flex-wrap items-center gap-3 px-4 py-2.5">
                      <span className="w-5 text-right font-mono text-[12.5px] text-muted">{i + 1}</span>
                      {/* On a phone the controls go under the name. */}
                      <span className="min-w-0 flex-1 max-sm:basis-[calc(100%-2rem)]">
                        <span className="font-medium">{d?.name ?? r.document_id}</span>
                        {d && !d.current && (
                          <Badge tone="rose" className="ml-2">
                            {t('documents.notPublished')}
                          </Badge>
                        )}
                        {d?.current && <span className="ml-2 text-[12.5px] text-muted">v{d.current.number}</span>}
                      </span>
                      <label className="flex items-center gap-2 text-[13px] max-sm:ml-8 touch:min-h-10">
                        <input
                          type="checkbox"
                          className="size-4 accent-[var(--ink)]"
                          checked={r.required}
                          disabled={!editable}
                          onChange={(e) => change(rows.map((x, j) => (j === i ? { ...x, required: e.target.checked } : x)))}
                        />
                        {t('gates.required')}
                      </label>
                      {editable && (
                        <span className="flex max-sm:ml-auto">
                          <Button size="icon" variant="ghost" aria-label={t('gates.up')} disabled={i === 0} onClick={() => move(i, -1)}>
                            <ArrowUp />
                          </Button>
                          <Button size="icon" variant="ghost" aria-label={t('gates.down')} disabled={i === rows.length - 1} onClick={() => move(i, 1)}>
                            <ArrowDown />
                          </Button>
                          <Button size="icon" variant="ghost" aria-label={t('common.remove')} onClick={() => change(rows.filter((_, j) => j !== i))}>
                            <X />
                          </Button>
                        </span>
                      )}
                    </li>
                  )
                })}
              </ol>
            )}
            {editable && available.length > 0 && (
              <div className="border-t border-rule px-4 py-3">
                <Select
                  aria-label={t('gates.addDocument')}
                  className="max-w-sm"
                  value=""
                  placeholder={t('gates.addDocument')}
                  onChange={(v) => v && change([...rows, { document_id: v, required: true }])}
                  options={available.map((d) => ({ value: d.id, label: d.name }))}
                />
              </div>
            )}
          </Panel>
          <Panel>
            <PanelHeader title={t('gates.details')} />
            <div className="space-y-4 p-4">
              <Field label={t('gates.name')}>
                {(fid) => <Input id={fid} value={name} disabled={!editable} onChange={(e) => (setName(e.target.value), setDirty(true))} />}
              </Field>
              <Field label={t('gates.descriptionLabel')} hint={t('gates.descriptionHint')}>
                {(fid) => (
                  <Textarea id={fid} value={description} disabled={!editable} onChange={(e) => (setDescription(e.target.value), setDirty(true))} />
                )}
              </Field>
            </div>
          </Panel>
          <Panel>
            <PanelHeader title={t('gates.reading')} />
            <div className="flex items-start gap-3 p-4">
              <Switch
                id="gate-scroll"
                className="mt-0.5"
                checked={scroll}
                disabled={!editable}
                aria-describedby="gate-scroll-hint"
                onCheckedChange={(v) => (setScroll(v), setDirty(true))}
              />
              <div className="min-w-0">
                <label htmlFor="gate-scroll" className="block text-[13.5px] font-medium">
                  {t('gates.scrollToEnd')}
                </label>
                <p id="gate-scroll-hint" className="mt-0.5 text-[13px] text-muted">
                  {t('gates.scrollToEndHint')}
                </p>
              </div>
            </div>
          </Panel>
        </div>
        <GatePreview gate={g} />
      </div>

      <Dialog
        open={deleting}
        onOpenChange={setDeleting}
        title={t('gates.deleteTitle', { name: g.name })}
        description={t('gates.deleteHint')}
        footer={
          <>
            <Button onClick={() => setDeleting(false)}>{t('common.cancel')}</Button>
            <Button
              variant="danger"
              onClick={async () => {
                try {
                  await del(api.path(`/gates/${id}`))
                  await qc.invalidateQueries({ queryKey: ['gates', api.slug] })
                  navigate({ to: `${base}/gates` })
                } catch (e) {
                  toast.error((e as Error).message)
                }
              }}
            >
              {t('common.delete')}
            </Button>
          </>
        }
      />
    </div>
  )
}

/** The gate page's frame while it loads. */
function GateSkeleton({ editable }: { editable: boolean }) {
  const { t } = useI18n()
  const { ws } = useWorkspace()
  return (
    <div className="space-y-6" aria-busy="true">
      <PageHeader
        back={
          <Link to="/w/$ws/gates" params={{ ws: ws.slug }} className="tap inline-flex items-center gap-1 text-[13px] text-muted hover:text-ink">
            <ArrowLeft className="size-3.5" />
            {t('nav.gates')}
          </Link>
        }
        title={<Bar className="w-40" />}
        description={<Bar className="w-16" />}
        actions={
          editable && (
            <>
              <Button variant="ghost" disabled>
                <Trash2 />
                {t('common.delete')}
              </Button>
              <Button variant="primary" disabled>
                {t('common.save')}
              </Button>
            </>
          )
        }
      />
      <div className="grid grid-cols-1 gap-6 xl:grid-cols-[minmax(0,1fr)_24rem]">
        <div className="space-y-6">
          <Panel>
            <PanelHeader title={t('gates.documents')} description={t('gates.documentsHint')} />
            <ol className="divide-y divide-rule">
              {[0, 1, 2].map((i) => (
                <li key={i} className="flex items-center gap-3 px-4 py-2.5">
                  <span className="w-5" />
                  <span className="min-w-0 flex-1">
                    <Bar className="w-44" />
                  </span>
                  <Bar className={editable ? 'h-8 w-48 rounded-md' : 'w-20'} />
                </li>
              ))}
            </ol>
          </Panel>
          <Panel>
            <PanelHeader title={t('gates.details')} />
            <div className="space-y-4 p-4">
              <Field label={t('gates.name')}>{(fid) => <Input id={fid} disabled />}</Field>
              <Field label={t('gates.descriptionLabel')} hint={t('gates.descriptionHint')}>
                {(fid) => <Textarea id={fid} disabled />}
              </Field>
            </div>
          </Panel>
        </div>
        <Panel className="self-start">
          <PanelHeader title={t('gates.preview')} description={t('gates.previewHint')} />
          <div className="space-y-3 p-4">
            <Input disabled aria-label={t('gates.previewCustomer')} placeholder={t('gates.previewCustomer')} />
            <Button disabled className="w-full justify-center">
              {t('gates.runPreview')}
            </Button>
            <p className="text-[12px] text-muted">{t('gates.previewEmpty')}</p>
          </div>
        </Panel>
      </div>
    </div>
  )
}

/** Asks the server what this gate would decide for a customer, without recording anything. */
function GatePreview({ gate }: { gate: Gate }) {
  const { t } = useI18n()
  const { ws } = useWorkspace()
  const api = useWsApi()
  const [customer, setCustomer] = useState('')
  const [lang, setLang] = useState(ws.default_language)
  const [res, setRes] = useState<GateResult | null>(null)
  const [err, setErr] = useState<unknown>(null)
  const [busy, setBusy] = useState(false)
  const run = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setErr(null)
    try {
      setRes(await post<GateResult>(api.path(`/gates/${gate.id}/preview`), { customer, mode: api.mode, language: lang }))
    } catch (e) {
      setErr(e)
      setRes(null)
    } finally {
      setBusy(false)
    }
  }
  const langs = [ws.default_language, ...ws.languages.filter((l) => l !== ws.default_language)]
  return (
    <Panel className="self-start">
      <PanelHeader title={t('gates.preview')} description={t('gates.previewHint')} />
      <form onSubmit={run} className="space-y-3 p-4">
        <div className="flex flex-wrap gap-2">
          <Input
            aria-label={t('gates.previewCustomer')}
            placeholder={t('gates.previewCustomer')}
            className="flex-1 font-mono max-sm:basis-full"
            value={customer}
            onChange={(e) => setCustomer(e.target.value)}
          />
          {langs.length > 1 && (
            <Select
              aria-label={t('settings.language')}
              className="w-36 max-sm:grow"
              align="end"
              value={lang}
              onChange={setLang}
              options={langs.map((l) => ({ value: l, label: <LanguageLabel code={l} /> }))}
            />
          )}
        </div>
        <Button type="submit" loading={busy} className="w-full justify-center">
          {t('gates.runPreview')}
        </Button>
        <p className="text-[12px] text-muted">{t('gates.previewEmpty')}</p>
      </form>
      <ErrorNote reveal error={err} />
      {res && (
        <div className="border-t border-rule">
          <div className={`px-4 py-3 text-[15px] font-semibold ${res.decision === 'allow' ? 'text-seal' : 'text-amber'}`}>
            {res.decision === 'allow' ? t('gates.allow') : t('gates.consentRequired')}
          </div>
          <ul className="divide-y divide-rule border-t border-rule">
            {res.documents.map((d) => (
              <li key={d.document} className="flex items-center justify-between gap-2 px-4 py-2 text-[13px]">
                <span className="min-w-0 truncate">
                  {d.name} <span className="text-muted">v{d.version}</span>
                  {!d.required && <span className="ml-1 text-muted">({t('gates.optional')})</span>}
                </span>
                <DocStatusBadge status={d.status} />
              </li>
            ))}
          </ul>
        </div>
      )}
    </Panel>
  )
}
