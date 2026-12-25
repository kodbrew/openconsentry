import { useEffect, useRef, useState, type ReactNode } from 'react'
import { Dialog as D } from 'radix-ui'
import { AlertTriangle, Braces, ChevronDown, Lock, Plus, Trash2, X } from 'lucide-react'
import { useI18n } from '@/i18n'
import { cn } from '@/lib/utils'
import { languageName } from '@/lib/languages'
import {
  CURRENCIES,
  emptyItem,
  mapServerError,
  missingLabels,
  PH_LANGS,
  PH_TYPES,
  phLabel,
  toDeclaration,
  toForm,
  usedNames,
  validateItems,
  type Declaration,
  type FieldErrors,
  type ItemForm,
  type PhError,
  type PhItem,
  type PhLang,
  type PhType,
} from '@/lib/placeholders'
import { Button } from '@/components/ui/button'
import { Field, Input } from '@/components/ui/field'
import { Select } from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { Badge, Panel, PanelHeader, Segmented, Tip } from '@/components/ui/misc'

/** A placeholder message in the panel's language. */
export function PhMessage({ error }: { error: PhError }) {
  return <>{phText(error, useI18n())}</>
}

export function phText(error: PhError, { t, locale, number }: Pick<ReturnType<typeof useI18n>, 't' | 'locale' | 'number'>) {
  if ('text' in error) return error.text
  const vars = Object.fromEntries(Object.entries(error.vars ?? {}).map(([k, v]) => [k, typeof v === 'number' ? number(v) : v]))
  if (typeof vars.lang === 'string' && vars.lang) vars.lang = languageName(vars.lang, locale)
  return t(error.key, vars)
}

/** The languages whose text uses {{name}}. */
export function usedIn(contents: Record<string, string>, name: string) {
  return Object.entries(contents)
    .filter(([, html]) => usedNames(html).includes(name))
    .map(([l]) => l)
}

function TypeBadges({ item }: { item: PhItem }) {
  const { t } = useI18n()
  return (
    <span className="flex flex-wrap items-center gap-1">
      <Badge>{t(`ph.type.${item.type}`)}</Badge>
      {!item.required && <Badge>{t('ph.optional')}</Badge>}
      {item.personal && <Badge tone="amber">{t('ph.personal')}</Badge>}
    </span>
  )
}

/**
 * The variables of the selected version, in the side column. A draft's can be
 * edited (in the sheet); a published version's are shown, frozen.
 */
export function VariablesCard({
  declaration,
  readOnly,
  frozen,
  error,
  onOpen,
}: {
  declaration: Declaration | null
  readOnly: boolean
  /** A published version: the declaration can never change. */
  frozen?: boolean
  /** A save error about one of the variables, by name. */
  error?: { name: string; error: PhError } | null
  onOpen: (add?: boolean) => void
}) {
  const { t, locale } = useI18n()
  const items = declaration?.items ?? []
  const errName = error?.name
  // The label readers see is the main line; the key is shown under it in
  // mono. Without a label in the panel's language any other label is used,
  // and without labels the key alone is the main line.
  const labelOf = (it: (typeof items)[number]) =>
    it.labels?.[locale as keyof NonNullable<typeof it.labels>] || Object.values(it.labels ?? {}).find((l) => !!l) || ''
  return (
    <Panel>
      <PanelHeader
        title={
          <span className="inline-flex items-center gap-1.5">
            <Braces className="size-3.5 text-muted" />
            {t('ph.title')}
            {items.length > 0 && <span className="font-normal text-muted tabular-nums">{items.length}</span>}
          </span>
        }
        actions={
          (items.length > 0 || !readOnly) && (
            <Button size="sm" variant="ghost" className="-my-1 h-7" onClick={() => onOpen()}>
              {readOnly ? t('ph.view') : t('ph.edit')}
            </Button>
          )
        }
      />
      {items.length === 0 ? (
        <div className="space-y-2.5 px-4 py-3">
          <p className="text-[12.5px] text-muted">{readOnly ? t('ph.noneReadOnly') : t('ph.noneHint')}</p>
          {!readOnly && (
            <Button size="sm" onClick={() => onOpen(true)}>
              <Plus />
              {t('ph.add')}
            </Button>
          )}
        </div>
      ) : (
        <ul className="divide-y divide-rule">
          {items.map((it) => (
            <li key={it.name} className="px-4 py-2">
              <button type="button" className="block w-full text-left" onClick={() => onOpen()}>
                <span className="flex items-center gap-1.5">
                  {labelOf(it) ? (
                    <span className="truncate text-[13px] font-medium text-ink">{labelOf(it)}</span>
                  ) : (
                    <span className="truncate font-mono text-[12.5px] text-ink">{it.name}</span>
                  )}
                  {errName === it.name && <AlertTriangle className="size-3.5 shrink-0 text-rose" aria-label={t('ph.hasError')} />}
                </span>
                {labelOf(it) && <span className="mt-0.5 block truncate font-mono text-[11.5px] text-muted">{it.name}</span>}
                <span className="mt-1 block">
                  <TypeBadges item={it} />
                </span>
              </button>
              {errName === it.name && error && (
                <p className="mt-1 text-[12px] text-rose">
                  <PhMessage error={error.error} />
                </p>
              )}
            </li>
          ))}
        </ul>
      )}
      {frozen && items.length > 0 && (
        <p className="flex items-center gap-1.5 border-t border-rule px-4 py-2 text-[12px] text-muted">
          <Lock className="size-3" />
          {t('ph.frozen')}
        </p>
      )}
    </Panel>
  )
}

/**
 * The side sheet where a draft's variables are declared: name, type,
 * required, personal, the type's rules and an example value for previews.
 * Changes are checked here first and saved with the draft on Apply; a
 * refusal from the server is shown at the variable and field it is about.
 */
export function VariablesSheet({
  open,
  onOpenChange,
  declaration,
  readOnly,
  frozen,
  langs,
  contents,
  saveError,
  saving,
  addName,
  onApply,
}: {
  open: boolean
  onOpenChange: (o: boolean) => void
  declaration: Declaration | null
  readOnly: boolean
  frozen?: boolean
  /** The workspace's languages, default first. */
  langs: string[]
  /** The draft's text per language, to tell which variables are in use. */
  contents: Record<string, string>
  /** The last save's error, when it was about placeholders. */
  saveError?: unknown
  /** A save is pending or running. */
  saving?: boolean
  /** Open with a new variable; a string fills in its name. */
  addName?: string | boolean
  /** Saves the declaration; names are the variables added in this sitting. */
  onApply: (d: Declaration, added: string[]) => void
}) {
  const { t } = useI18n()
  const [forms, setForms] = useState<ItemForm[]>([])
  const [openIds, setOpenIds] = useState<Set<string>>(new Set())
  const [checked, setChecked] = useState(false)
  const [applied, setApplied] = useState(false)
  const original = useRef<Set<string>>(new Set())

  // Each time the sheet opens it starts from the saved declaration.
  useEffect(() => {
    if (!open) return
    const fs = (declaration?.items ?? []).map(toForm)
    original.current = new Set(fs.map((f) => f.name))
    const ids = new Set<string>()
    if (addName && !readOnly) {
      const f = emptyItem()
      if (typeof addName === 'string') f.name = addName
      fs.push(f)
      ids.add(f.id)
    }
    setForms(fs)
    setOpenIds(ids)
    setChecked(false)
    setApplied(false)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open])

  const errors = checked ? validateItems(forms) : {}
  const server = applied ? mapServerError(saveError, forms) : null
  // Close once the applied declaration is saved.
  useEffect(() => {
    if (applied && !saving && !saveError) onOpenChange(false)
  }, [applied, saving, saveError, onOpenChange])
  // A refused variable opens, so its field is visible.
  useEffect(() => {
    if (server?.id) setOpenIds((s) => (s.has(server.id!) ? s : new Set(s).add(server.id!)))
  }, [server?.id])

  const update = (id: string, f: ItemForm) => setForms((fs) => fs.map((x) => (x.id === id ? f : x)))
  const remove = (id: string) => setForms((fs) => fs.filter((x) => x.id !== id))
  const add = () => {
    const f = emptyItem()
    setForms((fs) => [...fs, f])
    setOpenIds((s) => new Set(s).add(f.id))
  }
  const apply = () => {
    setChecked(true)
    const errs = validateItems(forms)
    if (Object.keys(errs).length > 0) {
      setOpenIds((s) => new Set([...s, ...Object.keys(errs).filter(Boolean)]))
      return
    }
    setApplied(true)
    onApply(toDeclaration(forms, langs), forms.map((f) => f.name.trim()).filter((n) => !original.current.has(n)))
  }
  const noLabels = missingLabels(forms, langs)
  const failed = applied && !!saveError && !server ? { text: saveError instanceof Error ? saveError.message : String(saveError) } : undefined
  const listError = errors['']?.items ?? (server && !server.id ? server.error : failed)

  return (
    <D.Root open={open} onOpenChange={onOpenChange}>
      <D.Portal>
        <D.Overlay className="fixed inset-0 z-40 bg-ink/30 backdrop-blur-[1px]" />
        <D.Content
          className="fixed inset-y-0 right-0 z-50 flex w-full max-w-[36rem] flex-col border-l border-rule bg-sheet shadow-[0_24px_60px_-20px_rgb(14_18_34/0.35)] short:overflow-y-auto"
          aria-describedby={undefined}
        >
          <div className="flex items-start justify-between gap-4 border-b border-rule px-5 py-4">
            <div>
              <D.Title className="flex items-center gap-2 text-[15px] font-semibold">
                <Braces className="size-4 text-muted" />
                {t('ph.title')}
              </D.Title>
              <p className="mt-1 text-[13px] text-muted">{frozen ? t('ph.frozenHint') : t('ph.sheetHint')}</p>
            </div>
            <D.Close className="rounded p-1 text-muted hover:bg-wash hover:text-ink touch:-m-2 touch:p-3" aria-label={t('common.close')}>
              <X className="size-4" />
            </D.Close>
          </div>

          <div className="flex-1 space-y-3 overflow-y-auto px-5 py-4 short:flex-none short:overflow-visible">
            {listError && (
              <p role="alert" className="rounded-md border border-rose/30 bg-rose-wash px-3 py-2 text-[13px] text-rose">
                <PhMessage error={listError} />
              </p>
            )}
            {forms.length === 0 && <p className="py-6 text-center text-[13px] text-muted">{readOnly ? t('ph.noneReadOnly') : t('ph.noneHint')}</p>}
            {forms.map((f) => {
              const used = usedIn(contents, f.name.trim())
              const fieldErrors: FieldErrors = { ...errors[f.id] }
              if (server?.id === f.id) fieldErrors[server.field] = server.error
              return (
                <ItemCard
                  key={f.id}
                  form={f}
                  open={openIds.has(f.id)}
                  onToggle={() =>
                    setOpenIds((s) => {
                      const n = new Set(s)
                      if (n.has(f.id)) n.delete(f.id)
                      else n.add(f.id)
                      return n
                    })
                  }
                  errors={fieldErrors}
                  readOnly={readOnly}
                  locked={readOnly || (original.current.has(f.name) && used.length > 0)}
                  used={used}
                  langs={langs}
                  onChange={(n) => update(f.id, n)}
                  onRemove={() => remove(f.id)}
                />
              )
            })}
            {noLabels.length > 0 && !readOnly && (
              <p className="flex gap-2 rounded-md border border-amber/30 bg-amber-wash px-3 py-2 text-[12.5px] text-amber">
                <AlertTriangle className="mt-0.5 size-3.5 shrink-0" />
                {t('ph.labelsMissing', { names: [...new Set(noLabels.map((m) => m.name))].join(', ') })}
              </p>
            )}
            {!readOnly && <p className="text-[12px] text-muted">{t('ph.languagesNote')}</p>}
          </div>

          {!readOnly && (
            <div className="flex flex-wrap items-center justify-between gap-2 border-t border-rule px-5 py-3">
              <Button size="sm" onClick={add}>
                <Plus />
                {t('ph.add')}
              </Button>
              <span className="flex gap-2">
                <Button size="sm" variant="ghost" onClick={() => onOpenChange(false)}>
                  {t('common.cancel')}
                </Button>
                <Button size="sm" variant="primary" loading={applied && saving} onClick={apply}>
                  {t('ph.apply')}
                </Button>
              </span>
            </div>
          )}
        </D.Content>
      </D.Portal>
    </D.Root>
  )
}

function FieldError({ error }: { error?: PhError }) {
  if (!error) return null
  return (
    <span className="text-rose">
      <PhMessage error={error} />
    </span>
  )
}

export function ItemCard({
  form: f,
  open,
  onToggle,
  errors,
  readOnly,
  locked,
  used,
  langs = PH_LANGS,
  onChange,
  onRemove,
}: {
  form: ItemForm
  open: boolean
  onToggle: () => void
  errors: FieldErrors
  readOnly: boolean
  /** The name cannot change and the variable cannot be removed: the text uses it. */
  locked: boolean
  used: string[]
  /** The workspace's languages: a label input for each one variables are written in. */
  langs?: readonly string[]
  onChange: (f: ItemForm) => void
  onRemove: () => void
}) {
  const { t, locale } = useI18n()
  const labelLangs = langs.filter((l): l is PhLang => (PH_LANGS as string[]).includes(l))
  // A label in a language the workspace no longer has: there is no input for it.
  const strayLabel = Object.entries(errors).find(([k]) => k.startsWith('labels.') && !(labelLangs as string[]).includes(k.slice(7)))?.[1]
  const set = (p: Partial<ItemForm>) => onChange({ ...f, ...p })
  const bad = Object.keys(errors).length > 0
  const usedNote = used.length > 0 ? t('ph.usedIn', { langs: used.map((l) => languageName(l, locale)).join(', ') }) : t('ph.unused')
  return (
    <div className={cn('rounded-lg border bg-sheet', bad ? 'border-rose/50' : 'border-rule')} data-variable={f.name}>
      <button type="button" onClick={onToggle} aria-expanded={open} className="flex w-full items-center gap-2 px-3.5 py-2.5 text-left max-sm:flex-wrap">
        <ChevronDown className={cn('size-4 shrink-0 text-muted transition-transform', !open && '-rotate-90')} />
        <span className={cn('min-w-0 truncate font-mono text-[13px] max-sm:flex-1 max-sm:basis-40', !f.name && 'text-muted')}>{f.name || t('ph.unnamed')}</span>
        {bad && <AlertTriangle className="size-3.5 shrink-0 text-rose" aria-label={t('ph.hasError')} />}
        <span className="ml-auto shrink-0">
          <TypeBadges item={{ name: f.name, type: f.type, required: f.required, personal: f.personal }} />
        </span>
      </button>
      {!open && bad && (
        <p className="-mt-1 px-3.5 pb-2.5 pl-9 text-[12.5px]">
          <FieldError error={Object.values(errors)[0]} />
        </p>
      )}
      {open && (
        <div className="space-y-4 border-t border-rule px-3.5 py-3.5">
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-[minmax(0,1fr)_10rem]">
            <Field label={t('ph.name')} error={errors.name && <FieldError error={errors.name} />} hint={locked && !readOnly ? t('ph.nameLocked') : t('ph.nameHint')}>
              {(id) => (
                <Input
                  id={id}
                  value={f.name}
                  disabled={locked}
                  aria-invalid={!!errors.name || undefined}
                  className="font-mono"
                  placeholder="price"
                  autoComplete="off"
                  spellCheck={false}
                  onChange={(e) => set({ name: e.target.value })}
                />
              )}
            </Field>
            <Field label={t('ph.typeLabel')} error={errors.type && <FieldError error={errors.type} />}>
              {(id) => (
                <Select<PhType>
                  id={id}
                  value={f.type}
                  disabled={readOnly}
                  onChange={(type) => set({ type, example: '' })}
                  options={PH_TYPES.map((v) => ({ value: v, label: t(`ph.type.${v}`), hint: t(`ph.typeHint.${v}`) }))}
                />
              )}
            </Field>
          </div>

          <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
            <SwitchRow label={t('ph.required')} hint={t('ph.requiredHint')} checked={f.required} disabled={readOnly} onChange={(required) => set({ required })} />
            <SwitchRow label={t('ph.personal')} hint={t('ph.personalHint')} checked={f.personal} disabled={readOnly} onChange={(personal) => set({ personal })} />
          </div>

          {labelLangs.length > 0 && (
            <div className="space-y-1.5">
              <p className="text-[13px] font-medium">{t('ph.labels')}</p>
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                {labelLangs.map((l) => {
                  const err = errors[`labels.${l}`]
                  return (
                    <Field key={l} label={languageName(l, locale)} error={err && <FieldError error={err} />}>
                      {(id) => (
                        <Input
                          id={id}
                          lang={l}
                          value={f.labels[l]}
                          disabled={readOnly}
                          aria-invalid={!!err || undefined}
                          placeholder={f.name.trim() || undefined}
                          autoComplete="off"
                          onChange={(e) => set({ labels: { ...f.labels, [l]: e.target.value } })}
                        />
                      )}
                    </Field>
                  )
                })}
              </div>
              {strayLabel ? (
                <p className="text-[13px]">
                  <FieldError error={strayLabel} />
                </p>
              ) : (
                <p className="text-[12px] text-muted">{t('ph.labelsHint', { name: f.name.trim() || 'name' })}</p>
              )}
            </div>
          )}

          {f.type === 'text' && (
            <Field label={t('ph.maxLength')} error={errors.max_length && <FieldError error={errors.max_length} />} className="max-w-48">
              {(id) => (
                <Input
                  id={id}
                  inputMode="numeric"
                  value={f.maxLength}
                  disabled={readOnly}
                  aria-invalid={!!errors.max_length || undefined}
                  onChange={(e) => set({ maxLength: e.target.value })}
                />
              )}
            </Field>
          )}
          {f.type === 'money' && (
            <div className="space-y-1.5">
              <p className="text-[13px] font-medium">{t('ph.currencies')}</p>
              <div className="flex flex-wrap gap-1" role="group" aria-label={t('ph.currencies')}>
                {CURRENCIES.map((c) => {
                  const on = f.currencies.includes(c)
                  return (
                    <button
                      key={c}
                      type="button"
                      aria-pressed={on}
                      disabled={readOnly}
                      onClick={() => {
                        const currencies = on ? f.currencies.filter((x) => x !== c) : [...f.currencies, c]
                        set({ currencies, exampleCurrency: currencies.includes(f.exampleCurrency) ? f.exampleCurrency : (currencies[0] ?? '') })
                      }}
                      className={cn(
                        'h-7 rounded border px-2 font-mono text-[12px] disabled:opacity-60 touch:h-10',
                        on ? 'border-ink bg-ink text-paper' : 'border-rule-strong text-ink-2 hover:bg-wash',
                      )}
                    >
                      {c}
                    </button>
                  )
                })}
              </div>
              <p className="text-[13px]">
                {errors.currencies ? <FieldError error={errors.currencies} /> : <span className="text-muted">{t('ph.currenciesHint')}</span>}
              </p>
            </div>
          )}
          {f.type === 'date' && (
            <div className="space-y-1.5">
              <p className="text-[13px] font-medium">{t('ph.display')}</p>
              {readOnly ? (
                <p className="text-[13px]">{f.display === 'iso' ? '2026-12-10' : t('ph.displayLongExample')}</p>
              ) : (
                <Segmented
                  value={f.display}
                  onChange={(display) => set({ display })}
                  options={[
                    { value: 'long', label: t('ph.displayLongExample') },
                    { value: 'iso', label: '2026-12-10' },
                  ]}
                />
              )}
            </div>
          )}
          {f.type === 'enum' && <OptionsEditor form={f} errors={errors} readOnly={readOnly} onChange={(options) => set({ options })} />}

          <ExampleField form={f} error={errors.example} readOnly={readOnly} onChange={set} />

          <div className="flex flex-wrap items-center justify-between gap-2 border-t border-rule pt-3 text-[12px] text-muted">
            <span>{usedNote}</span>
            {!readOnly &&
              (locked ? (
                <Tip tap content={t('ph.removeLocked')}>
                  <span>
                    <Button size="sm" variant="ghost" disabled>
                      <Trash2 />
                      {t('ph.remove')}
                    </Button>
                  </span>
                </Tip>
              ) : (
                <Button size="sm" variant="ghost" className="text-rose hover:text-rose" onClick={onRemove}>
                  <Trash2 />
                  {t('ph.remove')}
                </Button>
              ))}
          </div>
        </div>
      )}
    </div>
  )
}

function SwitchRow({ label, hint, checked, disabled, onChange }: { label: string; hint: string; checked: boolean; disabled: boolean; onChange: (v: boolean) => void }) {
  return (
    <label className="flex items-start gap-2.5 rounded-md border border-rule px-3 py-2">
      <Switch checked={checked} disabled={disabled} onCheckedChange={onChange} className="mt-0.5" />
      <span>
        <span className="block text-[13px] font-medium">{label}</span>
        <span className="block text-[12px] text-muted">{hint}</span>
      </span>
    </label>
  )
}

function OptionsEditor({
  form: f,
  errors,
  readOnly,
  onChange,
}: {
  form: ItemForm
  errors: FieldErrors
  readOnly: boolean
  onChange: (o: ItemForm['options']) => void
}) {
  const { t } = useI18n()
  const set = (j: number, p: Partial<ItemForm['options'][number]>) => onChange(f.options.map((o, i) => (i === j ? { ...o, ...p } : o)))
  return (
    <div className="space-y-1.5">
      <p className="text-[13px] font-medium">{t('ph.options')}</p>
      <div className="space-y-2">
        <div className="hidden grid-cols-[8rem_minmax(0,1fr)_minmax(0,1fr)_2rem] gap-2 text-[12px] text-muted sm:grid">
          <span>{t('ph.optionKey')}</span>
          <span>{t('ph.labelIn', { lang: 'Türkçe' })}</span>
          <span>{t('ph.labelIn', { lang: 'English' })}</span>
        </div>
        {f.options.map((o, j) => {
          const keyErr = errors[`options.${j}.key`]
          const labelErr = errors[`options.${j}.labels`]
          return (
            <div key={o.id} className="rounded-md bg-wash/60 p-1.5 sm:bg-transparent sm:p-0">
              <div className="grid grid-cols-[minmax(0,1fr)_minmax(0,1fr)_2.5rem] gap-2 sm:grid-cols-[8rem_minmax(0,1fr)_minmax(0,1fr)_2rem]">
                <Input
                  aria-label={t('ph.optionKey')}
                  value={o.key}
                  disabled={readOnly}
                  aria-invalid={!!keyErr || undefined}
                  placeholder="month_3"
                  className={cn('h-8 font-mono text-[12.5px] sm:col-span-1', readOnly ? 'col-span-3' : 'col-span-2')}
                  spellCheck={false}
                  onChange={(e) => set(j, { key: e.target.value })}
                />
                <Input
                  aria-label={t('ph.labelIn', { lang: 'Türkçe' })}
                  lang="tr"
                  value={o.tr}
                  disabled={readOnly}
                  aria-invalid={!!labelErr || undefined}
                  placeholder="Türkçe"
                  className="order-3 h-8 text-[13px] sm:order-none"
                  onChange={(e) => set(j, { tr: e.target.value })}
                />
                <Input
                  aria-label={t('ph.labelIn', { lang: 'English' })}
                  lang="en"
                  value={o.en}
                  disabled={readOnly}
                  aria-invalid={!!labelErr || undefined}
                  placeholder="English"
                  className="order-4 h-8 text-[13px] sm:order-none"
                  onChange={(e) => set(j, { en: e.target.value })}
                />
                {!readOnly && (
                  <button
                    type="button"
                    aria-label={t('ph.removeOption')}
                    disabled={f.options.length === 1}
                    onClick={() => onChange(f.options.filter((_, i) => i !== j))}
                    className="order-2 grid h-8 touch:h-10 place-items-center rounded text-muted hover:bg-wash hover:text-rose disabled:opacity-40 sm:order-none"
                  >
                    <Trash2 className="size-3.5" />
                  </button>
                )}
              </div>
              {(keyErr || labelErr) && (
                <p className="mt-1 text-[12.5px]">
                  <FieldError error={keyErr ?? labelErr} />
                </p>
              )}
            </div>
          )
        })}
      </div>
      {errors.options && (
        <p className="text-[13px]">
          <FieldError error={errors.options} />
        </p>
      )}
      {!readOnly && (
        <Button size="sm" variant="ghost" onClick={() => onChange([...f.options, { id: `${f.id}-${f.options.length}-${Date.now()}`, key: '', tr: '', en: '' }])}>
          <Plus />
          {t('ph.addOption')}
        </Button>
      )}
    </div>
  )
}

function ExampleField({ form: f, error, readOnly, onChange }: { form: ItemForm; error?: PhError; readOnly: boolean; onChange: (p: Partial<ItemForm>) => void }) {
  const { t } = useI18n()
  const hint = f.personal ? t('ph.exampleHintPersonal') : f.required ? t('ph.exampleHintRequired') : t('ph.exampleHint')
  let control: (id: string) => ReactNode
  switch (f.type) {
    case 'money':
      control = (id) => (
        <div className="flex gap-2">
          <Input
            id={id}
            inputMode="decimal"
            value={f.example}
            disabled={readOnly}
            aria-invalid={!!error || undefined}
            placeholder="149.90"
            className="max-w-40"
            onChange={(e) => onChange({ example: e.target.value })}
          />
          <Select<string>
            aria-label={t('ph.currency')}
            className="w-28"
            value={f.exampleCurrency}
            disabled={readOnly || f.currencies.length === 0}
            onChange={(exampleCurrency) => onChange({ exampleCurrency })}
            options={f.currencies.map((c) => ({ value: c, label: c }))}
          />
        </div>
      )
      break
    case 'date':
      control = (id) => (
        <Input
          id={id}
          type="date"
          value={f.example}
          disabled={readOnly}
          aria-invalid={!!error || undefined}
          className="max-w-48"
          onChange={(e) => onChange({ example: e.target.value })}
        />
      )
      break
    case 'enum':
      control = (id) => (
        <Select<string>
          id={id}
          className="max-w-72"
          value={f.example}
          disabled={readOnly}
          placeholder={t('ph.exampleNone')}
          onChange={(example) => onChange({ example })}
          options={[
            { value: '', label: t('ph.exampleNone') },
            ...f.options.filter((o) => o.key).map((o) => ({ value: o.key, label: o.key, hint: [o.tr, o.en].filter(Boolean).join(' · ') })),
          ]}
        />
      )
      break
    default:
      control = (id) => (
        <Input
          id={id}
          inputMode={f.type === 'integer' ? 'numeric' : undefined}
          value={f.example}
          disabled={readOnly}
          aria-invalid={!!error || undefined}
          placeholder={f.type === 'integer' ? '12' : t('ph.examplePlaceholder')}
          onChange={(e) => onChange({ example: e.target.value })}
        />
      )
  }
  return (
    <Field label={t('ph.example')} error={error && <FieldError error={error} />} hint={hint}>
      {control}
    </Field>
  )
}

/** An example value as the legend of the preview names it (the text itself is filled by the server). */
/**
 * The example values a preview was filled in with, each exactly as the server
 * wrote it into the text (values, from the preview route); personal ones are
 * marked as samples. Nothing is formatted here.
 */
export function PreviewSamples({
  declaration,
  language,
  values,
}: {
  declaration: Declaration
  language: string
  /** The server's formatted values by name; null until the first preview answers. */
  values: Record<string, string> | null
}) {
  const { t } = useI18n()
  return (
    <div className="rounded-md border border-rule bg-sheet px-3 py-2.5 text-[12.5px]">
      <p className="flex items-center gap-1.5 font-medium text-ink">
        <Braces className="size-3.5 text-muted" />
        {t('ph.previewNote')}
      </p>
      <ul className="mt-1.5 flex flex-wrap gap-x-4 gap-y-1">
        {declaration.items.map((it) => {
          const shown = values?.[it.name] || null
          const label = phLabel(declaration, it.name, language)
          return (
            <li key={it.name} className="flex min-w-0 items-center gap-1.5">
              <span className={cn('text-muted', label === it.name && 'font-mono')} title={label === it.name ? undefined : it.name}>
                {label}
              </span>
              <span className="truncate text-ink">
                {values === null ? '…' : (shown ?? <span className="text-muted italic">{t('ph.previewEmpty')}</span>)}
              </span>
              {it.personal && shown && <Badge tone="amber">{t('ph.sample')}</Badge>}
            </li>
          )
        })}
      </ul>
      {declaration.items.some((it) => it.personal) && <p className="mt-1.5 text-[12px] text-muted">{t('ph.sampleNote')}</p>}
    </div>
  )
}
