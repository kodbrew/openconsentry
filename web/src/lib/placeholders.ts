// Placeholders ({{name}}) in document texts: the declaration a version
// carries, the panel's form for it, client-side checks that mirror the
// server's cheap rules, and the mapping of server errors to a variable and a
// field. Values are never filled in here: only the server renders.
import { ApiError } from '@/lib/api'
import type { MessageKey } from '@/i18n/en'

export type PhType = 'text' | 'integer' | 'money' | 'date' | 'enum'
export const PH_TYPES: PhType[] = ['text', 'integer', 'money', 'date', 'enum']

/** The languages format version 1 writes values in. */
export type PhLang = 'en' | 'tr'
export const PH_LANGS: PhLang[] = ['en', 'tr']

export interface PhOption {
  key: string
  labels: Partial<Record<PhLang, string>>
}

export interface PhItem {
  name: string
  type: PhType
  required: boolean
  personal: boolean
  /** A value of the type: a string, a number, or {minor, currency} for money. */
  example?: unknown
  max_length?: number
  currencies?: string[]
  display?: 'standard' | 'long' | 'iso'
  options?: PhOption[]
  /** What readers are shown for the variable, per language; [name] without one. */
  labels?: Partial<Record<PhLang, string>>
}

export interface Declaration {
  format_version: number
  items: PhItem[]
}

// The server's limits (internal/placeholder/declaration.go).
export const MAX_ITEMS = 30
export const DEFAULT_MAX_LENGTH = 200
export const MAX_MAX_LENGTH = 1000
export const MAX_OPTIONS = 50
export const MAX_LABEL = 200
/** The longest label of a variable. */
export const MAX_ITEM_LABEL = 60
export const MAX_CURRENCIES = 20
const MAX_INTEGER = 2 ** 53

export const NAME_RE = /^[a-z][a-z0-9_]{0,39}$/
export const KEY_RE = /^[a-z0-9][a-z0-9_]{0,39}$/
/** One {{name}} token. */
export const TOKEN_RE = /\{\{([a-z][a-z0-9_]{0,39})\}\}/g

/** Minor-unit digits of the currencies format version 1 knows (ISO 4217). */
export const CURRENCY_DECIMALS: Record<string, number> = {
  AED: 2, AUD: 2, BHD: 3, CAD: 2, CHF: 2, CNY: 2, CZK: 2, DKK: 2, EUR: 2, GBP: 2,
  HUF: 2, JPY: 0, KWD: 3, NOK: 2, NZD: 2, PLN: 2, SAR: 2, SEK: 2, TRY: 2, USD: 2,
}
export const CURRENCIES = Object.keys(CURRENCY_DECIMALS)

export const hasPlaceholders = (d: Declaration | null | undefined): d is Declaration => !!d && d.items.length > 0

/** The names a text uses, in order of first use. */
export function usedNames(html: string): string[] {
  const out: string[] = []
  for (const m of html.matchAll(TOKEN_RE)) if (!out.includes(m[1])) out.push(m[1])
  return out
}

/** How readers are shown a variable in lang: its label there, or its name. */
export function phLabel(d: Declaration | null | undefined, name: string, lang: string): string {
  const it = d?.items.find((i) => i.name === name)
  return it?.labels?.[lang as PhLang] || name
}

const escapeHTML = (s: string) => s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;').replace(/'/g, '&#39;')

/**
 * Shows each {{name}} of a declared version as a [label] label (the name when
 * the language has no label), as the public page does on the server. The text
 * is a stored, checked version: tokens are only in text nodes. One pass, left
 * to right; nothing is filled in.
 */
export function labelTokens(html: string, d: Declaration | null | undefined, lang: string): string {
  if (!hasPlaceholders(d)) return html
  return html.replace(TOKEN_RE, (_, name: string) => `<span class="oc-ph">[${escapeHTML(phLabel(d, name, lang))}]</span>`)
}

// ---- the form ----

/** One variable as the form edits it: inputs are strings until they are checked. */
export interface ItemForm {
  /** A stable key for React; not sent. */
  id: string
  name: string
  type: PhType
  required: boolean
  personal: boolean
  maxLength: string
  currencies: string[]
  display: 'long' | 'iso'
  options: { id: string; key: string; tr: string; en: string }[]
  /** The label per language; '' is none. */
  labels: Record<PhLang, string>
  /** The example: text, integer, money amount (149.90), date (YYYY-MM-DD) or option key. */
  example: string
  exampleCurrency: string
}

let seq = 0
const nextId = () => `ph${++seq}`

export function emptyItem(type: PhType = 'text'): ItemForm {
  return {
    id: nextId(),
    name: '',
    type,
    required: true,
    personal: false,
    maxLength: String(DEFAULT_MAX_LENGTH),
    currencies: ['TRY'],
    display: 'long',
    options: [{ id: nextId(), key: '', tr: '', en: '' }],
    labels: { en: '', tr: '' },
    example: '',
    exampleCurrency: 'TRY',
  }
}

/** A money amount in minor units written as a decimal: 14900 TRY -> "149.00". */
export function minorToAmount(minor: number, currency: string): string {
  const dec = CURRENCY_DECIMALS[currency] ?? 2
  if (dec === 0) return String(minor)
  const s = String(minor).padStart(dec + 1, '0')
  return `${s.slice(0, -dec)}.${s.slice(-dec)}`
}

/** A decimal amount ("149.9", "149,90") in minor units, or null when it is not one. */
export function amountToMinor(amount: string, currency: string): number | null {
  const dec = CURRENCY_DECIMALS[currency] ?? 2
  const m = /^(0|[1-9][0-9]*)(?:[.,]([0-9]+))?$/.exec(amount.trim())
  if (!m || (m[2] && m[2].length > dec) || (dec === 0 && m[2])) return null
  const n = Number(m[1] + (m[2] ?? '').padEnd(dec, '0'))
  return Number.isSafeInteger(n) && n <= MAX_INTEGER ? n : null
}

export function toForm(it: PhItem): ItemForm {
  const f = emptyItem(it.type)
  f.name = it.name
  f.required = it.required
  f.personal = it.personal
  if (it.max_length) f.maxLength = String(it.max_length)
  if (it.currencies?.length) {
    f.currencies = [...it.currencies]
    f.exampleCurrency = it.currencies[0]
  }
  if (it.display === 'iso' || it.display === 'long') f.display = it.display
  if (it.options) f.options = it.options.map((o) => ({ id: nextId(), key: o.key, tr: o.labels.tr ?? '', en: o.labels.en ?? '' }))
  f.labels = { en: it.labels?.en ?? '', tr: it.labels?.tr ?? '' }
  const ex = it.example
  if (ex !== undefined && ex !== null) {
    if (it.type === 'money' && typeof ex === 'object') {
      const m = ex as { minor: number; currency: string }
      f.example = minorToAmount(m.minor, m.currency)
      f.exampleCurrency = m.currency
    } else {
      f.example = String(ex)
    }
  }
  return f
}

/**
 * The declaration item a form stands for. Call it on a form that passed
 * validateItems. Labels are kept for langs only (the workspace's languages).
 */
export function fromForm(f: ItemForm, langs: readonly string[] = PH_LANGS): PhItem {
  const it: PhItem = { name: f.name.trim(), type: f.type, required: f.required, personal: f.personal }
  const labels: PhItem['labels'] = {}
  for (const l of PH_LANGS) if (langs.includes(l) && f.labels[l] !== '') labels[l] = f.labels[l]
  if (Object.keys(labels).length > 0) it.labels = labels
  switch (f.type) {
    case 'text':
      it.max_length = Number(f.maxLength)
      break
    case 'money':
      it.currencies = [...f.currencies]
      break
    case 'date':
      it.display = f.display
      break
    case 'enum':
      it.options = f.options.map((o) => {
        const labels: PhOption['labels'] = {}
        if (o.tr !== '') labels.tr = o.tr
        if (o.en !== '') labels.en = o.en
        return { key: o.key, labels }
      })
      break
  }
  if (f.example !== '') {
    switch (f.type) {
      case 'integer':
        it.example = Number(f.example)
        break
      case 'money':
        it.example = { minor: amountToMinor(f.example, f.exampleCurrency), currency: f.exampleCurrency }
        break
      default:
        it.example = f.example
    }
  }
  return it
}

export const toDeclaration = (forms: ItemForm[], langs: readonly string[] = PH_LANGS): Declaration => ({
  format_version: 1,
  items: forms.map((f) => fromForm(f, langs)),
})

// ---- checks ----

/** A message for a field: a key to translate, or the server's own words. */
export type PhError = { key: MessageKey; vars?: Record<string, string | number> } | { text: string }

/** Field names: name, type, max_length, currencies, options, options.N.key, options.N.labels, labels.LANG, example. */
export type FieldErrors = Record<string, PhError>

// Control characters (C0, DEL, C1, U+2028/9), format characters (Cf) and U+FFFD.
const BAD_TEXT = /[\u0000-\u001f\u007f-\u009f\u2028\u2029\p{Cf}\uFFFD]/u

/** Why s cannot be a text value or label of at most max characters, or null. */
export function textProblem(s: string, max: number): 'empty' | 'character' | 'surrounding_space' | 'too_long' | null {
  if (s === '') return 'empty'
  if (BAD_TEXT.test(s)) return 'character'
  if (s.trim() !== s) return 'surrounding_space'
  if ([...s].length > max) return 'too_long'
  return null
}

function validDate(s: string) {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(s)) return false
  const [y, m, d] = s.split('-').map(Number)
  const t = new Date(Date.UTC(y, m - 1, d))
  return y >= 1 && t.getUTCFullYear() === y && t.getUTCMonth() === m - 1 && t.getUTCDate() === d
}

function exampleError(f: ItemForm): PhError | null {
  const ex = f.example
  if (ex === '') return null
  switch (f.type) {
    case 'text': {
      const max = Number(f.maxLength) || DEFAULT_MAX_LENGTH
      return textProblem(ex, max) ? { key: 'ph.err.exampleText', vars: { n: max } } : null
    }
    case 'integer': {
      // Compared as BigInt: past 2^53 a Number rounds and would pass.
      if (!/^-?(0|[1-9][0-9]*)$/.test(ex) || BigInt(ex.replace('-', '')) > BigInt(MAX_INTEGER)) return { key: 'ph.err.exampleInteger' }
      return null
    }
    case 'money':
      if (!f.currencies.includes(f.exampleCurrency) || amountToMinor(ex, f.exampleCurrency) === null)
        return { key: 'ph.err.exampleMoney', vars: { d: CURRENCY_DECIMALS[f.exampleCurrency] ?? 2 } }
      return null
    case 'date':
      return validDate(ex) ? null : { key: 'ph.err.exampleDate' }
    case 'enum':
      return f.options.some((o) => o.key === ex) ? null : { key: 'ph.err.exampleEnum' }
  }
}

/**
 * The cheap server rules, checked before anything is sent. Returns errors by
 * form id, and under "" the errors of the list itself.
 */
export function validateItems(forms: ItemForm[]): Record<string, FieldErrors> {
  const out: Record<string, FieldErrors> = {}
  const add = (id: string, field: string, e: PhError) => ((out[id] ??= {})[field] ??= e)
  if (forms.length > MAX_ITEMS) add('', 'items', { key: 'ph.err.tooMany', vars: { n: MAX_ITEMS } })
  const names = new Map<string, number>()
  for (const f of forms) names.set(f.name.trim(), (names.get(f.name.trim()) ?? 0) + 1)
  for (const f of forms) {
    const name = f.name.trim()
    if (!NAME_RE.test(name)) add(f.id, 'name', { key: 'ph.err.name' })
    else if ((names.get(name) ?? 0) > 1) add(f.id, 'name', { key: 'ph.err.nameTaken' })
    switch (f.type) {
      case 'text': {
        const n = Number(f.maxLength)
        if (!/^[0-9]+$/.test(f.maxLength) || n < 1 || n > MAX_MAX_LENGTH) add(f.id, 'max_length', { key: 'ph.err.maxLength', vars: { n: MAX_MAX_LENGTH } })
        break
      }
      case 'money':
        if (f.currencies.length === 0 || f.currencies.length > MAX_CURRENCIES) add(f.id, 'currencies', { key: 'ph.err.currencies' })
        break
      case 'enum': {
        if (f.options.length === 0 || f.options.length > MAX_OPTIONS) add(f.id, 'options', { key: 'ph.err.options', vars: { n: MAX_OPTIONS } })
        const keys = new Set<string>()
        f.options.forEach((o, j) => {
          if (!KEY_RE.test(o.key) || keys.has(o.key)) add(f.id, `options.${j}.key`, { key: 'ph.err.optionKey' })
          keys.add(o.key)
          const labels = [o.tr, o.en].filter((l) => l !== '')
          if (labels.length === 0 || labels.some((l) => textProblem(l, MAX_LABEL))) add(f.id, `options.${j}.labels`, { key: 'ph.err.label', vars: { n: MAX_LABEL } })
        })
        break
      }
    }
    for (const l of PH_LANGS) {
      const label = f.labels[l]
      if (label !== '' && (textProblem(label, MAX_ITEM_LABEL) || label.includes('{{') || label.includes('}}')))
        add(f.id, `labels.${l}`, { key: 'ph.err.itemLabel', vars: { n: MAX_ITEM_LABEL } })
    }
    const ex = exampleError(f)
    if (ex) add(f.id, 'example', ex)
  }
  return out
}

/** Enum options without a label in a language the document is written in: publishing would be refused. */
export function missingLabels(forms: ItemForm[], langs: string[]): { name: string; lang: PhLang }[] {
  const out: { name: string; lang: PhLang }[] = []
  for (const f of forms) {
    if (f.type !== 'enum') continue
    for (const l of PH_LANGS) if (langs.includes(l) && f.options.some((o) => o[l] === '')) out.push({ name: f.name, lang: l })
  }
  return out
}

// ---- server errors ----

/** Where a server error belongs: a variable (by form id) and a field, or the text as a whole. */
export interface PhServerError {
  /** The form id of the variable, or null when the error is about the text or the list. */
  id: string | null
  field: string
  error: PhError
  /** The language of the text the error is about, when it is about a text. */
  language?: string
}

export const PH_ERROR_CODES = [
  'placeholder_declaration_invalid',
  'placeholder_malformed',
  'placeholder_language_mismatch',
  'placeholder_missing',
  'placeholder_unknown',
  'placeholder_invalid',
]

export const isPlaceholderError = (e: unknown): e is ApiError => e instanceof ApiError && PH_ERROR_CODES.includes(e.code)

const str = (v: unknown) => (typeof v === 'string' ? v : '')

/**
 * The form field a declaration error's details.field names:
 * items[2].options[0].labels.tr -> options.0.labels, items[1].labels.en -> labels.en.
 */
export function formField(sub: string, language?: string): string {
  const opt = /^options\[(\d+)\]\.(key|labels)/.exec(sub)
  if (opt) return `options.${opt[1]}.${opt[2]}`
  const label = /^labels(?:\.([a-z]+))?$/.exec(sub)
  if (label) return `labels.${label[1] ?? language ?? 'en'}`
  const base = sub.replace(/\[.*$/, '').replace(/\..*$/, '')
  return ['name', 'type', 'max_length', 'currencies', 'display', 'options', 'example'].includes(base) ? base : 'name'
}

const fieldMessage: Record<string, MessageKey> = {
  name: 'ph.err.name',
  type: 'ph.err.type',
  max_length: 'ph.err.maxLength',
  currencies: 'ph.err.currencies',
  display: 'ph.err.type',
  options: 'ph.err.options',
  example: 'ph.err.exampleServer',
}

/**
 * Maps a 400 or 422 placeholder error of a save, a publish or a preview to the
 * variable and field it is about. forms are the variables as sent, in order.
 */
export function mapServerError(e: unknown, forms: ItemForm[]): PhServerError | null {
  if (!isPlaceholderError(e)) return null
  const d = e.details ?? {}
  const byName = (n: string) => forms.find((f) => f.name.trim() === n)?.id ?? null
  const name = str(d.name)
  const language = str(d.language) || undefined
  const token = name ? `{{${name}}}` : ''
  switch (e.code) {
    case 'placeholder_declaration_invalid': {
      const field = str(d.field)
      const m = /^items\[(\d+)\](?:\.(.+))?$/.exec(field)
      if (!m) return { id: null, field: 'items', error: { text: e.message } }
      const f = formField(m[2] ?? 'name', language)
      const msg: PhError = f.startsWith('options.')
        ? { key: f.endsWith('.key') ? 'ph.err.optionKey' : 'ph.err.label', vars: { n: MAX_LABEL } }
        : f.startsWith('labels.')
          ? m[2] === 'labels'
            ? { key: 'ph.err.itemLabelLang', vars: { lang: language ?? '' } }
            : { key: 'ph.err.itemLabel', vars: { n: MAX_ITEM_LABEL } }
          : { key: fieldMessage[f] ?? 'ph.err.name', vars: { n: f === 'max_length' ? MAX_MAX_LENGTH : MAX_OPTIONS, token } }
      return { id: forms[Number(m[1])]?.id ?? byName(name), field: f, error: msg }
    }
    case 'placeholder_malformed':
    case 'placeholder_language_mismatch': {
      const reason = str(d.reason)
      const error: PhError = (REASONS as readonly string[]).includes(reason)
        ? { key: `ph.reason.${reason}` as MessageKey, vars: { token, lang: language ?? '' } }
        : { text: e.message }
      return { id: name ? byName(name) : null, field: 'name', language, error }
    }
    case 'placeholder_missing':
      return { id: byName(name), field: 'example', error: { key: 'ph.err.needsExample', vars: { token } } }
    default: {
      // placeholder_unknown and placeholder_invalid: an example the server does not take.
      const bad = Array.isArray(d.invalid) ? (d.invalid[0] as { name?: string } | undefined) : undefined
      const n = bad?.name ?? name
      return { id: byName(n), field: 'example', error: { key: 'ph.err.exampleServer', vars: { token: n ? `{{${n}}}` : '' } } }
    }
  }
}

/** Known reasons have their own message; any other is shown in the server's words. */
export const REASONS = [
  'undeclared',
  'bad_name',
  'unclosed',
  'unopened',
  'split',
  'in_attribute',
  'in_title',
  'too_many',
  'missing',
  'missing_label',
  'unsupported_language',
] as const
