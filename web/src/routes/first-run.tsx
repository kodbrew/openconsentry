import { useEffect, useState, type ChangeEvent, type FormEvent, type ReactNode } from 'react'
import { useNavigate } from '@tanstack/react-router'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Clock, Globe, RotateCcw } from 'lucide-react'
import { get, post } from '@/lib/api'
import {
  closesAtLabel,
  firstRunOutcome,
  isHostNotAllowed,
  MAX_PASSWORD,
  MIN_PASSWORD,
  validateFirstAdmin,
  type FirstAdminErrors,
  type FirstAdminForm,
  type FirstRunStatus,
} from '@/lib/firstrun'
import { useI18n } from '@/i18n'
import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import { Field, Input } from '@/components/ui/field'
import { ErrorNote } from '@/components/ui/misc'
import { Logo } from '@/components/logo'

export const firstRunKey = ['first-run'] as const

/** The first-run status; the sign-in page asks it too, to send a fresh server here. */
export function useFirstRun() {
  return useQuery({
    queryKey: firstRunKey,
    queryFn: () => get<FirstRunStatus>('/api/auth/first-run'),
    retry: false,
    staleTime: 0,
  })
}

/**
 * Which screen: the form, the timed-out note, "already set up" (on the way to the sign-in), the note to open the panel
 * by IP address or over https (a name over plain http), or nothing yet.
 */
export type FirstRunScreen = 'loading' | 'form' | 'timed_out' | 'done' | 'host'

function Note({ tone, icon, children }: { tone: 'seal' | 'amber'; icon: ReactNode; children: ReactNode }) {
  return (
    <div
      className={cn(
        'flex gap-2.5 rounded-md border px-3 py-2.5 text-[13px] leading-relaxed text-ink-2 [&>svg]:mt-0.5 [&>svg]:size-4 [&>svg]:shrink-0',
        tone === 'amber' ? 'border-amber/30 bg-amber-wash [&>svg]:text-amber' : 'border-seal/25 bg-seal-wash [&>svg]:text-seal',
      )}
    >
      {icon}
      <div>{children}</div>
    </div>
  )
}

export interface FirstRunViewProps {
  screen: FirstRunScreen
  closesAt?: string
  form: FirstAdminForm
  errors: FirstAdminErrors
  error?: unknown
  busy?: boolean
  onChange?: (f: FirstAdminForm) => void
  onSubmit?: (e: FormEvent) => void
}

/** The first-run screen itself, without data fetching (tests render it directly). */
export function FirstRunView({ screen, closesAt, form, errors, error, busy, onChange, onSubmit }: FirstRunViewProps) {
  const { t, locale } = useI18n()
  const set = (k: keyof FirstAdminForm) => (e: ChangeEvent<HTMLInputElement>) => onChange?.({ ...form, [k]: e.target.value })
  const until = closesAtLabel(closesAt, locale === 'tr' ? 'tr-TR' : 'en-GB')
  const fieldError = (k: keyof FirstAdminForm) => {
    const key = errors[k]
    return key ? t(key, { min: MIN_PASSWORD }) : undefined
  }
  return (
    <div className="grid min-h-dvh place-items-center px-4 py-10 sm:px-6" data-first-run={screen}>
      <main className="w-full max-w-sm">
        <Logo />
        {screen === 'timed_out' ? (
          <div className="mt-10 space-y-4">
            <h1 className="text-xl font-semibold">{t('firstRun.timedOutTitle')}</h1>
            <p className="text-[14px] text-ink-2">{t('firstRun.timedOut')}</p>
            <Note tone="amber" icon={<RotateCcw />}>
              {t('firstRun.timedOutHelp')}
            </Note>
          </div>
        ) : screen === 'host' ? (
          <div className="mt-10 space-y-4">
            <h1 className="text-xl font-semibold">{t('firstRun.hostTitle')}</h1>
            <p className="text-[14px] text-ink-2">{t('firstRun.host')}</p>
            <Note tone="seal" icon={<Globe />}>
              {t('firstRun.hostHelp')}
            </Note>
          </div>
        ) : screen === 'done' ? (
          <div className="mt-10 space-y-4">
            <h1 className="text-xl font-semibold">{t('firstRun.doneTitle')}</h1>
            <p className="text-[14px] text-muted">{t('firstRun.done')}</p>
            <Button asChild variant="primary" className="w-full justify-center">
              <a href="/login">{t('firstRun.toSignIn')}</a>
            </Button>
          </div>
        ) : (
          <form onSubmit={onSubmit} noValidate className="mt-10 space-y-4" aria-busy={screen === 'loading'}>
            <div>
              <h1 className="text-xl font-semibold">{t('firstRun.title')}</h1>
              <p className="mt-1.5 text-[14px] text-muted">{t('firstRun.intro')}</p>
            </div>
            {until && (
              <Note tone="seal" icon={<Clock />}>
                {t('firstRun.openUntil', { time: until })}
              </Note>
            )}
            <ErrorNote reveal error={error} />
            <Field label={t('firstRun.email')} error={fieldError('email')}>
              {(id) => (
                <Input
                  id={id}
                  type="email"
                  autoComplete="username"
                  required
                  aria-invalid={errors.email ? true : undefined}
                  value={form.email}
                  onChange={set('email')}
                />
              )}
            </Field>
            <Field label={t('firstRun.name')} hint={t('firstRun.nameHint')} error={fieldError('name')}>
              {(id) => (
                <Input
                  id={id}
                  autoComplete="name"
                  maxLength={200}
                  aria-invalid={errors.name ? true : undefined}
                  value={form.name}
                  onChange={set('name')}
                />
              )}
            </Field>
            <Field label={t('firstRun.password')} hint={t('firstRun.passwordHint', { min: MIN_PASSWORD })} error={fieldError('password')}>
              {(id) => (
                <Input
                  id={id}
                  type="password"
                  autoComplete="new-password"
                  minLength={MIN_PASSWORD}
                  maxLength={MAX_PASSWORD}
                  required
                  aria-invalid={errors.password ? true : undefined}
                  value={form.password}
                  onChange={set('password')}
                />
              )}
            </Field>
            <Field label={t('firstRun.repeat')} error={fieldError('password_confirm')}>
              {(id) => (
                <Input
                  id={id}
                  type="password"
                  autoComplete="new-password"
                  required
                  aria-invalid={errors.password_confirm ? true : undefined}
                  value={form.password_confirm}
                  onChange={set('password_confirm')}
                />
              )}
            </Field>
            <Button type="submit" variant="primary" loading={busy} disabled={screen === 'loading'} className="w-full justify-center">
              {t('firstRun.submit')}
            </Button>
          </form>
        )}
      </main>
    </div>
  )
}

const empty: FirstAdminForm = { email: '', name: '', password: '', password_confirm: '' }

export function FirstRunPage() {
  const navigate = useNavigate()
  const qc = useQueryClient()
  const status = useFirstRun()
  const [form, setForm] = useState<FirstAdminForm>(empty)
  const [errors, setErrors] = useState<FirstAdminErrors>({})
  const [error, setError] = useState<unknown>(null)
  const [busy, setBusy] = useState(false)
  const [outcome, setOutcome] = useState<'timed_out' | 'done' | 'host' | null>(null)

  const state = status.data?.state
  // A server with users (or with single sign-on only) has nothing to set up: the sign-in page.
  useEffect(() => {
    if (state === 'done' || state === 'sso' || outcome === 'done') navigate({ to: '/login', search: {}, replace: true })
  }, [state, outcome, navigate])

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    const errs = validateFirstAdmin(form)
    setErrors(errs)
    if (Object.keys(errs).length > 0) return
    setBusy(true)
    setError(null)
    try {
      await post('/api/auth/first-run', { ...form, email: form.email.trim(), name: form.name.trim() })
      qc.removeQueries({ queryKey: firstRunKey })
      await qc.invalidateQueries({ queryKey: ['me'] })
      // The normal onboarding from here: a new instance administrator with no workspace lands on the home page,
      // which offers to create one.
      navigate({ to: '/' })
    } catch (err) {
      const o = firstRunOutcome(err)
      if (o === 'error') setError(err)
      else setOutcome(o)
    } finally {
      setBusy(false)
    }
  }

  const screen: FirstRunScreen =
    outcome ??
    (isHostNotAllowed(status.error)
      ? 'host'
      : state === 'timed_out'
        ? 'timed_out'
        : state === 'done' || state === 'sso'
          ? 'done'
          : state === 'open'
            ? 'form'
            : 'loading')
  return (
    <FirstRunView
      screen={screen}
      closesAt={status.data?.closes_at}
      form={form}
      errors={errors}
      error={error ?? (status.isError && !isHostNotAllowed(status.error) ? status.error : null)}
      busy={busy}
      onChange={(f) => {
        setForm(f)
        if (Object.keys(errors).length > 0) setErrors(validateFirstAdmin(f))
      }}
      onSubmit={submit}
    />
  )
}
