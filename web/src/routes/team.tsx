import { useRef, useState, type FormEvent } from 'react'
import { useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { Link2, MoreHorizontal, Plus, UserMinus } from 'lucide-react'
import { del, get, patch, post } from '@/lib/api'
import { useWsApi } from '@/lib/ws'
import { can, useMe, useWorkspace } from '@/lib/session'
import type { ApiKey, AuditEntry, Member, Role } from '@/lib/types'
import { revokeToken, type MgmtToken } from '@/lib/tokens'
import { useI18n } from '@/i18n'
import { en, type MessageKey } from '@/i18n/en'
import { PageHeader } from '@/components/shell'
import { Table, TableSkeleton, Td, Th, Tr } from '@/components/table'
import { SecretBox } from '@/components/copy'
import { ScopeBadges } from '@/components/tokens'
import { Button } from '@/components/ui/button'
import { Dialog } from '@/components/ui/dialog'
import { Field, Input } from '@/components/ui/field'
import { Select } from '@/components/ui/select'
import { Menu, MenuContent, MenuItem, MenuTrigger } from '@/components/ui/menu'
import { Badge, Bar, ErrorNote, Mono, Panel, PanelHeader } from '@/components/ui/misc'

const roles: Role[] = ['viewer', 'editor', 'publisher', 'admin']

interface MembersResp {
  members: Member[]
  role: Role
  local_auth: boolean
  oidc: boolean
}

interface CreatedAccount {
  id: string
  email: string
  name: string
  created_at: string
  last_login_at: string | null
  still_member: boolean
}

export function TeamPage() {
  const { t, relative } = useI18n()
  const { role } = useWorkspace()
  const me = useMe().data!
  const api = useWsApi()
  const qc = useQueryClient()
  const isAdmin = can(role, 'admin')
  const [adding, setAdding] = useState(false)
  const [link, setLink] = useState<{ email: string; url: string } | null>(null)
  const [removing, setRemoving] = useState<Member | null>(null)
  const q = useQuery({ queryKey: ['members', api.slug], queryFn: () => get<MembersResp>(api.path('/members')) })
  const refresh = () => qc.invalidateQueries({ queryKey: ['members', api.slug] })

  const changeRole = async (m: Member, r: Role) => {
    try {
      await patch(api.path(`/members/${m.user.id}`), { role: r })
      toast.success(t('team.roleChanged', { email: m.user.email, role: t(`role.${r}`) }))
      refresh()
    } catch (e) {
      toast.error((e as Error).message)
    }
  }
  const reissue = async (m: Member) => {
    try {
      const r = await post<{ password_link: string }>(api.path(`/members/${m.user.id}/password-link`))
      setLink({ email: m.user.email, url: r.password_link })
    } catch (e) {
      toast.error((e as Error).message)
    }
  }

  return (
    <div className="space-y-6">
      <PageHeader
        title={t('nav.team')}
        description={t('team.description')}
        actions={
          isAdmin && (
            <Button variant="primary" onClick={() => setAdding(true)}>
              <Plus />
              {t('team.add')}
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
              { label: t('team.member'), cell: 'title', bar: 'w-32', sub: 'w-44' },
              { label: t('team.role'), shape: isAdmin ? 'control' : 'badge' },
              { label: t('team.lastSignIn'), bar: 'w-20' },
              { cell: 'actions', bar: 'none' },
            ]}
          />
        ) : (
          <Table>
            <thead>
              <tr role="row">
                <Th>{t('team.member')}</Th>
                <Th>{t('team.role')}</Th>
                <Th>{t('team.lastSignIn')}</Th>
                <Th />
              </tr>
            </thead>
            <tbody>
              {q.data.members.map((m) => {
                const self = m.user.id === me.user.id
                const pending = !m.user.last_login_at && !m.user.has_password && !m.user.sso
                return (
                  <Tr key={m.user.id}>
                    <Td cell="title">
                      <span className="font-medium">{m.user.name || m.user.email}</span>
                      {self && <span className="ml-1.5 text-[12.5px] text-muted">({t('team.you')})</span>}
                      <div className="flex flex-wrap items-center gap-1.5 text-[12.5px] text-muted">
                        {m.user.name && <span className="min-w-0">{m.user.email}</span>}
                        {m.user.sso && <Badge>{t('account.sso')}</Badge>}
                        {pending && <Badge tone="amber">{t('team.pending')}</Badge>}
                        {m.user.disabled_at && <Badge tone="rose">{t('team.disabled')}</Badge>}
                      </div>
                    </Td>
                    <Td label={t('team.role')}>
                      {isAdmin && !self ? (
                        <Select
                          aria-label={t('team.role')}
                          size="sm"
                          className="w-auto min-w-32"
                          value={m.role}
                          onChange={(r) => changeRole(m, r)}
                          options={roles.map((r) => ({ value: r, label: t(`role.${r}`), hint: t(`role.${r}.hint`) }))}
                        />
                      ) : (
                        <Badge tone={m.role === 'admin' ? 'ink' : 'neutral'}>{t(`role.${m.role}`)}</Badge>
                      )}
                    </Td>
                    <Td label={t('team.lastSignIn')} className="text-muted">
                      {m.user.last_login_at ? relative(m.user.last_login_at) : t('team.neverSignedIn')}
                    </Td>
                    <Td cell="actions" className="text-right">
                      {isAdmin && !self && (
                        <Menu>
                          <MenuTrigger asChild>
                            <Button size="icon" variant="ghost" aria-label={t('common.more')}>
                              <MoreHorizontal />
                            </Button>
                          </MenuTrigger>
                          <MenuContent>
                            {pending && q.data.local_auth && (
                              <MenuItem onSelect={() => reissue(m)}>
                                <Link2 />
                                {t('team.newLink')}
                              </MenuItem>
                            )}
                            <MenuItem danger onSelect={() => setRemoving(m)}>
                              <UserMinus />
                              {t('team.remove')}
                            </MenuItem>
                          </MenuContent>
                        </Menu>
                      )}
                    </Td>
                  </Tr>
                )
              })}
            </tbody>
          </Table>
        )}
      </Panel>
      <RoleGuide />
      {isAdmin && <AuditLog />}

      <AddMember
        open={adding}
        onOpenChange={setAdding}
        localAuth={q.data?.local_auth ?? false}
        onAdded={(email, url) => {
          refresh()
          if (url) setLink({ email, url })
        }}
      />
      <Dialog open={!!link} onOpenChange={(o) => !o && setLink(null)} title={t('team.linkTitle', { email: link?.email ?? '' })} footer={<Button variant="primary" onClick={() => setLink(null)}>{t('common.done')}</Button>}>
        {link && <SecretBox value={link.url} note={t('team.linkNote')} />}
      </Dialog>
      {removing && <RemoveMember member={removing} onClose={() => setRemoving(null)} onRemoved={refresh} />}
    </div>
  )
}

function RemoveMember({ member, onClose, onRemoved }: { member: Member; onClose: () => void; onRemoved: () => void }) {
  const { t, tn, date, relative } = useI18n()
  const api = useWsApi()
  const qc = useQueryClient()
  const created = useQuery({
    queryKey: ['created-by', api.slug, member.user.id],
    queryFn: () =>
      get<{ accounts: CreatedAccount[]; keys: ApiKey[]; tokens?: MgmtToken[] }>(api.path(`/members/${member.user.id}/created`)),
    // Not only for admins: someone demoted since may still have created keys and tokens.
  })
  const accounts = created.data?.accounts.filter((a) => a.still_member) ?? []
  const keys = created.data?.keys ?? []
  const tokens = created.data?.tokens ?? []
  const cancel = useRef<HTMLButtonElement>(null)
  const hasBody = keys.length > 0 || tokens.length > 0 || accounts.length > 0
  return (
    <Dialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={t('team.removeTitle', { email: member.user.email })}
      description={t('team.removeHint')}
      initialFocus={cancel}
      footer={
        <>
          <Button ref={cancel} onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button
            variant="danger"
            onClick={async () => {
              try {
                await del(api.path(`/members/${member.user.id}`))
                onRemoved()
                onClose()
              } catch (e) {
                toast.error((e as Error).message)
              }
            }}
          >
            {t('team.remove')}
          </Button>
        </>
      }
    >
      {hasBody && (
        <div className="space-y-4">
          {keys.length > 0 && (
            <div className="space-y-2 text-[13.5px]">
              <p className="text-amber">{tn('team.keysReview', keys.length)}</p>
              <ul className="divide-y divide-rule rounded-md border border-rule">
                {keys.map((k) => (
                  <li key={k.id} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2">
                    <span className="min-w-0">
                      {k.name} <Mono className="text-muted">{k.prefix}…</Mono> <span className="text-[12.5px] text-muted">{t(`mode.${k.mode}` as MessageKey)}</span>
                    </span>
                    <Button
                      size="sm"
                      variant="dangerOutline"
                      onClick={async () => {
                        try {
                          await del(api.path(`/keys/${k.id}`))
                          toast.success(t('dev.revoked'))
                          created.refetch()
                        } catch (e) {
                          toast.error((e as Error).message)
                        }
                      }}
                    >
                      {t('dev.revoke')}
                    </Button>
                  </li>
                ))}
              </ul>
            </div>
          )}
          {tokens.length > 0 && (
            <div className="space-y-2 text-[13.5px]">
              <p className="text-amber">{tn('tokens.memberReview', tokens.length)}</p>
              <ul className="divide-y divide-rule rounded-md border border-rule">
                {tokens.map((tok) => (
                  <li key={tok.id} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2">
                    <div className="min-w-0 space-y-1">
                      <div>
                        <span className="font-medium">{tok.name}</span> <Mono className="text-muted">{tok.prefix}…</Mono>
                      </div>
                      <ScopeBadges scopes={tok.scopes} />
                      <div className="text-[12.5px] text-muted">
                        {tok.last_used_at ? t('tokens.lastUsedAgo', { when: relative(tok.last_used_at) }) : t('tokens.neverUsed')}
                      </div>
                    </div>
                    <Button
                      size="sm"
                      variant="dangerOutline"
                      onClick={async () => {
                        try {
                          await revokeToken('workspace', tok.id, api.slug)
                          toast.success(t('tokens.revokedToast'))
                          created.refetch()
                          qc.invalidateQueries({ queryKey: ['tokens', api.slug] })
                        } catch (e) {
                          toast.error((e as Error).message)
                        }
                      }}
                    >
                      {t('dev.revoke')}
                    </Button>
                  </li>
                ))}
              </ul>
            </div>
          )}
          {accounts.length > 0 && (
            <div className="space-y-2 text-[13.5px]">
              <p className="text-amber">{tn('team.createdReview', accounts.length)}</p>
              <ul className="divide-y divide-rule rounded-md border border-rule">
                {accounts.map((a) => (
                  <li key={a.id} className="flex flex-wrap justify-between gap-2 px-3 py-2">
                    <Mono className="min-w-0">{a.email}</Mono>
                    <span className="text-[12.5px] text-muted">
                      {t('team.createdOn', { when: date(a.created_at) })} · {a.last_login_at ? t('team.lastSignInAgo', { when: relative(a.last_login_at) }) : t('team.neverSignedIn')}
                    </span>
                  </li>
                ))}
              </ul>
            </div>
          )}
        </div>
      )}
    </Dialog>
  )
}

function AddMember({ open, onOpenChange, localAuth, onAdded }: { open: boolean; onOpenChange: (o: boolean) => void; localAuth: boolean; onAdded: (email: string, link: string) => void }) {
  const { t } = useI18n()
  const api = useWsApi()
  const [email, setEmail] = useState('')
  const [name, setName] = useState('')
  const [role, setRole] = useState<Role>('editor')
  const [err, setErr] = useState<unknown>(null)
  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setErr(null)
    try {
      const r = await post<{ password_link: string }>(api.path('/members'), { email, name, role })
      onOpenChange(false)
      onAdded(email, r.password_link)
      setEmail('')
      setName('')
    } catch (e) {
      setErr(e)
    }
  }
  return (
    <Dialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('team.add')}
      description={localAuth ? t('team.addHint') : t('team.addHintSso')}
      footer={
        <>
          <Button onClick={() => onOpenChange(false)}>{t('common.cancel')}</Button>
          <Button variant="primary" type="submit" form="add-member">
            {t('team.addSubmit')}
          </Button>
        </>
      }
    >
      <form id="add-member" onSubmit={submit} className="space-y-4">
        <ErrorNote reveal error={err} />
        <Field label={t('auth.email')}>{(id) => <Input id={id} type="email" required autoFocus value={email} onChange={(e) => setEmail(e.target.value)} />}</Field>
        <Field label={t('account.name')}>{(id) => <Input id={id} value={name} onChange={(e) => setName(e.target.value)} />}</Field>
        <Field label={t('team.role')} hint={t(`role.${role}.hint`)}>
          {(id) => (
            <Select id={id} value={role} onChange={setRole} options={roles.map((r) => ({ value: r, label: t(`role.${r}`) }))} />
          )}
        </Field>
      </form>
    </Dialog>
  )
}

function RoleGuide() {
  const { t } = useI18n()
  return (
    <Panel>
      <PanelHeader title={t('team.roles')} />
      <dl className="grid grid-cols-1 gap-px bg-rule sm:grid-cols-2 lg:grid-cols-4">
        {roles.map((r) => (
          <div key={r} className="bg-sheet px-4 py-3">
            <dt className="text-[13.5px] font-medium">{t(`role.${r}`)}</dt>
            <dd className="mt-1 text-[12.5px] text-muted">{t(`role.${r}.hint`)}</dd>
          </div>
        ))}
      </dl>
    </Panel>
  )
}

function AuditLog() {
  const { t, dateTime } = useI18n()
  const api = useWsApi()
  const q = useInfiniteQuery({
    queryKey: ['audit', api.slug],
    initialPageParam: 0,
    queryFn: ({ pageParam }) => get<{ entries: AuditEntry[] }>(api.path('/audit' + (pageParam ? `?before=${pageParam}` : ''))),
    getNextPageParam: (last) => (last.entries.length === 50 ? last.entries[last.entries.length - 1].id : undefined),
  })
  const rows = q.data?.pages.flatMap((p) => p.entries) ?? []
  return (
    <Panel>
      <PanelHeader title={t('team.audit')} description={t('team.auditHint')} />
      {q.isError && !q.data ? (
        <div className="p-4">
          <ErrorNote error={q.error} />
        </div>
      ) : !q.data ? (
        <ol className="divide-y divide-rule" aria-busy="true">
          {[0, 1, 2, 3, 4].map((i) => (
            <li key={i} className="flex flex-wrap items-baseline gap-x-3 gap-y-0.5 px-4 py-2 text-[13px]">
              <span className="w-36 shrink-0 text-[12.5px]">
                <Bar className="w-28" />
              </span>
              <Bar className="w-32" />
              <Bar className="w-40" />
            </li>
          ))}
        </ol>
      ) : rows.length === 0 ? (
        <p className="px-4 py-3 text-[13px] text-muted">{t('team.auditEmpty')}</p>
      ) : (
        <>
          <ol className="divide-y divide-rule">
            {rows.map((a) => (
              <li key={a.id} className="flex flex-wrap items-baseline gap-x-3 gap-y-0.5 px-4 py-2 text-[13px] *:min-w-0">
                <span className="w-36 shrink-0 text-[12.5px] text-muted">{dateTime(a.created_at)}</span>
                <span className="text-ink-2">{auditActor(a, t)}</span>
                {a.via && <ViaLabel via={a.via} />}
                {`audit.${a.action}` in en ? <span>{t(`audit.${a.action}` as MessageKey)}</span> : <Mono>{a.action}</Mono>}
                {a.target && <span className="min-w-0 truncate text-muted">{a.target}</span>}
                {a.action === 'version.published' && a.details.backdated === true && typeof a.details.effective_at === 'string' && (
                  <Badge tone="amber">
                    {t('doc.backdated')} · {t('audit.backdated', { when: dateTime(a.details.effective_at) })}
                  </Badge>
                )}
              </li>
            ))}
          </ol>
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
  )
}

/** Who made an audited change: the person's email, "token: name (prefix)", or the system. */
export function auditActor(a: Pick<AuditEntry, 'actor' | 'user_email'>, t: (k: MessageKey, v?: Record<string, string>) => string) {
  if (a.actor?.type === 'token') return t('audit.actorToken', { name: a.actor.token_name ?? '', prefix: (a.actor.token_prefix ?? '') + '…' })
  const email = a.actor?.email || a.user_email
  return email || t('team.system')
}

const knownVia = ['panel', 'token', 'cli', 'api', 'system']

/** Through what an audited change came, as a small label. */
export function ViaLabel({ via }: { via: string }) {
  const { t } = useI18n()
  return (
    <Badge className="font-normal">
      <span className="sr-only">{t('audit.via')} </span>
      {knownVia.includes(via) ? t(`audit.via.${via}` as MessageKey) : via}
    </Badge>
  )
}
