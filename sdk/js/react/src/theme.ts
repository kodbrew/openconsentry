/**
 * The consent UI theme: ten tokens, their defaults, and the rules that derive
 * every other colour. Every OpenConsentry SDK computes the same values with the
 * same arithmetic, and `sdk/theme-vectors.json` in the repository pins them.
 *
 * Colours are 8-bit sRGB hex (`#RRGGBB`); mixing is per channel, rounded half
 * up; contrast is the WCAG 2.x ratio. This module has no DOM and no React, so
 * React Native and the panel's preview use it as it is
 * (`@openconsentry/react/theme`).
 */

import { colorVars, css } from './styles.js'

export type ColorMode = 'light' | 'dark'

/** The colour tokens of one mode. Each is `#RRGGBB`. */
export interface ThemeColors {
  /** Primary button, ticked box, links, focus ring, reading progress. */
  accent: string
  /** Label and tick on `accent`. Derived from `accent` when only the accent is set. */
  accentForeground: string
  /** The page or modal ground. */
  background: string
  /** Cards, the footer bar and the reader. */
  surface: string
  /** Titles, body text and checkbox labels. */
  text: string
  /** Intro, hint, version line, badge, progress and the disabled label. */
  secondaryText: string
  /** Outlines of interactive controls: the checkbox, the Read button, the disabled Continue. */
  border: string
  /** Error text, icon and banner. */
  error: string
}

/**
 * A theme as an app passes it: any subset of the tokens per mode, plus the
 * shared corner radius and font family. Unset tokens fall through to the
 * server's theme and then to the OpenConsentry defaults, token by token;
 * `accent` and `accentForeground` resolve as a pair (see `mergeThemes`).
 */
export interface ConsentTheme {
  light?: Partial<ThemeColors>
  dark?: Partial<ThemeColors>
  /** Corner radius of cards and buttons, 0 to 24 (default 8). */
  cornerRadius?: number
  /**
   * A font family name the app already has (loaded by the page on the web,
   * bundled on mobile). OpenConsentry never downloads fonts; an unknown name
   * falls back to the system font. `null` asks for the system font even when
   * the server's theme names one.
   */
  fontFamily?: string | null
}

/** One mode's colours as the server sends them: snake_case, only the keys set in the panel. */
export interface ServerThemeColors {
  accent?: string
  accent_foreground?: string
  background?: string
  surface?: string
  text?: string
  secondary_text?: string
  border?: string
  error?: string
}

/** The `theme` object of the gate check and document responses: snake_case, only the keys set in the panel. */
export interface ServerTheme {
  light?: ServerThemeColors
  dark?: ServerThemeColors
  corner_radius?: number
  font_family?: string
}

/** The server's key of each token. */
const serverKeys: Record<keyof ThemeColors, keyof ServerThemeColors> = {
  accent: 'accent',
  accentForeground: 'accent_foreground',
  background: 'background',
  surface: 'surface',
  text: 'text',
  secondaryText: 'secondary_text',
  border: 'border',
  error: 'error',
}

/** The colours computed from the tokens. */
export interface DerivedColors {
  accentPressed: string
  /** Links and "Read again": the accent, darkened or lightened until it reaches 4.5:1. */
  accentText: string
  /** Focus ring, reading progress, edge of accent fills: the accent until 3:1. */
  accentLine: string
  disabledFill: string
  disabledText: string
  disabledOutline: string
  subtleFill: string
  divider: string
  errorSurface: string
  scrim: { color: string; alpha: number }
  /** The accent is under 3:1 on its ground: filled buttons and ticked boxes get a 1 px `accentLine` edge. */
  accentNeedsEdge: boolean
}

/** One contrast check of a resolved theme. */
export interface ContrastCheck {
  fg: keyof ThemeColors | keyof DerivedColors
  bg: keyof ThemeColors | keyof DerivedColors
  min: number
  ratio: number
  ok: boolean
}

/** A theme resolved for one mode. */
export interface ResolvedTheme {
  mode: ColorMode
  tokens: ThemeColors
  derived: DerivedColors
  /** Every contrast check, passed or not. */
  report: ContrastCheck[]
  /** `cornerRadius`: cards and buttons. */
  radius: number
  /** Modal and sheet: radius + 4. */
  radiusLarge: number
  /** Checkbox and badge: radius / 2, between 2 and 6. */
  radiusSmall: number
  /** The font family name, or null for the system font. */
  fontFamily: string | null
}

export const tokenNames = ['accent', 'accentForeground', 'background', 'surface', 'text', 'secondaryText', 'border', 'error'] as const

/** The OpenConsentry defaults: Seal on Paper and Sheet, Seal Light on Night. */
export const defaultTheme: { light: ThemeColors; dark: ThemeColors; cornerRadius: number; fontFamily: null } = {
  light: {
    accent: '#0E7A6D', // Seal
    accentForeground: '#FFFFFF',
    background: '#F5F6F8', // Paper
    surface: '#FFFFFF', // Sheet
    text: '#18203A', // Ink
    secondaryText: '#596178',
    border: '#7A8297',
    error: '#B4233C', // Rose
  },
  dark: {
    accent: '#3FB9A7', // Seal Light
    accentForeground: '#0E1222', // Night
    background: '#0E1222', // Night
    surface: '#151A2E',
    text: '#E8EBF3', // Mist
    secondaryText: '#9AA2B7',
    border: '#66708C',
    error: '#F0758A',
  },
  cornerRadius: 8,
  fontFamily: null,
}

const HEX = /^#[0-9A-Fa-f]{6}$/

/** Whether `v` is a colour the theme accepts: `#RRGGBB`. */
export function isHexColor(v: unknown): v is string {
  return typeof v === 'string' && HEX.test(v)
}

function rgb(hex: string): [number, number, number] {
  const h = hex.replace('#', '')
  return [0, 2, 4].map((i) => parseInt(h.slice(i, i + 2), 16)) as [number, number, number]
}

function toHex(c: number[]): string {
  return '#' + c.map((v) => Math.round(v).toString(16).padStart(2, '0')).join('').toUpperCase()
}

/** The WCAG 2.x relative luminance of a colour. */
export function luminance(hex: string): number {
  const c = rgb(hex).map((v) => {
    v /= 255
    return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4)
  })
  return 0.2126 * c[0] + 0.7152 * c[1] + 0.0722 * c[2]
}

/** The WCAG 2.x contrast ratio of two colours, from 1 to 21. */
export function contrastRatio(a: string, b: string): number {
  const x = luminance(a)
  const y = luminance(b)
  return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05)
}

/** mix(a, b, t) per channel: t = 0 gives a, t = 1 gives b. */
export function mixColors(a: string, b: string, t: number): string {
  const p = rgb(a)
  const q = rgb(b)
  return toHex(p.map((v, i) => v + (q[i] - v) * t))
}

/** The first of mix(base, toward, 0), mix(base, toward, 0.1) … mix(base, toward, 1) that reaches `min` on every ground. */
function firstMix(base: string, toward: string, grounds: string[], min: number): string {
  for (let k = 0; k <= 10; k++) {
    const c = mixColors(base, toward, k / 10)
    if (grounds.every((g) => contrastRatio(c, g) >= min)) return c
  }
  return toward
}

/** The foreground for an accent given without one: White or Night, whichever contrasts more; Black if neither reaches 4.5. */
export function autoForeground(accent: string): string {
  const w = contrastRatio(accent, '#FFFFFF')
  const n = contrastRatio(accent, '#0E1222')
  if (Math.max(w, n) >= 4.5) return w >= n ? '#FFFFFF' : '#0E1222'
  return '#000000'
}

const checks: [ContrastCheck['fg'], ContrastCheck['bg'], number][] = [
  ['accentForeground', 'accent', 4.5],
  ['text', 'surface', 4.5],
  ['text', 'background', 4.5],
  ['secondaryText', 'surface', 4.5],
  ['secondaryText', 'background', 4.5],
  ['secondaryText', 'disabledFill', 4.5],
  ['secondaryText', 'subtleFill', 4.5],
  ['border', 'surface', 3],
  ['border', 'background', 3],
  ['error', 'surface', 4.5],
  ['error', 'errorSurface', 4.5],
]

/**
 * Resolves one mode of a theme: the tokens over the defaults, the derived
 * colours and the contrast report. `theme` is one level, already merged (see
 * `mergeThemes`). The app's colours are never changed; only derived roles
 * adapt. A token that is not `#RRGGBB` is ignored.
 */
export function resolveTheme(mode: ColorMode, theme: ConsentTheme = {}): ResolvedTheme {
  const custom = clean(theme)[mode] ?? {}
  const t: ThemeColors = { ...defaultTheme[mode], ...custom }
  if (custom.accent && !custom.accentForeground) t.accentForeground = autoForeground(t.accent)
  const shade = luminance(t.accentForeground) > luminance(t.accent) ? '#000000' : '#FFFFFF'
  const grounds = [t.surface, t.background]
  const d: DerivedColors = {
    accentPressed: mixColors(t.accent, shade, 0.15),
    accentText: firstMix(t.accent, t.text, grounds, 4.5),
    accentLine: firstMix(t.accent, t.text, grounds, 3),
    disabledFill: mixColors(t.surface, t.text, 0.08),
    disabledText: t.secondaryText,
    disabledOutline: t.border,
    subtleFill: mixColors(t.surface, t.text, 0.05),
    divider: mixColors(t.surface, t.border, 0.4),
    errorSurface: mixColors(t.surface, t.error, 0.08),
    scrim: luminance(t.background) > 0.5 ? { color: t.text, alpha: 0.4 } : { color: '#000000', alpha: 0.6 },
    accentNeedsEdge: false,
  }
  d.accentNeedsEdge = d.accentLine !== t.accent
  const all = { ...t, ...d } as unknown as Record<string, string>
  const report = checks.map(([fg, bg, min]) => {
    const ratio = contrastRatio(all[fg], all[bg])
    return { fg, bg, min, ratio, ok: ratio >= min }
  })
  const radius = typeof theme.cornerRadius === 'number' && validRadius(theme.cornerRadius) ? theme.cornerRadius : defaultTheme.cornerRadius
  return {
    mode,
    tokens: t,
    derived: d,
    report,
    radius,
    radiusLarge: radius + 4,
    radiusSmall: Math.max(2, Math.min(6, radius / 2)),
    fontFamily: validFont(theme.fontFamily) ?? null,
  }
}

/**
 * Merges theme levels token by token; the first level that sets a token wins.
 * Pass them in precedence order: the app's code, then the server's theme
 * (see `fromServerTheme`). Unset tokens fall through to the defaults when the
 * result is resolved. Invalid values are dropped, so they fall through too.
 *
 * `accent` and `accentForeground` are one pair: `accentForeground` is kept
 * only from the level that gave the accent or a higher one. A lower level's
 * foreground is dropped, and `resolveTheme` computes one for the accent in
 * effect.
 */
export function mergeThemes(...levels: (ConsentTheme | null | undefined)[]): ConsentTheme {
  const out: ConsentTheme = {}
  const accentSet: Record<ColorMode, boolean> = { light: false, dark: false }
  for (const raw of levels) {
    if (!raw) continue
    const level = clean(raw)
    for (const mode of ['light', 'dark'] as const) {
      const src = level[mode]
      if (!src) continue
      const c: Partial<ThemeColors> = { ...out[mode] }
      for (const k of tokenNames) {
        if (src[k] === undefined || c[k] !== undefined) continue
        // A foreground under the level that gave the accent belongs to another accent.
        if (k === 'accentForeground' && accentSet[mode]) continue
        c[k] = src[k]
      }
      if (src.accent !== undefined) accentSet[mode] = true
      out[mode] = c
    }
    if (out.cornerRadius === undefined && level.cornerRadius !== undefined) out.cornerRadius = level.cornerRadius
    if (!('fontFamily' in out) && level.fontFamily !== undefined) out.fontFamily = level.fontFamily
  }
  return out
}

/**
 * The server's `theme` (snake_case, only the keys set in the panel) as a
 * `ConsentTheme` level. Other keys, camelCase ones included, are ignored.
 */
export function fromServerTheme(t: ServerTheme | null | undefined): ConsentTheme {
  if (!t || typeof t !== 'object') return {}
  const out: ConsentTheme = {}
  for (const mode of ['light', 'dark'] as const) {
    const src = t[mode] as Record<string, unknown> | undefined
    if (!src || typeof src !== 'object') continue
    const c: Partial<Record<keyof ThemeColors, unknown>> = {}
    for (const k of tokenNames) if (src[serverKeys[k]] !== undefined) c[k] = src[serverKeys[k]]
    out[mode] = c as Partial<ThemeColors>
  }
  if (t.corner_radius !== undefined) out.cornerRadius = t.corner_radius
  if (t.font_family !== undefined) out.fontFamily = t.font_family
  return clean(out)
}

/** The checks that fail, in both modes. Apps can assert it in their own tests: `expect(validateTheme(theme)).toEqual([])`. */
export function validateTheme(theme: ConsentTheme = {}): (ContrastCheck & { mode: ColorMode })[] {
  return (['light', 'dark'] as const).flatMap((mode) =>
    resolveTheme(mode, theme)
      .report.filter((c) => !c.ok)
      .map((c) => ({ ...c, mode })),
  )
}

/** A token or derived colour's name as the API and the panel write it: `accentForeground` → `accent_foreground`. */
export function wireName(name: string): string {
  return name.replace(/[A-Z]/g, (c) => '_' + c.toLowerCase())
}

/**
 * The debug warning for a failed check, with the names as the panel and the
 * API write them: "[OpenConsentry] theme: accent_foreground on accent is
 * 2.15:1, needs 4.5:1", plus the mode when given.
 */
export function contrastWarning(c: ContrastCheck, mode?: ColorMode): string {
  return `[OpenConsentry] theme: ${wireName(c.fg)} on ${wireName(c.bg)} is ${c.ratio.toFixed(2)}:1, needs ${c.min}:1${mode ? ` (${mode})` : ''}`
}

/** Values that a theme level ignores, with the reason; for the debug warnings. */
export function invalidThemeValues(theme: ConsentTheme | null | undefined): string[] {
  if (!theme) return []
  const out: string[] = []
  for (const mode of ['light', 'dark'] as const) {
    for (const [k, v] of Object.entries(theme[mode] ?? {})) {
      if (!(tokenNames as readonly string[]).includes(k)) out.push(`${mode}.${k} is not a theme token`)
      else if (v !== undefined && !isHexColor(v)) out.push(`${mode}.${k} ${JSON.stringify(v)} is not a #RRGGBB colour`)
    }
  }
  if (theme.cornerRadius !== undefined && !validRadius(theme.cornerRadius)) out.push(`cornerRadius ${JSON.stringify(theme.cornerRadius)} is not a number from 0 to 24`)
  if (theme.fontFamily !== undefined && theme.fontFamily !== null && validFont(theme.fontFamily) === undefined) {
    out.push(`fontFamily ${JSON.stringify(theme.fontFamily)} is not a font name of 1 to 100 characters`)
  }
  return out
}

function validRadius(r: unknown): r is number {
  return typeof r === 'number' && Number.isFinite(r) && r >= 0 && r <= 24
}

/** A usable font name (trimmed), null for an explicit system font, undefined when invalid or unset. */
function validFont(f: unknown): string | null | undefined {
  if (f === null) return null
  if (typeof f !== 'string') return undefined
  const s = f.trim()
  return s.length > 0 && s.length <= 100 ? s : undefined
}

/** Keeps only valid values, with colours in upper case. */
function clean(theme: ConsentTheme): ConsentTheme {
  const out: ConsentTheme = {}
  for (const mode of ['light', 'dark'] as const) {
    const src = theme[mode]
    if (!src || typeof src !== 'object') continue
    const c: Partial<ThemeColors> = {}
    for (const k of tokenNames) {
      const v = src[k]
      if (isHexColor(v)) c[k] = v.toUpperCase()
    }
    if (Object.keys(c).length > 0) out[mode] = c
  }
  if (validRadius(theme.cornerRadius)) out.cornerRadius = theme.cornerRadius
  const font = validFont(theme.fontFamily)
  if (font !== undefined) out.fontFamily = font
  return out
}

// The web components' CSS, for server rendering and shadow DOM: the
// variables of a theme and the stylesheet that reads them.

const SYSTEM_FONT = "-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,system-ui,sans-serif"

const hexA = (hex: string, a: number) =>
  `rgba(${parseInt(hex.slice(1, 3), 16)},${parseInt(hex.slice(3, 5), 16)},${parseInt(hex.slice(5, 7), 16)},${a})`

/** The resolved colours of one mode as the stylesheet's variables, without the `--oc-` and mode prefix. */
export function colorValues(r: ResolvedTheme): Record<(typeof colorVars)[number], string> {
  const t = r.tokens
  const d = r.derived
  return {
    accent: t.accent,
    'accent-fg': t.accentForeground,
    background: t.background,
    surface: t.surface,
    text: t.text,
    secondary: t.secondaryText,
    border: t.border,
    error: t.error,
    'accent-pressed': d.accentPressed,
    'accent-text': d.accentText,
    'accent-line': d.accentLine,
    'accent-edge': d.accentNeedsEdge ? d.accentLine : t.accent,
    disabled: d.disabledFill,
    subtle: d.subtleFill,
    divider: d.divider,
    'error-surface': d.errorSurface,
    scrim: hexA(d.scrim.color, d.scrim.alpha),
  }
}

/** The longest font family name the SDKs use; the server allows 100 characters. */
const MAX_FONT_NAME = 100

/**
 * A font family name as a quoted CSS string, or null for no name or one
 * longer than 100 characters. Every character outside letters, digits,
 * space and `_ . , ' -` becomes a CSS hex escape (`\HH `), so the result
 * cannot end the string, the declaration, or a `<style>` element. For CSS
 * only: it is not safe in HTML outside a stylesheet.
 */
export function cssFontName(family: string | null | undefined): string | null {
  if (!family || [...family].length > MAX_FONT_NAME) return null
  let out = ''
  for (const ch of family) out += /^[\p{L}\p{N} _.,'-]$/u.test(ch) ? ch : `\\${ch.codePointAt(0)!.toString(16)} `
  return `"${out}"`
}

/**
 * The CSS font stack for a family name: the name (see `cssFontName`), then
 * the system font. A name longer than 100 characters falls back to the
 * system font. For CSS only.
 */
export function fontStack(family: string | null): string {
  const name = cssFontName(family)
  return name ? `${name},${SYSTEM_FONT}` : SYSTEM_FONT
}

/**
 * The CSS custom properties that theme a gate or reader: the colours of both
 * modes (`--oc-l-…`, `--oc-d-…`; the stylesheet picks one by
 * `prefers-color-scheme` or `data-oc-scheme`), the radii and the font.
 * `theme` is merged already (see `mergeThemes`).
 *
 * The values are for CSS only: set them as custom properties or inside a
 * stylesheet, never in HTML attributes or text without escaping.
 */
export function themeVariables(theme: ConsentTheme): Record<string, string> {
  const light = resolveTheme('light', theme)
  const dark = resolveTheme('dark', theme)
  const out: Record<string, string> = {}
  for (const [k, v] of Object.entries(colorValues(light))) out[`--oc-l-${k}`] = v
  for (const [k, v] of Object.entries(colorValues(dark))) out[`--oc-d-${k}`] = v
  out['--oc-radius'] = `${light.radius}px`
  out['--oc-radius-lg'] = `${light.radiusLarge}px`
  out['--oc-radius-sm'] = `${light.radiusSmall}px`
  out['--oc-font'] = fontStack(light.fontFamily)
  return out
}

/**
 * The stylesheet of `ConsentGate` and `DocumentReader`; it reads the
 * variables of `themeVariables`. For a `<style>` element or a
 * constructable stylesheet only.
 */
export const consentStylesheet: string = css
