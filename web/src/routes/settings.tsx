import { useEffect, useState, type FormEvent } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { Link } from '@tanstack/react-router'
import { Plus, X } from 'lucide-react'
import { patch } from '@/lib/api'
import { useWsApi } from '@/lib/ws'
import { can, useMe, useWorkspace } from '@/lib/session'
import type { Workspace } from '@/lib/types'
import { useI18n } from '@/i18n'
import { PageHeader } from '@/components/shell'
import { Button } from '@/components/ui/button'
import { Field, Input, Textarea } from '@/components/ui/field'
import { Select } from '@/components/ui/select'
import { LanguageLabel, LanguagePicker } from '@/components/ui/language-picker'
import { languageName } from '@/lib/languages'
import { cn } from '@/lib/utils'
import { Badge, ErrorNote, Mono, Panel, PanelHeader } from '@/components/ui/misc'

export function SettingsPage() {
  const { t, locale } = useI18n()
  const { ws, role } = useWorkspace()
  const providers = useMe().data?.translation_providers ?? []
  const api = useWsApi()
  const qc = useQueryClient()
  const editable = can(role, 'admin')
  const [name, setName] = useState(ws.name)
  const [langs, setLangs] = useState<string[]>([])
  const [def, setDef] = useState(ws.default_language)
  const [origins, setOrigins] = useState('')
  const [retain, setRetain] = useState<'forever' | 'days'>('forever')
  const [days, setDays] = useState('90')
  const [err, setErr] = useState<unknown>(null)
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    setName(ws.name)
    setDef(ws.default_language)
    setLangs([ws.default_language, ...ws.languages.filter((l) => l !== ws.default_language)])
    setOrigins(ws.allowed_origins.join('\n'))
    setRetain(ws.network_retention_days ? 'days' : 'forever')
    setDays(String(ws.network_retention_days ?? 90))
  }, [ws])

  const addLang = (l: string) => {
    if (!langs.includes(l)) setLangs([...langs, l])
  }

  const save = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setErr(null)
    try {
      await patch<{ workspace: Workspace }>(api.path('/settings'), {
        slug: ws.slug,
        name,
        default_language: def,
        languages: langs,
        allowed_origins: origins.split(/\s+/).filter(Boolean),
        network_retention_days: retain === 'days' ? Number(days) : null,
      })
      await qc.invalidateQueries({ queryKey: ['me'] })
      toast.success(t('settings.saved'))
    } catch (e) {
      setErr(e)
    } finally {
      setBusy(false)
    }
  }

  return (
    <form onSubmit={save} className="max-w-3xl space-y-6">
      <PageHeader
        title={t('nav.settings')}
        description={t('settings.description')}
        actions={
          editable && (
            <Button type="submit" variant="primary" loading={busy}>
              {t('common.save')}
            </Button>
          )
        }
      />
      <SettingsTabs current="general" />
      <ErrorNote reveal error={err} />
      <Panel>
        <PanelHeader title={t('settings.general')} />
        <div className="space-y-4 p-4">
          <Field label={t('settings.name')}>{(id) => <Input id={id} value={name} disabled={!editable} onChange={(e) => setName(e.target.value)} />}</Field>
          <p className="text-[13px] text-muted">
            {t('settings.slug')} <Mono>{ws.slug}</Mono>
          </p>
        </div>
      </Panel>

      <Panel>
        <PanelHeader title={t('settings.languages')} description={t('settings.languagesHint')} />
        <div className="space-y-4 p-4">
          <div className="flex flex-wrap gap-2">
            {langs.map((l) => (
              <span key={l} className={cn('inline-flex h-8 items-center gap-1.5 rounded-md border border-rule-strong pl-2.5 text-[13px]', l === def || !editable ? 'pr-2.5' : 'pr-1')}>
                <LanguageLabel code={l} />
                {l === def ? (
                  <Badge className="ml-0.5">{t('settings.default')}</Badge>
                ) : (
                  editable && (
                    <button
                      type="button"
                      aria-label={t('settings.removeLanguage', { lang: languageName(l, locale) })}
                      className="tap rounded p-0.5 text-muted hover:bg-wash hover:text-ink touch:px-3"
                      onClick={() => setLangs(langs.filter((x) => x !== l))}
                    >
                      <X className="size-3.5" />
                    </button>
                  )
                )}
              </span>
            ))}
            {editable && (
              <LanguagePicker exclude={langs} onChange={addLang}>
                <Button type="button" size="sm" variant="ghost" className="border border-dashed border-rule-strong">
                  <Plus />
                  {t('settings.addLanguage')}
                </Button>
              </LanguagePicker>
            )}
          </div>
          <Field label={t('settings.defaultLanguage')} hint={t('settings.defaultLanguageHint')}>
            {(id) => (
              <Select
                id={id}
                className="max-w-64"
                value={def}
                disabled={!editable}
                onChange={setDef}
                options={langs.map((l) => ({ value: l, label: <LanguageLabel code={l} /> }))}
              />
            )}
          </Field>
        </div>
      </Panel>

      <Panel>
        <PanelHeader title={t('settings.origins')} description={t('settings.originsHint')} />
        <div className="p-4">
          <Textarea
            aria-label={t('settings.origins')}
            className="font-mono text-[13px]"
            rows={4}
            placeholder={'https://app.example.com\nhttps://www.example.com'}
            disabled={!editable}
            value={origins}
            onChange={(e) => setOrigins(e.target.value)}
          />
        </div>
      </Panel>

      <Panel>
        <PanelHeader title={t('settings.retention')} description={t('settings.retentionHint')} />
        <div className="space-y-3 p-4 text-[13.5px]">
          <label className="flex items-center gap-2 touch:min-h-10">
            <input type="radio" name="retain" className="accent-[var(--ink)]" checked={retain === 'forever'} disabled={!editable} onChange={() => setRetain('forever')} />
            {t('settings.retainForever')}
          </label>
          <label className="flex flex-wrap items-center gap-2 touch:min-h-10">
            <input type="radio" name="retain" className="accent-[var(--ink)]" checked={retain === 'days'} disabled={!editable} onChange={() => setRetain('days')} />
            {t('settings.retainFor')}
            <Input type="number" min={1} max={3650} className="h-8 w-24" value={days} disabled={!editable || retain !== 'days'} onChange={(e) => setDays(e.target.value)} />
            {t('settings.days')}
          </label>
          <p className="text-[12.5px] text-muted">{t('settings.retentionNote')}</p>
        </div>
      </Panel>

      <Panel>
        <PanelHeader title={t('translate.settingsTitle')} description={t('translate.settingsHint')} />
        <div className="space-y-2 p-4 text-[13.5px]">
          <p className="flex items-center gap-2">
            {ws.ai_translation ? <Badge tone="seal">{t('translate.settingsOn')}</Badge> : <Badge>{t('translate.settingsOff')}</Badge>}
            {ws.ai_translation && providers.length === 0 && <span className="text-[12.5px] text-amber">{t('translate.settingsNoProvider')}</span>}
          </p>
          <p className="text-[12.5px] text-muted">{t('translate.settingsWho')}</p>
        </div>
      </Panel>
    </form>
  )
}

/** The tabs of the settings pages. */
export function SettingsTabs({ current }: { current: 'general' | 'appearance' }) {
  const { t } = useI18n()
  const { ws } = useWorkspace()
  const tab = (id: 'general' | 'appearance', to: string, label: string) => (
    <Link
      to={to}
      params={{ ws: ws.slug }}
      aria-current={current === id ? 'page' : undefined}
      className={cn(
        '-mb-px border-b-2 px-1 pb-2 text-[13.5px] font-medium touch:pt-2.5',
        current === id ? 'border-ink text-ink' : 'border-transparent text-muted hover:text-ink',
      )}
    >
      {label}
    </Link>
  )
  return (
    <nav aria-label={t('nav.settings')} className="flex gap-5 border-b border-rule">
      {tab('general', '/w/$ws/settings', t('settings.general'))}
      {tab('appearance', '/w/$ws/settings/appearance', t('appearance.title'))}
    </nav>
  )
}
