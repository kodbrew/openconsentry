import { useReducer, useRef, useState, type FormEvent } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { Plus, RefreshCw, SquareTerminal, TriangleAlert } from 'lucide-react'
import { get, post } from '@/lib/api'
import type { Role, User } from '@/lib/types'
import {
  allowedScopes,
  createStep,
  expiresAt,
  maxOverlap,
  overlapChoices,
  overlapEnd,
  overlapValue,
  presetOf,
  presetScopes,
  presetsFor,
  revokeToken,
  rotatedName,
  rotateToken,
  sortScopes,
  tokensPath,
  tokenStatus,
  type ExpiryChoice,
  type MgmtToken,
  type OverlapChoice,
  type OverlapUnit,
  type Rotated,
  type Scope,
  type TokenKind,
} from '@/lib/tokens'
import { useI18n } from '@/i18n'
import type { MessageKey } from '@/i18n/en'
import { Table, TableSkeleton, Td, Th, Tr } from '@/components/table'
import { SecretBox } from '@/components/copy'
import { Button } from '@/components/ui/button'
import { Dialog } from '@/components/ui/dialog'
import { Field, Input } from '@/components/ui/field'
import { Badge, Empty, ErrorNote, Mono, Panel, PanelHeader, Segmented } from '@/components/ui/misc'
import { cn } from '@/lib/utils'

const statusTone = { active: 'seal', rotating: 'amber', expired: 'amber', revoked: 'neutral' } as const

/** Scopes that reach customer data or other workspaces; shown in amber. */
const sensitive = (s: Scope) => s === 'keys:write' || s === 'workspaces:write'

/** A token's scopes as badges, the sensitive ones in amber. */
export function ScopeBadges({ scopes, className }: { scopes: Scope[]; className?: string }) {
  return (
    <span className={cn('flex flex-wrap gap-1', className)}>
      {scopes.map((s) => (
        <Badge key={s} tone={sensitive(s) ? 'amber' : 'neutral'} className="font-mono font-normal">
          {s}
        </Badge>
      ))}
    </span>
  )
}

/**
 * The management tokens of a workspace, or the instance tokens: the list,
 * creating one (its secret shown once), rotating and revoking.
 */
export function TokensPanel({ kind, slug, role }: { kind: TokenKind; slug?: string; role?: Role }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const path = tokensPath(kind, slug)
  const queryKey = kind === 'instance' ? ['instance-tokens'] : ['tokens', slug]
  const [creating, setCreating] = useState(false)
  const [revoking, setRevoking] = useState<MgmtToken | null>(null)
  const [rotating, setRotating] = useState<MgmtToken | null>(null)
  const cancelRevoke = useRef<HTMLButtonElement>(null)
  const q = useQuery({ queryKey, queryFn: () => get<{ tokens: MgmtToken[] }>(path) })
  // Instance tokens keep working when their creator loses instance
  // administration; the people list tells which creators did.
  const users = useQuery({
    queryKey: ['admin-users'],
    queryFn: () => get<{ users: User[] }>('/api/v1/users'),
    enabled: kind === 'instance',
  })
  const notAdmin = kind === 'instance' && users.data ? formerAdmins(users.data.users) : undefined
  const tokens = q.data?.tokens ?? []
  const newButton = (
    <Button size="sm" variant="primary" onClick={() => setCreating(true)}>
      <Plus />
      {t('tokens.new')}
    </Button>
  )
  return (
    <Panel>
      <PanelHeader
        title={t(kind === 'instance' ? 'tokens.instanceTitle' : 'tokens.title')}
        description={t(kind === 'instance' ? 'tokens.instanceHint' : 'tokens.hint')}
        actions={q.data && tokens.length === 0 ? undefined : newButton}
      />
      {q.isError ? (
        <div className="p-4">
          <ErrorNote error={q.error} />
        </div>
      ) : !q.data ? (
        <TableSkeleton
          rows={2}
          columns={[
            { label: t('tokens.name'), bar: 'w-28', sub: 'w-24' },
            { label: t('tokens.scopes'), shape: 'badge', bar: 'w-24' },
            { label: t('tokens.createdBy'), bar: 'w-28', sub: 'w-20' },
            { label: t('dev.lastUsed'), bar: 'w-20' },
            { label: t('tokens.expires'), bar: 'w-20' },
            { label: t('tokens.status'), shape: 'badge', bar: 'w-14' },
            { className: 'text-right', shape: 'control', bar: 'w-20' },
          ]}
        />
      ) : tokens.length === 0 ? (
        <Empty icon={<SquareTerminal />} title={t('tokens.none')} action={newButton}>
          {t(kind === 'instance' ? 'tokens.noneInstanceHint' : 'tokens.noneHint')}
        </Empty>
      ) : (
        <TokenTable tokens={tokens} notAdmin={notAdmin} onRevoke={setRevoking} onRotate={setRotating} />
      )}
      {kind === 'instance' && (
        <p className="flex flex-wrap items-baseline gap-x-2 gap-y-1 border-t border-rule px-4 py-3 text-[12.5px] text-muted">
          <span>{t('tokens.cliHint')}</span>
          <Mono>openconsentry token create --instance</Mono>
          <span aria-hidden>·</span>
          <Mono>openconsentry token rotate ID</Mono>
        </p>
      )}
      {rotating && (
        <RotateToken
          kind={kind}
          slug={slug}
          token={rotating}
          onClose={() => setRotating(null)}
          onRotated={() => qc.invalidateQueries({ queryKey })}
        />
      )}
      {creating && (
        <CreateToken
          kind={kind}
          path={path}
          role={role}
          onClose={() => setCreating(false)}
          onCreated={() => qc.invalidateQueries({ queryKey })}
        />
      )}
      <Dialog
        open={!!revoking}
        onOpenChange={(o) => !o && setRevoking(null)}
        title={t('tokens.revokeTitle', { name: revoking?.name ?? '' })}
        description={t('tokens.revokeHint')}
        initialFocus={cancelRevoke}
        footer={
          <>
            <Button ref={cancelRevoke} onClick={() => setRevoking(null)}>
              {t('common.cancel')}
            </Button>
            <Button
              variant="danger"
              onClick={async () => {
                try {
                  await revokeToken(kind, revoking!.id, slug)
                  setRevoking(null)
                  toast.success(t('tokens.revokedToast'))
                  qc.invalidateQueries({ queryKey })
                } catch (e) {
                  toast.error((e as Error).message)
                }
              }}
            >
              {t('dev.revoke')}
            </Button>
          </>
        }
      />
    </Panel>
  )
}

/** Ids of people who are no longer (or never were) instance administrators, or whose account is disabled. */
export function formerAdmins(users: User[]): (id: string) => boolean {
  const ok = new Set(users.filter((u) => u.is_superadmin && !u.disabled_at).map((u) => u.id))
  return (id) => !ok.has(id)
}

/** Who created a token: the person's email, "CLI", or a note that the account is gone. */
export function creatorLabel(tok: Pick<MgmtToken, 'created_via' | 'created_by_email' | 'created_by_user'>, t: (k: MessageKey) => string) {
  if (tok.created_via === 'cli') return t('tokens.cli')
  if (tok.created_by_email) return tok.created_by_email
  if (tok.created_via === 'token') return t('tokens.byToken')
  return t('tokens.unknownCreator')
}

/**
 * The token list. It never holds a secret: the server keeps only hashes.
 * A table from the md breakpoint up; below it, one card per token.
 */
export function TokenTable({
  tokens,
  notAdmin,
  onRevoke,
  onRotate,
  now = Date.now(),
}: {
  tokens: MgmtToken[]
  /** For instance tokens: whether a creator is no longer an instance administrator. */
  notAdmin?: (id: string) => boolean
  onRevoke: (tok: MgmtToken) => void
  /** Offered on active tokens; a rotated token cannot be rotated again. */
  onRotate?: (tok: MgmtToken) => void
  now?: number
}) {
  const { t, date, dateTime, relative } = useI18n()
  const rows = tokens.map((tok) => {
    const status = tokenStatus(tok, now)
    const stale = status === 'active' && tok.created_via !== 'cli' && !!tok.created_by_user && !!notAdmin?.(tok.created_by_user)
    return {
      tok,
      status,
      name: (
        <>
          <span className="font-medium">{tok.name}</span>
          <div>
            <Mono className="text-muted">{tok.prefix}…</Mono>
          </div>
          {tok.rotated_to && (
            <div className="mt-1 text-[12.5px] break-words text-amber" data-rotated-to>
              {status === 'rotating'
                ? t('tokens.rotatedToUntil', { name: tok.rotated_to_name ?? '', date: dateTime(tok.expires_at) })
                : t('tokens.rotatedTo', { name: tok.rotated_to_name ?? '' })}
            </div>
          )}
        </>
      ),
      staleBadge: stale && (
        <Badge tone="amber" className="mt-1">
          <TriangleAlert />
          {t('tokens.creatorNotAdmin')}
        </Badge>
      ),
      lastUsed: tok.last_used_at ? relative(tok.last_used_at) : t('dev.never'),
      expires: tok.expires_at ? date(tok.expires_at) : t('tokens.expiry.never'),
      statusBadge: <Badge tone={statusTone[status]}>{t(`tokens.status.${status}`)}</Badge>,
      revoke: status !== 'revoked' && (
        <span className="inline-flex gap-1">
          {status === 'active' && onRotate && (
            <Button size="sm" variant="ghost" onClick={() => onRotate(tok)}>
              <RefreshCw />
              {t('tokens.rotate')}
            </Button>
          )}
          <Button size="sm" variant="ghost" onClick={() => onRevoke(tok)}>
            {t('dev.revoke')}
          </Button>
        </span>
      ),
    }
  })
  return (
    <>
      <ul className="divide-y divide-rule text-[13.5px] md:hidden">
        {rows.map((r) => (
          <li key={r.tok.id} className={cn('space-y-2.5 px-4 py-3', r.status === 'revoked' && 'opacity-55')}>
            <div className="min-w-0 break-words">{r.name}</div>
            <ScopeBadges scopes={r.tok.scopes} />
            <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-1 text-[12.5px]">
              <dt className="text-muted">{t('tokens.createdBy')}</dt>
              <dd className="min-w-0">
                <span className="break-all">{creatorLabel(r.tok, t)}</span>
                <span className="whitespace-nowrap text-muted"> · {date(r.tok.created_at)}</span>
                {r.staleBadge && <div>{r.staleBadge}</div>}
              </dd>
              <dt className="text-muted">{t('dev.lastUsed')}</dt>
              <dd>{r.lastUsed}</dd>
              <dt className="text-muted">{t('tokens.expires')}</dt>
              <dd>{r.expires}</dd>
            </dl>
            <div className="flex min-h-8 items-center justify-between gap-2">
              {r.statusBadge}
              {r.revoke}
            </div>
          </li>
        ))}
      </ul>
      <Table className="hidden md:block">
        <thead>
          <tr>
            <Th>{t('tokens.name')}</Th>
            <Th>{t('tokens.scopes')}</Th>
            <Th>{t('tokens.createdBy')}</Th>
            <Th>{t('dev.lastUsed')}</Th>
            <Th>{t('tokens.expires')}</Th>
            <Th>{t('tokens.status')}</Th>
            <Th className="text-right" />
          </tr>
        </thead>
        <tbody>
          {rows.map((r) => (
            <Tr key={r.tok.id} className={r.status === 'revoked' ? 'opacity-55' : undefined}>
              <Td>{r.name}</Td>
              <Td>
                <ScopeBadges scopes={r.tok.scopes} className="max-w-72" />
              </Td>
              <Td>
                <span>{creatorLabel(r.tok, t)}</span>
                <div className="text-[12.5px] whitespace-nowrap text-muted">{date(r.tok.created_at)}</div>
                {r.staleBadge}
              </Td>
              <Td className="whitespace-nowrap text-muted">{r.lastUsed}</Td>
              <Td className="whitespace-nowrap text-muted">{r.expires}</Td>
              <Td>{r.statusBadge}</Td>
              <Td className="text-right whitespace-nowrap">{r.revoke}</Td>
            </Tr>
          ))}
        </tbody>
      </Table>
    </>
  )
}

/** The one time a token's secret is shown. */
export function TokenSecret({ secret, token }: { secret: string; token: MgmtToken }) {
  const { t } = useI18n()
  return (
    <div className="space-y-3" data-token-secret>
      <SecretBox value={secret} note={t('tokens.secretOnce')} />
      <p className="text-[13px] text-muted">
        {t('tokens.createdSummary', { name: token.name })}{' '}
        {token.scopes.map((s, i) => (
          <span key={s}>
            {i > 0 && ', '}
            <Mono>{s}</Mono>
          </span>
        ))}
      </p>
    </div>
  )
}

function CreateToken({
  kind,
  path,
  role,
  onClose,
  onCreated,
}: {
  kind: TokenKind
  path: string
  role?: Role
  onClose: () => void
  onCreated: () => void
}) {
  const { t } = useI18n()
  // The secret lives only in this dialog's state. The dialog is unmounted on
  // close, so it is gone with it; it is never cached, logged or put in a URL.
  const [state, dispatch] = useReducer(createStep, { step: 'form' })
  const [form, setForm] = useState<TokenForm>(() => emptyForm(kind, role))
  const [err, setErr] = useState<unknown>(null)
  const [busy, setBusy] = useState(false)
  const close = () => {
    dispatch({ type: 'closed' })
    onClose()
  }
  const submit = async (e: FormEvent) => {
    e.preventDefault()
    const exp = expiresAt(form.expiry, form.date)
    if (form.scopes.length === 0 || exp === undefined) return
    setBusy(true)
    setErr(null)
    try {
      const r = await post<{ token: MgmtToken; secret: string }>(path, { name: form.name.trim(), scopes: form.scopes, expires_at: exp })
      dispatch({ type: 'created', secret: r.secret, token: r.token })
      onCreated()
    } catch (e) {
      setErr(e)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Dialog
      open
      onOpenChange={(o) => !o && close()}
      title={state.step === 'shown' ? t('tokens.created') : t(kind === 'instance' ? 'tokens.newInstance' : 'tokens.new')}
      wide={state.step === 'form'}
      footer={
        state.step === 'shown' ? (
          <Button variant="primary" onClick={close}>
            {t('common.done')}
          </Button>
        ) : (
          <>
            <Button onClick={close}>{t('common.cancel')}</Button>
            <Button variant="primary" type="submit" form="new-token" loading={busy}>
              {t('tokens.create')}
            </Button>
          </>
        )
      }
    >
      {state.step === 'shown' ? (
        <TokenSecret secret={state.secret} token={state.token} />
      ) : (
        <TokenFields id="new-token" kind={kind} role={role} form={form} onChange={setForm} onSubmit={submit} error={err} />
      )}
    </Dialog>
  )
}

export interface TokenForm {
  name: string
  scopes: Scope[]
  expiry: ExpiryChoice
  date: string
}

/** A new form starts with the read-only preset and no expiry (there is no default expiry). */
export function emptyForm(kind: TokenKind, role?: Role): TokenForm {
  const allowed = allowedScopes(kind, role)
  return { name: '', scopes: presetScopes('viewer').filter((s) => allowed.includes(s)), expiry: 'never', date: '' }
}

const expiryChoices: ExpiryChoice[] = ['never', '30d', '90d', '365d', 'date']

/** The create form: name, a role preset that fills the scopes, the scopes themselves, and the expiry. */
export function TokenFields({
  id,
  kind,
  role,
  form,
  onChange,
  onSubmit,
  error,
}: {
  id: string
  kind: TokenKind
  role?: Role
  form: TokenForm
  onChange: (f: TokenForm) => void
  onSubmit: (e: FormEvent) => void
  error?: unknown
}) {
  const { t } = useI18n()
  const allowed = allowedScopes(kind, role)
  const preset = presetOf(form.scopes, kind)
  const presets = presetsFor(kind).filter((p) => presetScopes(p).every((s) => allowed.includes(s)))
  const set = (patch: Partial<TokenForm>) => onChange({ ...form, ...patch })
  const toggle = (s: Scope, on: boolean) => set({ scopes: sortScopes(on ? [...form.scopes, s] : form.scopes.filter((x) => x !== s)) })
  const today = new Date()
  const minDate = `${today.getFullYear()}-${String(today.getMonth() + 1).padStart(2, '0')}-${String(today.getDate()).padStart(2, '0')}`
  const badDate = form.expiry === 'date' && form.date !== '' && expiresAt('date', form.date) === undefined
  return (
    <form id={id} onSubmit={onSubmit} className="space-y-5">
      <ErrorNote error={error} />
      <Field label={t('tokens.name')} hint={t('tokens.nameHint')}>
        {(fid) => <Input id={fid} required autoFocus maxLength={80} value={form.name} onChange={(e) => set({ name: e.target.value })} />}
      </Field>
      <div className="space-y-1.5">
        <p className="text-[13px] font-medium">{t('tokens.preset')}</p>
        <div role="radiogroup" aria-label={t('tokens.preset')} className="flex flex-wrap gap-1.5">
          {presets.map((p) => (
            <button
              key={p}
              type="button"
              role="radio"
              aria-checked={preset === p}
              onClick={() => set({ scopes: presetScopes(p) })}
              className={
                'h-7 rounded-md border px-2.5 text-[13px] font-medium transition-colors ' +
                (preset === p ? 'border-ink bg-ink text-paper' : 'border-rule-strong bg-sheet text-ink-2 hover:bg-wash')
              }
            >
              {t(p === 'instance' ? 'tokens.preset.instance' : (`role.${p}` as MessageKey))}
            </button>
          ))}
          {preset === null && <Badge className="h-7">{t('tokens.custom')}</Badge>}
        </div>
        <p className="text-[13px] text-muted">{t('tokens.presetHint')}</p>
      </div>
      <fieldset className="space-y-1.5">
        <legend className="mb-1.5 text-[13px] font-medium">{t('tokens.scopes')}</legend>
        <ul className="divide-y divide-rule rounded-md border border-rule overflow-hidden">
          {allowed.map((s) => (
            <li key={s}>
              <label className={cn('flex cursor-pointer items-start gap-2.5 px-3 py-2 text-[13px]', sensitive(s) && 'bg-amber-wash')}>
                <input
                  type="checkbox"
                  className="mt-0.5 size-4 shrink-0 accent-[var(--ink)]"
                  checked={form.scopes.includes(s)}
                  onChange={(e) => toggle(s, e.target.checked)}
                />
                <span className="min-w-0">
                  <Mono className={sensitive(s) ? 'text-amber' : 'text-ink'}>{s}</Mono>
                  <span className="block text-[12.5px] text-muted">{t(`tokens.scope.${s}` as MessageKey)}</span>
                </span>
              </label>
            </li>
          ))}
        </ul>
        {form.scopes.length === 0 ? (
          <p className="text-[13px] text-rose">{t('tokens.scopeNone')}</p>
        ) : (
          <p className="text-[13px] text-muted">{t(kind === 'instance' ? 'tokens.scopesHintInstance' : 'tokens.scopesHint')}</p>
        )}
        {form.scopes.includes('keys:write') && <p className="text-[13px] text-amber">{t('tokens.keysWarning')}</p>}
      </fieldset>
      <div className="space-y-1.5">
        <p className="text-[13px] font-medium">{t('tokens.expiry')}</p>
        <Segmented
          value={form.expiry}
          onChange={(expiry) => set({ expiry })}
          options={expiryChoices.map((c) => ({ value: c, label: t(`tokens.expiry.${c}` as MessageKey) }))}
        />
        {form.expiry === 'never' && <p className="text-[13px] text-amber">{t('tokens.expiryNeverNote')}</p>}
        {form.expiry === 'date' && (
          <Field label={t('tokens.expiryDate')} error={badDate ? t('tokens.expiryInvalid') : undefined}>
            {(fid) => (
              <Input
                id={fid}
                type="date"
                required
                min={minDate}
                className="max-w-48"
                aria-invalid={badDate || undefined}
                value={form.date}
                onChange={(e) => set({ date: e.target.value })}
              />
            )}
          </Field>
        )}
      </div>
    </form>
  )
}

/** The rotate dialog's form: the overlap and an optional name for the new token. */
export interface RotateForm {
  overlap: OverlapChoice
  amount: string
  unit: OverlapUnit
  name: string
}

/** The server's default overlap is 7 days. */
export const emptyRotateForm = (): RotateForm => ({ overlap: '7d', amount: '', unit: 'd', name: '' })

const overlapDays: Record<Exclude<OverlapChoice, 'custom'>, number> = { '1d': 1, '7d': 7, '30d': 30 }

/** The rotate form: how long the old token keeps working, and the new token's name. */
export function RotateFields({
  id,
  kind,
  token,
  form,
  onChange,
  onSubmit,
  error,
  now = Date.now(),
}: {
  id: string
  kind: TokenKind
  token: MgmtToken
  form: RotateForm
  onChange: (f: RotateForm) => void
  onSubmit: (e: FormEvent) => void
  error?: unknown
  now?: number
}) {
  const { t, tn, date, dateTime } = useI18n()
  const set = (patch: Partial<RotateForm>) => onChange({ ...form, ...patch })
  const value = overlapValue(form.overlap, form.amount, form.unit)
  const bad = form.overlap === 'custom' && form.amount !== '' && value === undefined
  return (
    <form id={id} onSubmit={onSubmit} className="space-y-5">
      <ErrorNote error={error} />
      <p className="text-[13px] text-ink-2">{t(kind === 'instance' ? 'tokens.rotateHintInstance' : 'tokens.rotateHint')}</p>
      <div className="space-y-1.5">
        <p className="text-[13px] font-medium">{t('tokens.rotate.overlap')}</p>
        <Segmented
          value={form.overlap}
          onChange={(overlap) => set({ overlap })}
          options={overlapChoices.map((c) => ({
            value: c,
            label: c === 'custom' ? t('tokens.rotate.custom') : tn('tokens.rotate.days', overlapDays[c]),
          }))}
        />
        {form.overlap === 'custom' && (
          <div className="flex flex-wrap items-end gap-2 pt-1">
            <Field label={t('tokens.rotate.amount')} error={bad ? t('tokens.rotate.invalid') : undefined}>
              {(fid) => (
                <Input
                  id={fid}
                  type="number"
                  inputMode="numeric"
                  required
                  min={0}
                  max={maxOverlap[form.unit]}
                  step={1}
                  className="w-28"
                  aria-invalid={bad || undefined}
                  value={form.amount}
                  onChange={(e) => set({ amount: e.target.value })}
                />
              )}
            </Field>
            <Segmented
              className="mb-1"
              value={form.unit}
              onChange={(unit) => set({ unit })}
              options={(['h', 'd'] as const).map((u) => ({ value: u, label: t(`tokens.rotate.unit.${u}`) }))}
            />
          </div>
        )}
        {value !== undefined && (
          <p className={cn('text-[13px]', value === '0' ? 'text-amber' : 'text-muted')}>
            {value === '0'
              ? t('tokens.rotate.now')
              : t('tokens.rotate.until', {
                  date: dateTime(new Date(earliest(overlapEnd(value, now), token.expires_at)).toISOString()),
                })}
          </p>
        )}
      </div>
      {token.expires_at && (
        <p className="text-[13px] text-muted" data-rotate-lifetime>
          {t('tokens.rotate.lifetime', {
            date: date(new Date(now + new Date(token.expires_at).getTime() - new Date(token.created_at).getTime()).toISOString()),
          })}
        </p>
      )}
      <Field label={t('tokens.rotate.name')} hint={t('tokens.rotate.nameHint', { name: rotatedName(token.name) })}>
        {(fid) => (
          <Input
            id={fid}
            maxLength={80}
            placeholder={rotatedName(token.name)}
            value={form.name}
            onChange={(e) => set({ name: e.target.value })}
          />
        )}
      </Field>
    </form>
  )
}

/** An earlier expiry the old token already has is kept, as on the server. */
function earliest(end: number, expires: string | null): number {
  if (!expires) return end
  return Math.min(end, new Date(expires).getTime())
}

/** What a rotation shows once: the new secret, and what happens to the old token. */
export function RotatedSecret({ result, kind, now = Date.now() }: { result: Rotated; kind: TokenKind; now?: number }) {
  const { t, tn, dateTime } = useI18n()
  const old = result.rotated_from
  const stopped = !old.expires_at || new Date(old.expires_at).getTime() <= now
  return (
    <div className="space-y-3">
      <TokenSecret secret={result.secret} token={result.token} />
      <p className="text-[13px] text-muted" data-rotated-old>
        {stopped
          ? t('tokens.rotatedOld.now', { name: old.name })
          : t('tokens.rotatedOld.until', { name: old.name, date: dateTime(old.expires_at) })}
        {kind === 'instance' && <> {tn('tokens.rotate.moved', result.workspaces_moved)}</>}
      </p>
    </div>
  )
}

function RotateToken({
  kind,
  slug,
  token,
  onClose,
  onRotated,
}: {
  kind: TokenKind
  slug?: string
  token: MgmtToken
  onClose: () => void
  onRotated: () => void
}) {
  const { t } = useI18n()
  // The new secret lives only in this dialog's state and goes with it.
  const [result, setResult] = useState<Rotated | null>(null)
  const [form, setForm] = useState<RotateForm>(emptyRotateForm)
  const [err, setErr] = useState<unknown>(null)
  const [busy, setBusy] = useState(false)
  const close = () => {
    setResult(null)
    onClose()
  }
  const submit = async (e: FormEvent) => {
    e.preventDefault()
    const overlap = overlapValue(form.overlap, form.amount, form.unit)
    if (overlap === undefined) return
    setBusy(true)
    setErr(null)
    try {
      const name = form.name.trim()
      setResult(await rotateToken(kind, token.id, slug, name ? { overlap, name } : { overlap }))
      onRotated()
    } catch (e) {
      setErr(e)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Dialog
      open
      onOpenChange={(o) => !o && close()}
      title={result ? t('tokens.rotated') : t('tokens.rotateTitle', { name: token.name })}
      footer={
        result ? (
          <Button variant="primary" onClick={close}>
            {t('common.done')}
          </Button>
        ) : (
          <>
            <Button onClick={close}>{t('common.cancel')}</Button>
            <Button variant="primary" type="submit" form="rotate-token" loading={busy}>
              {t('tokens.rotate.submit')}
            </Button>
          </>
        )
      }
    >
      {result ? (
        <RotatedSecret result={result} kind={kind} />
      ) : (
        <RotateFields id="rotate-token" kind={kind} token={token} form={form} onChange={setForm} onSubmit={submit} error={err} />
      )}
    </Dialog>
  )
}
