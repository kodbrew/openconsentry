// The consent UI theme: the token defaults and the rules that derive every other colour.
// A port of the shared reference resolver; every SDK computes the same values, and
// sdk/theme-vectors.json pins them (see theme.test.ts). Do not change the arithmetic here alone.
// Colours are sRGB hex; mixing is per channel in sRGB space, rounded half up; contrast is WCAG 2.x.
import type { Appearance, ThemeColors } from './types'

export type ThemeMode = 'light' | 'dark'

export type Tokens = Required<ThemeColors>

export const tokenNames = ['accent', 'accent_foreground', 'background', 'surface', 'text', 'secondary_text', 'border', 'error'] as const
export type TokenName = (typeof tokenNames)[number]

export const OC_THEME: { light: Tokens; dark: Tokens; cornerRadius: number; fontFamily: string | null } = {
  light: {
    accent: '#0E7A6D', // Seal
    accent_foreground: '#FFFFFF',
    background: '#F5F6F8', // Paper
    surface: '#FFFFFF', // Sheet
    text: '#18203A', // Ink
    secondary_text: '#596178',
    border: '#7A8297',
    error: '#B4233C', // Rose
  },
  dark: {
    accent: '#3FB9A7', // Seal Light
    accent_foreground: '#0E1222', // Night
    background: '#0E1222', // Night
    surface: '#151A2E',
    text: '#E8EBF3', // Mist
    secondary_text: '#9AA2B7',
    border: '#66708C',
    error: '#F0758A',
  },
  cornerRadius: 8,
  fontFamily: null, // the platform's system font
}

function rgb(hex: string): [number, number, number] {
  const h = hex.replace('#', '')
  return [0, 2, 4].map((i) => parseInt(h.slice(i, i + 2), 16)) as [number, number, number]
}

function toHex(c: number[]): string {
  return '#' + c.map((v) => Math.round(v).toString(16).padStart(2, '0')).join('').toUpperCase()
}

function luminance(hex: string): number {
  const c = rgb(hex).map((v) => {
    v /= 255
    return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4)
  })
  return 0.2126 * c[0] + 0.7152 * c[1] + 0.0722 * c[2]
}

/** The WCAG 2.x contrast ratio of two colours. */
export function contrast(a: string, b: string): number {
  const x = luminance(a)
  const y = luminance(b)
  return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05)
}

/** mix(a, b, t): t = 0 gives a, t = 1 gives b. */
export function mix(a: string, b: string, t: number): string {
  const p = rgb(a)
  const q = rgb(b)
  return toHex(p.map((v, i) => v + (q[i] - v) * t))
}

/** The first of mix(base, toward, 0), mix(base, toward, 0.1) … mix(base, toward, 1) that reaches `min` on every ground. */
function firstMix(base: string, toward: string, grounds: string[], min: number): string {
  for (let k = 0; k <= 10; k++) {
    const c = mix(base, toward, k / 10)
    if (grounds.every((g) => contrast(c, g) >= min)) return c
  }
  return toward
}

/** Foreground for an accent given without one: White or Night, whichever contrasts more; Black if neither reaches 4.5. */
function autoForeground(accent: string): string {
  const w = contrast(accent, '#FFFFFF')
  const n = contrast(accent, '#0E1222')
  if (Math.max(w, n) >= 4.5) return w >= n ? '#FFFFFF' : '#0E1222'
  return '#000000'
}

export interface Derived {
  accent_pressed: string
  accent_text: string
  accent_line: string
  disabled_fill: string
  disabled_text: string
  disabled_outline: string
  subtle_fill: string
  divider: string
  error_surface: string
  scrim: { color: string; alpha: number }
  /** The accent fill is under 3:1 on its ground: draw a 1 px accent_line edge. */
  accent_needs_edge: boolean
}

export interface Check {
  fg: string
  bg: string
  min: number
  ratio: number
  ok: boolean
}

export interface ResolvedTheme {
  tokens: Tokens
  derived: Derived
  report: Check[]
  /** One line per failed check, e.g. "accent_foreground on accent 2.15:1 < 4.5:1". */
  failedChecks: string[]
  radius: number
  fontFamily: string | null
}

/** The tokens of one mode as a client set them: any subset, plus the shared radius and font. */
export type ThemeInput = ThemeColors & { cornerRadius?: number; fontFamily?: string | null }

const checks: [string, string, number][] = [
  ['accent_foreground', 'accent', 4.5],
  ['text', 'surface', 4.5],
  ['text', 'background', 4.5],
  ['secondary_text', 'surface', 4.5],
  ['secondary_text', 'background', 4.5],
  ['secondary_text', 'disabled_fill', 4.5],
  ['secondary_text', 'subtle_fill', 4.5],
  ['border', 'surface', 3],
  ['border', 'background', 3],
  ['error', 'surface', 4.5],
  ['error', 'error_surface', 4.5],
]

/**
 * Resolves one mode: the defaults overlaid with the given tokens (one level, or levels merged with `mergeLevels`),
 * then the derived colours and the contrast checks. An accent without a foreground gets the auto foreground.
 */
export function resolveTheme(mode: ThemeMode, custom: ThemeInput = {}): ResolvedTheme {
  const t: Tokens = { ...OC_THEME[mode] }
  for (const k of tokenNames) {
    const v = custom[k]
    if (v) t[k] = v.toUpperCase()
  }
  if (custom.accent && !custom.accent_foreground) t.accent_foreground = autoForeground(t.accent)
  const shade = luminance(t.accent_foreground) > luminance(t.accent) ? '#000000' : '#FFFFFF'
  const accent_line = firstMix(t.accent, t.text, [t.surface, t.background], 3)
  const d: Derived = {
    accent_pressed: mix(t.accent, shade, 0.15),
    accent_text: firstMix(t.accent, t.text, [t.surface, t.background], 4.5),
    accent_line,
    disabled_fill: mix(t.surface, t.text, 0.08),
    disabled_text: t.secondary_text,
    disabled_outline: t.border,
    subtle_fill: mix(t.surface, t.text, 0.05),
    divider: mix(t.surface, t.border, 0.4),
    error_surface: mix(t.surface, t.error, 0.08),
    scrim: luminance(t.background) > 0.5 ? { color: t.text, alpha: 0.4 } : { color: '#000000', alpha: 0.6 },
    accent_needs_edge: accent_line !== t.accent,
  }
  const all: Record<string, string> = { ...t, ...(d as unknown as Record<string, string>) }
  const report = checks.map(([fg, bg, min]) => {
    const ratio = contrast(all[fg], all[bg])
    return { fg, bg, min, ratio, ok: ratio >= min }
  })
  return {
    tokens: t,
    derived: d,
    report,
    failedChecks: report.filter((c) => !c.ok).map((c) => `${c.fg} on ${c.bg} ${c.ratio.toFixed(2)}:1 < ${c.min}:1`),
    radius: custom.cornerRadius ?? OC_THEME.cornerRadius,
    fontFamily: custom.fontFamily || OC_THEME.fontFamily,
  }
}

/**
 * Merges the colour levels of one mode, highest first (code, then the server): the first level that sets a
 * token wins. `accent` and `accent_foreground` are one pair: `accent_foreground` is taken only from the level
 * that gave the accent or a higher one; a lower level's foreground is dropped, and `resolveTheme` computes one
 * for the accent in effect. The panel's preview has the server level only; the vector tests pass both.
 */
export function mergeLevels(...levels: (ThemeColors | null | undefined)[]): ThemeColors {
  const out: ThemeColors = {}
  let accentSet = false
  for (const level of levels) {
    if (!level) continue
    for (const k of tokenNames) {
      if (!level[k] || out[k]) continue
      if (k === 'accent_foreground' && accentSet) continue
      out[k] = level[k]
    }
    if (level.accent) accentSet = true
  }
  return out
}

/** The input for one mode from a workspace appearance (the server's `theme`). */
export function themeInput(a: Appearance | undefined, mode: ThemeMode): ThemeInput {
  return { ...(a?.[mode] ?? {}), cornerRadius: a?.corner_radius, fontFamily: a?.font_family ?? null }
}

/** The CSS variables the gate preview uses, from a resolved theme. */
export function themeVars(th: ResolvedTheme): Record<string, string> {
  const t = th.tokens
  const d = th.derived
  const [r, g, b] = rgb(d.scrim.color)
  const system = "-apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, system-ui, sans-serif"
  return {
    '--oc-accent': t.accent,
    '--oc-accent-fg': t.accent_foreground,
    '--oc-background': t.background,
    '--oc-surface': t.surface,
    '--oc-text': t.text,
    '--oc-secondary': t.secondary_text,
    '--oc-border': t.border,
    '--oc-error': t.error,
    '--oc-accent-pressed': d.accent_pressed,
    '--oc-accent-text': d.accent_text,
    '--oc-accent-line': d.accent_line,
    '--oc-disabled': d.disabled_fill,
    '--oc-subtle': d.subtle_fill,
    '--oc-divider': d.divider,
    '--oc-error-surface': d.error_surface,
    '--oc-scrim': `rgba(${r},${g},${b},${d.scrim.alpha})`,
    '--oc-r': `${th.radius}px`,
    '--oc-rs': `${Math.max(2, Math.min(6, th.radius / 2))}px`,
    // The name is limited to letters, digits, spaces, dots, dashes and underscores by the server.
    '--oc-font': th.fontFamily ? `'${th.fontFamily}', ${system}` : system,
  }
}
