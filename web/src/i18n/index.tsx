import { createContext, useCallback, useContext, useMemo, useState, type ReactNode } from 'react'
import { en, type MessageKey } from './en'
import { tr } from './tr'

export type Locale = 'en' | 'tr'
const dictionaries: Record<Locale, Record<MessageKey, string>> = { en, tr }

function initialLocale(): Locale {
  try {
    const saved = localStorage.getItem('oc.locale')
    if (saved === 'en' || saved === 'tr') return saved
  } catch {
    /* storage unavailable */
  }
  return navigator.language?.toLowerCase().startsWith('tr') ? 'tr' : 'en'
}

type Vars = Record<string, string | number>

/** A message with a `.one` and an `.other` form, picked by count with Intl.PluralRules. */
export type PluralKey = {
  [K in MessageKey]: K extends `${infer B}.one` ? (`${B}.other` extends MessageKey ? B : never) : never
}[MessageKey]

interface I18n {
  locale: Locale
  setLocale: (l: Locale) => void
  t: (key: MessageKey, vars?: Vars) => string
  /** The singular or plural form of a message for `n`, with {n} filled in. */
  tn: (key: PluralKey, n: number, vars?: Vars) => string
  date: (iso: string | null | undefined) => string
  dateTime: (iso: string | null | undefined) => string
  relative: (iso: string | null | undefined) => string
  number: (n: number) => string
}

const Ctx = createContext<I18n | null>(null)

/** `locale` fixes the starting language (tests, previews); without it the saved choice or the browser's language. */
export function I18nProvider({ children, locale: fixed }: { children: ReactNode; locale?: Locale }) {
  const [locale, setLocaleState] = useState<Locale>(() => fixed ?? initialLocale())
  const setLocale = useCallback((l: Locale) => {
    setLocaleState(l)
    try {
      localStorage.setItem('oc.locale', l)
    } catch {
      /* ignore */
    }
    document.documentElement.lang = l
  }, [])
  const value = useMemo<I18n>(() => {
    const dict = dictionaries[locale]
    const tag = locale === 'tr' ? 'tr-TR' : 'en-GB'
    const dateFmt = new Intl.DateTimeFormat(tag, { day: 'numeric', month: 'short', year: 'numeric' })
    const dtFmt = new Intl.DateTimeFormat(tag, { day: 'numeric', month: 'short', year: 'numeric', hour: '2-digit', minute: '2-digit' })
    const rel = new Intl.RelativeTimeFormat(tag, { numeric: 'auto' })
    const num = new Intl.NumberFormat(tag)
    const plural = new Intl.PluralRules(tag)
    const t = (key: MessageKey, vars?: Vars) => {
      let s: string = dict[key] ?? en[key] ?? key
      if (vars) for (const [k, v] of Object.entries(vars)) s = s.replaceAll(`{${k}}`, String(v))
      return s
    }
    return {
      locale,
      setLocale,
      t,
      tn: (key, n, vars) => t(`${key}.${plural.select(n) === 'one' ? 'one' : 'other'}`, { n: num.format(n), ...vars }),
      date: (iso) => (iso ? dateFmt.format(new Date(iso)) : '—'),
      dateTime: (iso) => (iso ? dtFmt.format(new Date(iso)) : '—'),
      relative: (iso) => {
        if (!iso) return '—'
        const diff = (new Date(iso).getTime() - Date.now()) / 1000
        const abs = Math.abs(diff)
        if (abs < 60) return rel.format(Math.round(diff), 'second')
        if (abs < 3600) return rel.format(Math.round(diff / 60), 'minute')
        if (abs < 86400) return rel.format(Math.round(diff / 3600), 'hour')
        if (abs < 86400 * 30) return rel.format(Math.round(diff / 86400), 'day')
        return dateFmt.format(new Date(iso))
      },
      number: (n) => num.format(n),
    }
  }, [locale, setLocale])
  return <Ctx.Provider value={value}>{children}</Ctx.Provider>
}

export function useI18n() {
  const v = useContext(Ctx)
  if (!v) throw new Error('I18nProvider missing')
  return v
}
