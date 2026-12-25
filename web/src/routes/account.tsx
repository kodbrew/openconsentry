import { useState, type FormEvent } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { patch, post } from '@/lib/api'
import { useMe } from '@/lib/session'
import { useI18n } from '@/i18n'
import { PageHeader } from '@/components/shell'
import { Button } from '@/components/ui/button'
import { Field, Input } from '@/components/ui/field'
import { Badge, ErrorNote, Panel, PanelHeader } from '@/components/ui/misc'

export function AccountPage() {
  const { t, dateTime } = useI18n()
  const me = useMe().data!
  const qc = useQueryClient()
  const [name, setName] = useState(me.user.name)
  const [cur, setCur] = useState('')
  const [next, setNext] = useState('')
  const [err, setErr] = useState<unknown>(null)
  const [busy, setBusy] = useState(false)

  const saveName = async (e: FormEvent) => {
    e.preventDefault()
    await patch('/api/me', { name })
    await qc.invalidateQueries({ queryKey: ['me'] })
    toast.success(t('account.saved'))
  }
  const savePw = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setErr(null)
    try {
      await post('/api/me/password', { current: cur, new: next })
      setCur('')
      setNext('')
      toast.success(t('account.passwordChanged'))
    } catch (e) {
      setErr(e)
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="max-w-2xl space-y-6">
      <PageHeader title={t('account.title')} description={me.user.email} />
      <Panel>
        <PanelHeader title={t('account.profile')} />
        <form onSubmit={saveName} className="space-y-4 p-4">
          <Field label={t('account.name')}>{(id) => <Input id={id} value={name} onChange={(e) => setName(e.target.value)} />}</Field>
          <div className="flex flex-wrap gap-2 text-[13px] text-muted">
            {me.user.is_superadmin && <Badge tone="ink">{t('account.superadmin')}</Badge>}
            {me.user.sso && <Badge>{t('account.sso')}</Badge>}
            <span>{t('account.lastLogin', { when: dateTime(me.user.last_login_at) })}</span>
          </div>
          <Button type="submit" variant="primary">
            {t('common.save')}
          </Button>
        </form>
      </Panel>
      {me.local_auth && !me.user.sso && (
        <Panel>
          <PanelHeader title={t('account.password')} description={t('account.passwordHint')} />
          <form onSubmit={savePw} className="space-y-4 p-4">
            <ErrorNote reveal error={err} />
            <Field label={t('account.currentPassword')}>
              {(id) => <Input id={id} type="password" autoComplete="current-password" required value={cur} onChange={(e) => setCur(e.target.value)} />}
            </Field>
            <Field label={t('account.newPassword')} hint={t('setup.passwordHint')}>
              {(id) => (
                <Input id={id} type="password" autoComplete="new-password" minLength={12} required value={next} onChange={(e) => setNext(e.target.value)} />
              )}
            </Field>
            <Button type="submit" variant="primary" loading={busy}>
              {t('account.changePassword')}
            </Button>
          </form>
        </Panel>
      )}
    </div>
  )
}
