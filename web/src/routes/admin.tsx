import { useState, type FormEvent } from 'react'
import { Link, Navigate, useNavigate } from '@tanstack/react-router'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { Archive, KeyRound, MoreHorizontal, Plus, RotateCcw, ShieldCheck, ShieldOff, UserX, UserCheck } from 'lucide-react'
import { get, patch, post } from '@/lib/api'
import { useMe } from '@/lib/session'
import type { User, Workspace } from '@/lib/types'
import { useI18n } from '@/i18n'
import { PageHeader } from '@/components/shell'
import { Table, TableSkeleton, Td, Th, Tr } from '@/components/table'
import { SecretBox } from '@/components/copy'
import { TokensPanel } from '@/components/tokens'
import { Button } from '@/components/ui/button'
import { Dialog } from '@/components/ui/dialog'
import { Field, Input } from '@/components/ui/field'
import { LanguagePicker } from '@/components/ui/language-picker'
import { languageName } from '@/lib/languages'
import { Menu, MenuContent, MenuItem, MenuTrigger } from '@/components/ui/menu'
import { Badge, ErrorNote, Mono, Panel, PanelHeader } from '@/components/ui/misc'
import { Switch } from '@/components/ui/switch'

export function AdminPage() {
  const { t } = useI18n()
  const me = useMe().data!
  const [link, setLink] = useState<{ email: string; url: string } | null>(null)
  if (!me.user.is_superadmin) return <Navigate to="/" />
  return (
    <div className="space-y-6">
      <PageHeader title={t('admin.title')} description={t('admin.description')} />
      <Workspaces />
      <Users onLink={(email, url) => url && setLink({ email, url })} />
      <TokensPanel kind="instance" />
      <Dialog
        open={!!link}
        onOpenChange={(o) => !o && setLink(null)}
        title={t('team.linkTitle', { email: link?.email ?? '' })}
        footer={
          <Button variant="primary" onClick={() => setLink(null)}>
            {t('common.done')}
          </Button>
        }
      >
        {link && <SecretBox value={link.url} note={t('team.linkNote')} />}
      </Dialog>
    </div>
  )
}

function Workspaces() {
  const { t } = useI18n()
  const qc = useQueryClient()
  const me = useMe().data!
  const providers = me.translation_providers ?? []
  const [creating, setCreating] = useState(false)
  const [toggling, setToggling] = useState<string | null>(null)
  const q = useQuery({ queryKey: ['admin-workspaces'], queryFn: () => get<{ workspaces: Workspace[] }>('/api/v1/workspaces') })
  const setTranslation = async (w: Workspace, on: boolean) => {
    setToggling(w.id)
    try {
      await patch(`/api/v1/workspaces/${w.slug}`, { ai_translation: on })
      await qc.invalidateQueries({ queryKey: ['admin-workspaces'] })
      qc.invalidateQueries({ queryKey: ['me'] })
      toast.success(t(on ? 'admin.aiTranslationTurnedOn' : 'admin.aiTranslationTurnedOff', { name: w.name }))
    } catch (e) {
      toast.error((e as Error).message)
    } finally {
      setToggling(null)
    }
  }
  const archive = async (w: Workspace, archived: boolean) => {
    try {
      await post(`/api/v1/workspaces/${w.slug}/archive`, { archived })
      qc.invalidateQueries({ queryKey: ['admin-workspaces'] })
      qc.invalidateQueries({ queryKey: ['me'] })
    } catch (e) {
      toast.error((e as Error).message)
    }
  }
  return (
    <Panel>
      <PanelHeader
        title={t('admin.workspaces')}
        description={t('admin.workspacesHint')}
        actions={
          <Button size="sm" variant="primary" onClick={() => setCreating(true)}>
            <Plus />
            {t('admin.newWorkspace')}
          </Button>
        }
      />
      {q.isError && (
        <div className="p-4">
          <ErrorNote error={q.error} />
        </div>
      )}
      {q.isError && !q.data ? null : !q.data ? (
        <TableSkeleton
          rows={2}
          columns={[
            { label: t('settings.name'), cell: 'title', bar: 'w-32', sub: 'w-20' },
            { label: t('settings.languages'), bar: 'w-28' },
            { label: t('admin.aiTranslation'), bar: 'w-10' },
            { label: t('admin.created'), bar: 'w-20' },
            { cell: 'actions', className: 'text-right', shape: 'control', bar: 'w-24' },
          ]}
        />
      ) : (
        <WorkspaceTable workspaces={q.data.workspaces} toggling={toggling} onTranslate={(w, on) => void setTranslation(w, on)} onArchive={archive} />
      )}
      <div id="ai-translation-hint" className="space-y-1 border-t border-rule px-4 py-3 text-[12.5px] text-muted">
        <p>{t('admin.aiTranslationHint')}</p>
        {providers.length === 0 ? (
          <p className="text-amber">{t('admin.aiTranslationNoProvider')}</p>
        ) : (
          <p>{t('admin.aiTranslationProviders', { providers: providers.map((p) => (p === 'deepl' ? 'DeepL' : 'ChatGPT (OpenAI)')).join(', ') })}</p>
        )}
      </div>
      <CreateWorkspace open={creating} onOpenChange={setCreating} />
    </Panel>
  )
}

export function WorkspaceTable({
  workspaces,
  toggling,
  onTranslate,
  onArchive,
}: {
  workspaces: Workspace[]
  toggling: string | null
  onTranslate: (w: Workspace, on: boolean) => void
  onArchive: (w: Workspace, archived: boolean) => void
}) {
  const { t, date, locale } = useI18n()
  return (
    <Table>
      <thead>
        <tr role="row">
          <Th>{t('settings.name')}</Th>
          <Th>{t('settings.languages')}</Th>
          <Th>{t('admin.aiTranslation')}</Th>
          <Th>{t('admin.created')}</Th>
          <Th />
        </tr>
      </thead>
      <tbody>
        {workspaces.map((w) => (
          <Tr key={w.id} className={w.archived_at ? 'opacity-55' : undefined}>
            <Td cell="title">
              {w.archived_at ? (
                <span className="font-medium">{w.name}</span>
              ) : (
                <Link to="/w/$ws" params={{ ws: w.slug }} className="touch:inline-block tap font-medium hover:underline">
                  {w.name}
                </Link>
              )}
              <div>
                <Mono className="text-muted">{w.slug}</Mono>
              </div>
            </Td>
            <Td label={t('settings.languages')}>
              {[w.default_language, ...w.languages.filter((l) => l !== w.default_language)].map((l) => languageName(l, locale)).join(', ')}
            </Td>
            <Td label={t('admin.aiTranslation')}>
              <Switch
                checked={w.ai_translation}
                disabled={toggling === w.id || !!w.archived_at}
                onCheckedChange={(on) => onTranslate(w, on)}
                aria-label={t('admin.aiTranslationFor', { name: w.name })}
                aria-describedby="ai-translation-hint"
              />
            </Td>
            <Td label={t('admin.created')} className="whitespace-nowrap text-muted">
              {date(w.created_at)}
            </Td>
            <Td cell="actions" className="text-right">
              {w.archived_at ? (
                <Button size="sm" variant="ghost" onClick={() => onArchive(w, false)}>
                  <RotateCcw />
                  {t('doc.restore')}
                </Button>
              ) : (
                <Button size="sm" variant="ghost" onClick={() => onArchive(w, true)}>
                  <Archive />
                  {t('doc.archive')}
                </Button>
              )}
            </Td>
          </Tr>
        ))}
      </tbody>
    </Table>
  )
}

function CreateWorkspace({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const [name, setName] = useState('')
  const [slug, setSlug] = useState('')
  const [lang, setLang] = useState('tr')
  const [err, setErr] = useState<unknown>(null)
  const submit = async (e: FormEvent) => {
    e.preventDefault()
    try {
      const w = await post<Workspace>('/api/v1/workspaces', { name, slug, default_language: lang, languages: [lang] })
      await qc.invalidateQueries({ queryKey: ['me'] })
      await qc.invalidateQueries({ queryKey: ['admin-workspaces'] })
      onOpenChange(false)
      navigate({ to: `/w/${w.slug}` })
    } catch (e) {
      setErr(e)
    }
  }
  return (
    <Dialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('admin.newWorkspace')}
      description={t('admin.newWorkspaceHint')}
      footer={
        <>
          <Button onClick={() => onOpenChange(false)}>{t('common.cancel')}</Button>
          <Button variant="primary" type="submit" form="new-ws">
            {t('admin.createWorkspace')}
          </Button>
        </>
      }
    >
      <form id="new-ws" onSubmit={submit} className="space-y-4">
        <ErrorNote reveal error={err} />
        <Field label={t('settings.name')}>{(id) => <Input id={id} required autoFocus value={name} placeholder={t('admin.workspaceNamePlaceholder')} onChange={(e) => setName(e.target.value)} />}</Field>
        <Field label={t('admin.slug')} hint={t('admin.slugHint')}>
          {(id) => <Input id={id} required className="font-mono" pattern="[a-z0-9]([a-z0-9\-]{0,38}[a-z0-9])?" value={slug} onChange={(e) => setSlug(e.target.value)} />}
        </Field>
        <Field label={t('settings.defaultLanguage')} hint={t('admin.languageHint')}>
          {(id) => <LanguagePicker id={id} className="max-w-64" value={lang} onChange={setLang} />}
        </Field>
      </form>
    </Dialog>
  )
}

function Users({ onLink }: { onLink: (email: string, url: string) => void }) {
  const { t } = useI18n()
  const me = useMe().data!
  const qc = useQueryClient()
  const [creating, setCreating] = useState(false)
  const q = useQuery({ queryKey: ['admin-users'], queryFn: () => get<{ users: User[] }>('/api/v1/users') })
  const update = async (u: User, body: Record<string, boolean>) => {
    try {
      const r = await patch<{ password_link?: string }>(`/api/v1/users/${u.id}`, body)
      qc.invalidateQueries({ queryKey: ['admin-users'] })
      if (r.password_link) onLink(u.email, r.password_link)
    } catch (e) {
      toast.error((e as Error).message)
    }
  }
  const resetLink = async (u: User) => {
    try {
      const r = await post<{ password_link: string }>(`/api/v1/users/${u.id}/password-link`)
      onLink(u.email, r.password_link)
    } catch (e) {
      toast.error((e as Error).message)
    }
  }
  return (
    <Panel>
      <PanelHeader
        title={t('admin.users')}
        actions={
          <Button size="sm" variant="primary" onClick={() => setCreating(true)}>
            <Plus />
            {t('admin.newUser')}
          </Button>
        }
      />
      {q.isError && (
        <div className="p-4">
          <ErrorNote error={q.error} />
        </div>
      )}
      {q.isError && !q.data ? null : !q.data ? (
        <TableSkeleton
          rows={3}
          columns={[
            { label: t('team.member'), cell: 'title', bar: 'w-32', sub: 'w-44' },
            { label: t('admin.access'), shape: 'badge' },
            { label: t('team.lastSignIn'), bar: 'w-20' },
            { label: t('admin.created'), bar: 'w-20' },
            { cell: 'actions', shape: 'control', bar: 'w-8' },
          ]}
        />
      ) : (
        <PeopleTable users={q.data.users} meId={me.user.id} localAuth={me.local_auth} onUpdate={update} onReset={resetLink} />
      )}
      <CreateUser open={creating} onOpenChange={setCreating} onCreated={onLink} />
    </Panel>
  )
}

export function PeopleTable({
  users,
  meId,
  localAuth,
  onUpdate,
  onReset,
}: {
  users: User[]
  meId: string
  localAuth: boolean
  onUpdate: (u: User, body: Record<string, boolean>) => void
  onReset: (u: User) => void
}) {
  const { t, date, relative } = useI18n()
  const actions = (u: User) =>
    u.id !== meId && (
      <Menu>
        <MenuTrigger asChild>
          <Button size="icon" variant="ghost" aria-label={t('common.more')}>
            <MoreHorizontal />
          </Button>
        </MenuTrigger>
        <MenuContent>
          {u.is_superadmin ? (
            <MenuItem onSelect={() => onUpdate(u, { is_superadmin: false })}>
              <ShieldOff />
              {t('admin.revokeSuperadmin')}
            </MenuItem>
          ) : (
            <MenuItem onSelect={() => onUpdate(u, { is_superadmin: true })}>
              <ShieldCheck />
              {t('admin.makeSuperadmin')}
            </MenuItem>
          )}
          {localAuth && !u.sso && (
            <MenuItem onSelect={() => onReset(u)}>
              <KeyRound />
              {t('admin.passwordLink')}
            </MenuItem>
          )}
          {u.disabled_at ? (
            <MenuItem onSelect={() => onUpdate(u, { disabled: false })}>
              <UserCheck />
              {t('admin.enable')}
            </MenuItem>
          ) : (
            <MenuItem danger onSelect={() => onUpdate(u, { disabled: true })}>
              <UserX />
              {t('admin.disable')}
            </MenuItem>
          )}
        </MenuContent>
      </Menu>
    )
  return (
    <Table>
      <thead>
        <tr role="row">
          <Th>{t('team.member')}</Th>
          <Th>{t('admin.access')}</Th>
          <Th>{t('team.lastSignIn')}</Th>
          <Th>{t('admin.created')}</Th>
          <Th />
        </tr>
      </thead>
      <tbody>
        {users.map((u) => (
          <Tr key={u.id} className={u.disabled_at ? 'opacity-55' : undefined}>
            <Td cell="title">
              <span className="font-medium">{u.name || u.email}</span>
              {u.name && <div className="text-[12.5px] break-all text-muted">{u.email}</div>}
            </Td>
            <Td label={t('admin.access')}>
              <span className="flex flex-wrap gap-1.5">
                {u.is_superadmin && <Badge tone="ink">{t('account.superadmin')}</Badge>}
                {u.sso && <Badge>{t('account.sso')}</Badge>}
                {u.disabled_at && <Badge tone="rose">{t('team.disabled')}</Badge>}
                {!u.last_login_at && !u.has_password && !u.sso && <Badge tone="amber">{t('team.pending')}</Badge>}
              </span>
            </Td>
            <Td label={t('team.lastSignIn')} className="whitespace-nowrap text-muted">
              {u.last_login_at ? relative(u.last_login_at) : t('dev.never')}
            </Td>
            <Td label={t('admin.created')} className="whitespace-nowrap text-muted">
              {date(u.created_at)}
            </Td>
            <Td cell="actions" className="text-right">
              {actions(u)}
            </Td>
          </Tr>
        ))}
      </tbody>
    </Table>
  )
}

function CreateUser({ open, onOpenChange, onCreated }: { open: boolean; onOpenChange: (o: boolean) => void; onCreated: (email: string, url: string) => void }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const [email, setEmail] = useState('')
  const [name, setName] = useState('')
  const [superadmin, setSuperadmin] = useState(false)
  const [err, setErr] = useState<unknown>(null)
  const submit = async (e: FormEvent) => {
    e.preventDefault()
    try {
      const r = await post<{ password_link: string }>('/api/v1/users', { email, name, is_superadmin: superadmin })
      qc.invalidateQueries({ queryKey: ['admin-users'] })
      onOpenChange(false)
      onCreated(email, r.password_link)
      setEmail('')
      setName('')
      setSuperadmin(false)
    } catch (e) {
      setErr(e)
    }
  }
  return (
    <Dialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('admin.newUser')}
      description={t('admin.newUserHint')}
      footer={
        <>
          <Button onClick={() => onOpenChange(false)}>{t('common.cancel')}</Button>
          <Button variant="primary" type="submit" form="new-user">
            {t('admin.createUser')}
          </Button>
        </>
      }
    >
      <form id="new-user" onSubmit={submit} className="space-y-4">
        <ErrorNote reveal error={err} />
        <Field label={t('auth.email')}>{(id) => <Input id={id} type="email" required autoFocus value={email} onChange={(e) => setEmail(e.target.value)} />}</Field>
        <Field label={t('account.name')}>{(id) => <Input id={id} value={name} onChange={(e) => setName(e.target.value)} />}</Field>
        <label className="flex items-center gap-2 text-[13.5px] touch:min-h-10">
          <input type="checkbox" className="size-4 accent-[var(--ink)]" checked={superadmin} onChange={(e) => setSuperadmin(e.target.checked)} />
          {t('admin.superadminCheckbox')}
        </label>
      </form>
    </Dialog>
  )
}
