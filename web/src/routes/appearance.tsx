import { useEffect, useMemo, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { AlertTriangle, RotateCcw, X } from 'lucide-react'
import { get, put } from '@/lib/api'
import { useWsApi } from '@/lib/ws'
import { can, useWorkspace } from '@/lib/session'
import type { Appearance, ThemeColors } from '@/lib/types'
import { OC_THEME, resolveTheme, themeInput, tokenNames, type ThemeMode, type TokenName } from '@/lib/theme'
import { useI18n } from '@/i18n'
import type { MessageKey } from '@/i18n/en'
import { PageHeader } from '@/components/shell'
import { Button } from '@/components/ui/button'
import { Field, Input } from '@/components/ui/field'
import { ErrorNote, Panel, PanelHeader, Segmented, Skeleton } from '@/components/ui/misc'
import { GatePreview, type PreviewLang } from '@/components/gate-preview'
import { SettingsTabs } from './settings'

const hexRe = /^#[0-9A-Fa-f]{6}$/
const fontRe = /^[\p{L}\p{N}][\p{L}\p{N} ._-]*$/u

/** The appearance as the server stores it: empty strings and empty modes dropped. */
function clean(a: Appearance): Appearance {
  const out: Appearance = {}
  for (const m of ['light', 'dark'] as const) {
    const c: ThemeColors = {}
    for (const k of tokenNames) {
      const v = a[m]?.[k]?.trim()
      if (v) c[k] = v.toUpperCase()
    }
    if (Object.keys(c).length) out[m] = c
  }
  if (a.corner_radius !== undefined) out.corner_radius = a.corner_radius
  const f = a.font_family?.trim()
  if (f) out.font_family = f
  return out
}

/** Settings → Appearance: the theme of the SDKs' consent screens, with a live preview. */
export function AppearancePage() {
  const { t } = useI18n()
  const { role, ws } = useWorkspace()
  const api = useWsApi()
  const qc = useQueryClient()
  const editable = can(role, 'publisher')
  const q = useQuery({ queryKey: ['appearance', api.slug], queryFn: () => get<{ appearance: Appearance }>(api.path('/appearance')) })
  const [form, setForm] = useState<Appearance>({})
  const [mode, setMode] = useState<ThemeMode>('light')
  const [lang, setLang] = useState<PreviewLang>(ws.default_language === 'tr' ? 'tr' : 'en')
  const [err, setErr] = useState<unknown>(null)
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    if (q.data) setForm(q.data.appearance)
  }, [q.data])

  const saved = q.data ? JSON.stringify(clean(q.data.appearance)) : ''
  const dirty = !!q.data && JSON.stringify(clean(form)) !== saved
  const colorErrors = new Set(
    (['light', 'dark'] as const).flatMap((m) => tokenNames.filter((k) => form[m]?.[k] && !hexRe.test(form[m]![k]!.trim())).map((k) => `${m}.${k}`)),
  )
  const fontError = !!form.font_family?.trim() && (form.font_family.trim().length > 100 || !fontRe.test(form.font_family.trim()))
  const valid = colorErrors.size === 0 && !fontError
  // The preview and the contrast checks use only valid values, like the server would store them.
  const effective = useMemo(() => {
    const c = clean(form)
    for (const m of ['light', 'dark'] as const)
      for (const k of tokenNames) if (c[m]?.[k] && !hexRe.test(c[m]![k]!)) delete c[m]![k]
    if (fontError) delete c.font_family
    return c
  }, [form, fontError])

  const setColor = (m: ThemeMode, k: TokenName, v: string) => setForm((f) => ({ ...f, [m]: { ...f[m], [k]: v } }))
  const save = async () => {
    setBusy(true)
    setErr(null)
    try {
      const r = await put<{ appearance: Appearance; changed: string[] }>(api.path('/appearance'), clean(form))
      qc.setQueryData(['appearance', api.slug], { appearance: r.appearance })
      await qc.invalidateQueries({ queryKey: ['me'] })
      toast.success(t('appearance.saved'))
    } catch (e) {
      setErr(e)
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="space-y-6">
      <PageHeader
        title={t('nav.settings')}
        description={t('appearance.description')}
        actions={
          editable && (
            <>
              <Button type="button" variant="ghost" disabled={!q.data || JSON.stringify(clean(form)) === '{}'} onClick={() => setForm({})}>
                <RotateCcw />
                {t('appearance.reset')}
              </Button>
              <Button type="button" variant="primary" loading={busy} disabled={!dirty || !valid} onClick={save}>
                {t('common.save')}
              </Button>
            </>
          )
        }
      />
      <SettingsTabs current="appearance" />
      <ErrorNote error={q.error} />
      <ErrorNote reveal error={err} />
      <div className="grid grid-cols-1 gap-6 xl:grid-cols-[minmax(0,1fr)_25rem]">
        <div className="min-w-0 space-y-6">
          {(['light', 'dark'] as const).map((m) => (
            <ModePanel
              key={m}
              mode={m}
              colors={form[m] ?? {}}
              effective={effective}
              errors={colorErrors}
              editable={editable && !!q.data}
              onChange={(k, v) => setColor(m, k, v)}
            />
          ))}
          <Panel>
            <PanelHeader title={t('appearance.shape')} />
            <div className="space-y-5 p-4">
              <Field label={t('appearance.radius')} hint={t('appearance.radiusHint')}>
                {(id) => (
                  <div className="flex flex-wrap items-center gap-3">
                    <input
                      id={id}
                      type="range"
                      min={0}
                      max={24}
                      step={1}
                      className="w-52 accent-[var(--ink)] touch:h-10 sm:w-64"
                      disabled={!editable || !q.data}
                      value={form.corner_radius ?? OC_THEME.cornerRadius}
                      onChange={(e) => setForm((f) => ({ ...f, corner_radius: Number(e.target.value) }))}
                    />
                    <span className="w-12 font-mono text-[13px] tabular-nums">{form.corner_radius ?? OC_THEME.cornerRadius}</span>
                    {form.corner_radius !== undefined && editable && (
                      <Button
                        type="button"
                        size="sm"
                        variant="ghost"
                        onClick={() =>
                          setForm((f) => {
                            const next = { ...f }
                            delete next.corner_radius
                            return next
                          })
                        }
                      >
                        {t('appearance.useDefault')}
                      </Button>
                    )}
                  </div>
                )}
              </Field>
              <Field label={t('appearance.font')} hint={t('appearance.fontHint')} error={fontError ? t('appearance.fontInvalid') : undefined}>
                {(id) => (
                  <Input
                    id={id}
                    className="max-w-sm"
                    maxLength={100}
                    placeholder={t('appearance.fontPlaceholder')}
                    disabled={!editable || !q.data}
                    aria-invalid={fontError || undefined}
                    value={form.font_family ?? ''}
                    onChange={(e) => setForm((f) => ({ ...f, font_family: e.target.value }))}
                  />
                )}
              </Field>
            </div>
          </Panel>
          <p className="text-[12.5px] text-muted">{t('appearance.precedence')}</p>
        </div>
        <Panel className="self-start xl:sticky xl:top-[calc(var(--band)+5rem)]">
          <PanelHeader title={t('appearance.preview')} description={t('appearance.previewHint')} />
          <div className="space-y-3 p-4">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <Segmented
                value={mode}
                onChange={setMode}
                options={[
                  { value: 'light', label: t('appearance.light') },
                  { value: 'dark', label: t('appearance.dark') },
                ]}
              />
              <Segmented
                value={lang}
                onChange={setLang}
                options={[
                  { value: 'en', label: 'EN' },
                  { value: 'tr', label: 'TR' },
                ]}
              />
            </div>
            {q.data ? (
              <GatePreview
                appearance={effective}
                mode={mode}
                lang={lang}
                initial="partial"
                requireScroll={false}
                height={640}
                label={t('appearance.preview')}
                docs={
                  lang === 'tr'
                    ? [
                        { title: 'Kullanım Koşulları', version: 3 },
                        { title: 'Aydınlatma Metni', version: 4, previous: 3 },
                        { title: 'Ticari elektronik ileti izni', version: 1, optional: true },
                      ]
                    : [
                        { title: 'Terms of Use', version: 3 },
                        { title: 'Privacy Notice', version: 4, previous: 3 },
                        { title: 'Marketing emails', version: 1, optional: true },
                      ]
                }
              />
            ) : (
              <Skeleton className="h-[640px]" />
            )}
          </div>
        </Panel>
      </div>
    </div>
  )
}

function ModePanel({
  mode,
  colors,
  effective,
  errors,
  editable,
  onChange,
}: {
  mode: ThemeMode
  colors: ThemeColors
  effective: Appearance
  errors: Set<string>
  editable: boolean
  onChange: (k: TokenName, v: string) => void
}) {
  const { t } = useI18n()
  const th = useMemo(() => resolveTheme(mode, themeInput(effective, mode)), [effective, mode])
  const failed = th.report.filter((c) => !c.ok)
  const name = (k: string) => t(`appearance.token.${k}` as MessageKey)
  return (
    <Panel>
      <PanelHeader title={mode === 'light' ? t('appearance.lightColors') : t('appearance.darkColors')} description={t('appearance.colorsHint')} />
      <div className="grid grid-cols-1 gap-x-6 gap-y-4 p-4 sm:grid-cols-2">
        {tokenNames.map((k) => {
          const set = colors[k] ?? ''
          const bad = errors.has(`${mode}.${k}`)
          // An accent foreground left unset follows the accent (white, Night or black), so show what it resolves to.
          const shown = hexRe.test(set.trim()) ? set.trim().toUpperCase() : th.tokens[k]
          return (
            <Field key={k} label={name(k)} error={bad ? t('appearance.colorInvalid') : undefined}>
              {(id) => (
                <div className="flex items-center gap-2">
                  <input
                    type="color"
                    aria-label={t('appearance.pick', { name: name(k) })}
                    className="h-9 w-10 shrink-0 touch:h-10 cursor-pointer rounded-md border border-rule-strong bg-sheet p-1 disabled:cursor-not-allowed"
                    disabled={!editable}
                    value={shown.toLowerCase()}
                    onChange={(e) => onChange(k, e.target.value.toUpperCase())}
                  />
                  <Input
                    id={id}
                    className="font-mono uppercase"
                    maxLength={7}
                    spellCheck={false}
                    placeholder={th.tokens[k]}
                    disabled={!editable}
                    aria-invalid={bad || undefined}
                    value={set}
                    onChange={(e) => onChange(k, e.target.value)}
                  />
                  {set && editable && (
                    <Button type="button" size="icon" variant="ghost" aria-label={t('appearance.clear', { name: name(k) })} onClick={() => onChange(k, '')}>
                      <X />
                    </Button>
                  )}
                </div>
              )}
            </Field>
          )
        })}
      </div>
      {failed.length > 0 && (
        <div className="border-t border-rule px-4 py-3" role="status">
          <p className="flex items-center gap-2 text-[13px] font-medium text-amber">
            <AlertTriangle className="size-4 shrink-0" />
            {t('appearance.contrastTitle')}
          </p>
          <ul className="mt-1.5 space-y-0.5 pl-6 text-[13px]">
            {failed.map((c) => (
              <li key={`${c.fg}-${c.bg}`}>
                {t('appearance.contrastLine', { fg: name(c.fg), bg: name(c.bg), ratio: c.ratio.toFixed(2), min: String(c.min) })}
              </li>
            ))}
          </ul>
          <p className="mt-1.5 pl-6 text-[12.5px] text-muted">{t('appearance.contrastNote')}</p>
        </div>
      )}
    </Panel>
  )
}
