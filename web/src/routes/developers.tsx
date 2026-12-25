import { useRef, useState, type FormEvent } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { KeyRound, Plus } from 'lucide-react'
import { del, get, post } from '@/lib/api'
import { useWsApi } from '@/lib/ws'
import { can, useWorkspace } from '@/lib/session'
import type { ApiKey, Gate, Mode } from '@/lib/types'
import { useI18n } from '@/i18n'
import { PageHeader } from '@/components/shell'
import { Table, TableSkeleton, Td, Th, Tr } from '@/components/table'
import { CopyButton, SecretBox } from '@/components/copy'
import { Button } from '@/components/ui/button'
import { Dialog } from '@/components/ui/dialog'
import { Field, Input } from '@/components/ui/field'
import { Badge, Empty, ErrorNote, Mono, Panel, PanelHeader, Segmented } from '@/components/ui/misc'

export function DevelopersPage() {
  const { t } = useI18n()
  const { role } = useWorkspace()
  return (
    <div className="space-y-6">
      <PageHeader title={t('nav.developers')} description={t('dev.description')} />
      {can(role, 'admin') ? <Keys /> : <Panel><p className="px-4 py-3 text-[13px] text-muted">{t('dev.keysAdminOnly')}</p></Panel>}
      <Quickstart />
    </div>
  )
}

function Keys() {
  const { t, relative, date } = useI18n()
  const api = useWsApi()
  const qc = useQueryClient()
  const [creating, setCreating] = useState(false)
  const [revoking, setRevoking] = useState<ApiKey | null>(null)
  const cancelRevoke = useRef<HTMLButtonElement>(null)
  const q = useQuery({ queryKey: ['keys', api.slug], queryFn: () => get<{ keys: ApiKey[] }>(api.path('/keys')) })
  const keys = q.data?.keys ?? []
  return (
    <Panel>
      <PanelHeader
        title={t('dev.keys')}
        description={t('dev.keysHint')}
        actions={
          <Button size="sm" variant="primary" onClick={() => setCreating(true)}>
            <Plus />
            {t('dev.newKey')}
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
            { label: t('dev.keyName'), cell: 'title', bar: 'w-28', sub: 'w-32' },
            { label: t('dev.mode'), shape: 'badge', bar: 'w-12' },
            { label: t('dev.prefix'), bar: 'w-24' },
            { label: t('dev.lastUsed'), bar: 'w-20' },
            { cell: 'actions', className: 'text-right', shape: 'control', bar: 'w-20' },
          ]}
        />
      ) : keys.length === 0 ? (
        <Empty
          icon={<KeyRound />}
          title={t('dev.noKeys')}
          action={
            <Button size="sm" variant="primary" onClick={() => setCreating(true)}>
              <Plus />
              {t('dev.newKey')}
            </Button>
          }
        >
          {t('dev.noKeysHint')}
        </Empty>
      ) : (
        <Table>
          <thead>
            <tr role="row">
              <Th>{t('dev.keyName')}</Th>
              <Th>{t('dev.mode')}</Th>
              <Th>{t('dev.prefix')}</Th>
              <Th>{t('dev.lastUsed')}</Th>
              <Th className="text-right" />
            </tr>
          </thead>
          <tbody>
            {keys.map((k) => (
              <Tr key={k.id} className={k.revoked_at ? 'opacity-55' : undefined}>
                <Td cell="title">
                  <span className="font-medium">{k.name}</span>
                  {k.purpose === 'import' && (
                    <Badge className="ml-2">{t('dev.purpose.import')}</Badge>
                  )}
                  <div className="text-[12.5px] text-muted">{t('dev.created', { when: date(k.created_at) })}</div>
                </Td>
                <Td label={t('dev.mode')}>
                  <Badge tone={k.mode === 'live' ? 'seal' : 'amber'}>{t(`mode.${k.mode}`)}</Badge>
                </Td>
                <Td label={t('dev.prefix')}>
                  <Mono>{k.prefix}…</Mono>
                </Td>
                <Td label={t('dev.lastUsed')} className="text-muted">
                  {k.last_used_at ? relative(k.last_used_at) : t('dev.never')}
                </Td>
                <Td cell={k.revoked_at ? 'status' : 'actions'} className="text-right">
                  {k.revoked_at ? (
                    <Badge>{t('dev.revoked')}</Badge>
                  ) : (
                    <Button size="sm" variant="ghost" onClick={() => setRevoking(k)}>
                      {t('dev.revoke')}
                    </Button>
                  )}
                </Td>
              </Tr>
            ))}
          </tbody>
        </Table>
      )}
      <CreateKey open={creating} onOpenChange={setCreating} />
      <Dialog
        open={!!revoking}
        onOpenChange={(o) => !o && setRevoking(null)}
        title={t('dev.revokeTitle', { name: revoking?.name ?? '' })}
        description={t('dev.revokeHint')}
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
                  await del(api.path(`/keys/${revoking!.id}`))
                  setRevoking(null)
                  qc.invalidateQueries({ queryKey: ['keys', api.slug] })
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

function CreateKey({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const { t } = useI18n()
  const api = useWsApi()
  const qc = useQueryClient()
  const [name, setName] = useState('')
  const [mode, setMode] = useState<Mode>('test')
  const [purpose, setPurpose] = useState<'app' | 'import'>('app')
  const [secret, setSecret] = useState<string | null>(null)
  const [err, setErr] = useState<unknown>(null)
  const close = (o: boolean) => {
    if (!o) {
      setSecret(null)
      setName('')
      setPurpose('app')
      setErr(null)
    }
    onOpenChange(o)
  }
  const submit = async (e: FormEvent) => {
    e.preventDefault()
    try {
      const r = await post<{ key: ApiKey; secret: string }>(api.path('/keys'), { name, mode, purpose })
      setSecret(r.secret)
      qc.invalidateQueries({ queryKey: ['keys', api.slug] })
    } catch (e) {
      setErr(e)
    }
  }
  return (
    <Dialog
      open={open}
      onOpenChange={close}
      title={secret ? t('dev.keyCreated') : t('dev.newKey')}
      footer={
        secret ? (
          <Button variant="primary" onClick={() => close(false)}>
            {t('common.done')}
          </Button>
        ) : (
          <>
            <Button onClick={() => close(false)}>{t('common.cancel')}</Button>
            <Button variant="primary" type="submit" form="new-key">
              {t('dev.createKey')}
            </Button>
          </>
        )
      }
    >
      {secret ? (
        <SecretBox value={secret} note={t('dev.secretOnce')} />
      ) : (
        <form id="new-key" onSubmit={submit} className="space-y-4">
          <ErrorNote reveal error={err} />
          <Field label={t('dev.keyName')} hint={t('dev.keyNameHint')}>
            {(id) => <Input id={id} required autoFocus value={name} onChange={(e) => setName(e.target.value)} />}
          </Field>
          <div className="space-y-1.5">
            <p className="text-[13px] font-medium">{t('dev.mode')}</p>
            <Segmented
              value={mode}
              onChange={setMode}
              options={[
                { value: 'test', label: t('mode.test') },
                { value: 'live', label: t('mode.live') },
              ]}
            />
            <p className="text-[13px] text-muted">{mode === 'live' ? t('dev.liveHint') : t('dev.testHint')}</p>
          </div>
          <div className="space-y-1.5">
            <p className="text-[13px] font-medium">{t('dev.purpose')}</p>
            <Segmented
              value={purpose}
              onChange={setPurpose}
              options={[
                { value: 'app', label: t('dev.purpose.app') },
                { value: 'import', label: t('dev.purpose.import') },
              ]}
            />
            <p className="text-[13px] text-muted">{purpose === 'import' ? t('dev.purposeImportHint') : t('dev.purposeAppHint')}</p>
          </div>
        </form>
      )}
    </Dialog>
  )
}

function Quickstart() {
  const { t } = useI18n()
  const api = useWsApi()
  const gates = useQuery({ queryKey: ['gates', api.slug], queryFn: () => get<{ gates: Gate[] }>(api.path('/gates')) })
  const gate = gates.data?.gates[0]?.key ?? 'signup'
  const origin = window.location.origin
  const [tab, setTab] = useState<'node' | 'react' | 'curl'>('node')
  const snippets = {
    node: `import { OpenConsentry } from '@openconsentry/node'

const oc = new OpenConsentry({ baseUrl: '${origin}', apiKey: process.env.OPENCONSENTRY_KEY })

// Before letting the user continue:
const result = await oc.checkGate('${gate}', { customer: user.id, language: 'tr' })
if (result.decision !== 'allow') {
  // Show result.pending to the user (or hand a client token to the browser SDK).
  return showConsent(result.pending)
}`,
    react: `// Server: mint a short-lived token for this user
const { token } = await oc.createClientToken({ customer: user.id })

// Browser
import { ConsentGate } from '@openconsentry/react'

<ConsentGate baseUrl="${origin}" token={token} gate="${gate}" onAllowed={() => next()} />`,
    curl: `curl -s ${origin}/v1/gates/${gate}/check \\
  -H "Authorization: Bearer $OPENCONSENTRY_KEY" \\
  -H "Content-Type: application/json" \\
  -d '{"customer":"user-42","language":"tr"}'`,
  }
  return (
    <Panel>
      <PanelHeader title={t('dev.quickstart')} description={t('dev.quickstartHint')} />
      <div className="space-y-3 p-4">
        <ol className="list-decimal space-y-1 pl-5 text-[13.5px] text-ink-2">
          <li>{t('dev.step1')}</li>
          <li>{t('dev.step2', { gate })}</li>
          <li>{t('dev.step3')}</li>
        </ol>
        <div className="flex items-center justify-between">
          <Segmented
            value={tab}
            onChange={setTab}
            options={[
              { value: 'node', label: 'Node' },
              { value: 'react', label: 'React' },
              { value: 'curl', label: 'curl' },
            ]}
          />
          <CopyButton value={snippets[tab]} label={t('common.copy')} />
        </div>
        <pre className="overflow-x-auto rounded-md bg-ink px-4 py-3 font-mono text-[12.5px] leading-relaxed text-paper">{snippets[tab]}</pre>
        <p className="text-[12.5px] text-muted">{t('dev.serverDecides')}</p>
      </div>
    </Panel>
  )
}
