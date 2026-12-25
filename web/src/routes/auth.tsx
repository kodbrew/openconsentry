import { useEffect, useState, type FormEvent } from 'react'
import { useNavigate, useSearch } from '@tanstack/react-router'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { KeyRound } from 'lucide-react'
import { get, post, ApiError } from '@/lib/api'
import { useI18n } from '@/i18n'
import type { MessageKey } from '@/i18n/en'
import { Button } from '@/components/ui/button'
import { Field, Input } from '@/components/ui/field'
import { ErrorNote } from '@/components/ui/misc'
import { Logo } from '@/components/logo'
import { isHostNotAllowed } from '@/lib/firstrun'
import { useFirstRun } from './first-run'

interface AuthConfig {
  local: boolean
  oidc: boolean
  oidc_label: string
  version: string
}

function safeReturn(r?: string) {
  return r && r.startsWith('/') && !r.startsWith('//') ? r : '/'
}

/** A specimen of what the service keeps: shown beside the sign-in form on wide screens. */
function Specimen() {
  const { t } = useI18n()
  return (
    <div className="relative hidden h-full overflow-hidden border-l border-rule bg-wash lg:block" aria-hidden="true">
      <div className="absolute top-1/2 left-14 w-[460px] -translate-y-1/2 -rotate-[1.5deg]">
        <div className="rounded-sm border border-rule bg-sheet px-9 pt-9 pb-7 shadow-[0_30px_60px_-30px_rgb(14_18_34/0.35)]">
          <p className="font-serif text-[22px] leading-tight font-semibold">{t('auth.specimenTitle')}</p>
          <p className="mt-1 text-xs text-muted">{t('auth.specimenMeta')}</p>
          <div className="mt-5 space-y-2.5 font-serif text-[14px] leading-relaxed text-ink-2">
            <p>{t('auth.specimenP1')}</p>
            <p>{t('auth.specimenP2')}</p>
            <div className="space-y-1.5 pt-1">
              <div className="h-2 w-full rounded bg-wash" />
              <div className="h-2 w-11/12 rounded bg-wash" />
              <div className="h-2 w-4/5 rounded bg-wash" />
            </div>
          </div>
          <div className="mt-7 flex items-end justify-between border-t border-dashed border-rule-strong pt-4">
            <div className="space-y-0.5 font-mono text-[11px] text-muted">
              <p>{t('auth.specimenAccepted')}</p>
              <p>sha256 9f2c41e0b7…</p>
              <p>seq 18 204 · prev 4be1…</p>
            </div>
            <div className="grid size-16 place-items-center rounded-full border-2 border-seal text-center text-[10px] leading-tight font-semibold text-seal">
              v3
              <br />
              {t('auth.specimenSeal')}
            </div>
          </div>
        </div>
      </div>
    </div>
  )
}

const ssoErrors: Partial<Record<string, MessageKey>> = {
  sso_not_invited: 'auth.ssoNotInvited',
  sso_email_unverified: 'auth.ssoUnverified',
  sso_conflict: 'auth.ssoConflict',
  sso_link_refused: 'auth.ssoLinkRefused',
  sso_expired: 'auth.ssoExpired',
  sso_unavailable: 'auth.ssoUnavailable',
  account_disabled: 'auth.disabled',
}

export function LoginPage() {
  const { t } = useI18n()
  const search = useSearch({ from: '/login' })
  const navigate = useNavigate()
  const qc = useQueryClient()
  const cfg = useQuery({ queryKey: ['auth-config'], queryFn: () => get<AuthConfig>('/api/auth/config') })
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(
    search.error ? t(ssoErrors[search.error] ?? 'auth.ssoFailed') : null,
  )
  // A server without any user shows the first-run screen instead (or its timed-out note).
  const firstRun = useFirstRun()
  const fr = isHostNotAllowed(firstRun.error) ? 'host' : firstRun.data?.state
  useEffect(() => {
    if (fr === 'open' || fr === 'timed_out' || fr === 'host') navigate({ to: '/first-run', replace: true })
  }, [fr, navigate])

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError(null)
    try {
      await post('/api/auth/login', { email, password })
      await qc.invalidateQueries({ queryKey: ['me'] })
      navigate({ to: safeReturn(search.return) })
    } catch (err) {
      setError(
        err instanceof ApiError && err.status === 429
          ? t('auth.rateLimited')
          : err instanceof ApiError && err.status === 401
            ? t('auth.wrong')
            : String((err as Error).message),
      )
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="grid grid-cols-1 min-h-dvh lg:grid-cols-[minmax(420px,1fr)_1.1fr]">
      <div className="flex flex-col px-6 py-8 sm:px-12">
        <Logo />
        <div className="my-auto w-full max-w-sm py-12">
          <h1 className="text-[26px] leading-tight font-semibold tracking-[-0.015em]">{t('auth.title')}</h1>
          <p className="mt-2 text-[14px] text-muted">{t('auth.subtitle')}</p>
          <div className="mt-8 space-y-4">
            {error && <ErrorNote reveal error={error} />}
            {cfg.data?.oidc && (
              <Button asChild variant={cfg.data.local ? 'secondary' : 'primary'} className="w-full justify-center">
                <a href={`/auth/oidc/start?return=${encodeURIComponent(safeReturn(search.return))}`}>
                  <KeyRound /> {cfg.data.oidc_label || t('auth.sso')}
                </a>
              </Button>
            )}
            {cfg.data?.oidc && cfg.data.local && (
              <div className="flex items-center gap-3 text-xs text-muted">
                <span className="h-px flex-1 bg-rule" /> {t('auth.or')} <span className="h-px flex-1 bg-rule" />
              </div>
            )}
            {cfg.data?.local && (
              <form onSubmit={submit} className="space-y-4">
                <Field label={t('auth.email')}>
                  {(id) => (
                    <Input id={id} type="email" autoComplete="username" required value={email} onChange={(e) => setEmail(e.target.value)} />
                  )}
                </Field>
                <Field label={t('auth.password')}>
                  {(id) => (
                    <Input
                      id={id}
                      type="password"
                      autoComplete="current-password"
                      required
                      value={password}
                      onChange={(e) => setPassword(e.target.value)}
                    />
                  )}
                </Field>
                <Button type="submit" variant="primary" loading={busy} className="w-full justify-center">
                  {t('auth.signIn')}
                </Button>
                <p className="text-[12.5px] text-muted">{t('auth.forgot')}</p>
              </form>
            )}
          </div>
        </div>
        <p className="text-xs text-muted">OpenConsentry {cfg.data?.version}</p>
      </div>
      <Specimen />
    </div>
  )
}

export function SetupPage() {
  const { t } = useI18n()
  // The token is in the URL fragment, which browsers never send to the server.
  // Read it once and drop it from the address bar and history.
  const [token] = useState(() => {
    const tok = decodeURIComponent(window.location.hash.replace(/^#/, ''))
    if (tok) window.history.replaceState(null, '', window.location.pathname)
    return tok
  })
  const navigate = useNavigate()
  const qc = useQueryClient()
  const info = useQuery({
    queryKey: ['setup', token],
    queryFn: () => post<{ email: string; name: string; purpose: 'setup' | 'reset' }>('/api/auth/setup/peek', { token }),
    enabled: token !== '',
    retry: false,
    staleTime: Infinity,
  })
  const [name, setName] = useState('')
  const [pw, setPw] = useState('')
  const [pw2, setPw2] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (pw !== pw2) {
      setError(t('setup.mismatch'))
      return
    }
    setBusy(true)
    setError(null)
    try {
      await post('/api/auth/setup', { token, password: pw, name: name || info.data?.name || '' })
      await qc.invalidateQueries({ queryKey: ['me'] })
      navigate({ to: '/' })
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="grid grid-cols-1 min-h-dvh place-items-center px-6 py-10">
      <div className="w-full max-w-sm">
        <Logo />
        {info.isError || token === "" ? (
          <div className="mt-10">
            <h1 className="text-xl font-semibold">{t('setup.invalidTitle')}</h1>
            <p className="mt-2 text-[14px] text-muted">{t('setup.invalidBody')}</p>
          </div>
        ) : (
          <form onSubmit={submit} className="mt-10 space-y-4">
            <div>
              <h1 className="text-xl font-semibold">
                {info.data?.purpose === 'reset' ? t('setup.resetTitle') : t('setup.title')}
              </h1>
              <p className="mt-1.5 text-[14px] text-muted">{t('setup.for', { email: info.data?.email ?? '…' })}</p>
            </div>
            {error && <ErrorNote reveal error={error} />}
            {info.data?.purpose !== 'reset' && (
              <Field label={t('setup.name')}>
                {(id) => <Input id={id} value={name} placeholder={info.data?.name} onChange={(e) => setName(e.target.value)} />}
              </Field>
            )}
            <Field label={t('setup.password')} hint={t('setup.passwordHint')}>
              {(id) => (
                <Input id={id} type="password" autoComplete="new-password" minLength={12} required value={pw} onChange={(e) => setPw(e.target.value)} />
              )}
            </Field>
            <Field label={t('setup.repeat')}>
              {(id) => (
                <Input id={id} type="password" autoComplete="new-password" required value={pw2} onChange={(e) => setPw2(e.target.value)} />
              )}
            </Field>
            <Button type="submit" variant="primary" loading={busy} className="w-full justify-center">
              {t('setup.submit')}
            </Button>
          </form>
        )}
      </div>
    </div>
  )
}
