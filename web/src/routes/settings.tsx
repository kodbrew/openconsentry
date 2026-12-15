import { useEffect, useState, type FormEvent } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { X } from 'lucide-react'
import { patch } from '@/lib/api'
import { useWsApi } from '@/lib/ws'
import { can, useWorkspace } from '@/lib/session'
import type { Workspace } from '@/lib/types'
import { useI18n } from '@/i18n'
import { PageHeader } from '@/components/shell'
import { Button } from '@/components/ui/button'
import { Field, Input, NativeSelect, Textarea } from '@/components/ui/field'
import { ErrorNote, Mono, Panel, PanelHeader } from '@/components/ui/misc'

export function SettingsPage() {
  const { t } = useI18n()
  const { ws, role } = useWorkspace()
  const api = useWsApi()
  const qc = useQueryClient()
  const editable = can(role, 'admin')
  const [name, setName] = useState(ws.name)
  const [langs, setLangs] = useState<string[]>([])
  const [def, setDef] = useState(ws.default_language)
  const [newLang, setNewLang] = useState('')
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

  const addLang = () => {
    const l = newLang.trim().toLowerCase()
    if (/^[a-z]{2}$/.test(l) && !langs.includes(l)) setLangs([...langs, l])
    setNewLang('')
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
      <ErrorNote error={err} />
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
              <span key={l} className="inline-flex h-8 items-center gap-1.5 rounded-md border border-rule-strong pr-1 pl-2.5 font-mono text-[13px] uppercase">
                {l}
                {l === def ? (
                  <span className="px-1 font-sans text-[11.5px] text-muted normal-case">{t('settings.default')}</span>
                ) : (
                  editable && (
                    <button type="button" aria-label={t('common.remove')} className="rounded p-0.5 text-muted hover:bg-wash hover:text-ink" onClick={() => setLangs(langs.filter((x) => x !== l))}>
                      <X className="size-3.5" />
                    </button>
                  )
                )}
              </span>
            ))}
            {editable && (
              <span className="inline-flex gap-1">
                <Input
                  aria-label={t('settings.addLanguage')}
                  placeholder="de"
                  maxLength={2}
                  className="h-8 w-16 font-mono"
                  value={newLang}
                  onChange={(e) => setNewLang(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter') {
                      e.preventDefault()
                      addLang()
                    }
                  }}
                />
                <Button type="button" size="sm" onClick={addLang}>
                  {t('settings.addLanguage')}
                </Button>
              </span>
            )}
          </div>
          <Field label={t('settings.defaultLanguage')} hint={t('settings.defaultLanguageHint')}>
            {(id) => (
              <NativeSelect id={id} className="w-32" value={def} disabled={!editable} onChange={(e) => setDef(e.target.value)}>
                {langs.map((l) => (
                  <option key={l} value={l}>
                    {l.toUpperCase()}
                  </option>
                ))}
              </NativeSelect>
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
          <label className="flex items-center gap-2">
            <input type="radio" name="retain" className="accent-[var(--ink)]" checked={retain === 'forever'} disabled={!editable} onChange={() => setRetain('forever')} />
            {t('settings.retainForever')}
          </label>
          <label className="flex flex-wrap items-center gap-2">
            <input type="radio" name="retain" className="accent-[var(--ink)]" checked={retain === 'days'} disabled={!editable} onChange={() => setRetain('days')} />
            {t('settings.retainFor')}
            <Input type="number" min={1} max={3650} className="h-8 w-24" value={days} disabled={!editable || retain !== 'days'} onChange={(e) => setDays(e.target.value)} />
            {t('settings.days')}
          </label>
          <p className="text-[12.5px] text-muted">{t('settings.retentionNote')}</p>
        </div>
      </Panel>
    </form>
  )
}
