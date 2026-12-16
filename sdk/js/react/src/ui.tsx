// Shared pieces of the gate and the reader: the theme on the root element,
// the stylesheet, debug warnings and icons.
import { useEffect, useMemo, type CSSProperties, type ReactNode } from 'react'
import { colorVars, css } from './styles.js'
import {
  contrastWarning,
  invalidThemeValues,
  mergeThemes,
  fromServerTheme,
  resolveTheme,
  type ColorMode,
  type ConsentTheme,
  type ResolvedTheme,
  type ServerTheme,
} from './theme.js'

// Bundlers replace process.env.NODE_ENV; this package does not depend on Node's types.
declare const process: { env: Record<string, string | undefined> }

/** `auto` follows the system setting (`prefers-color-scheme`). */
export type ColorScheme = 'auto' | 'light' | 'dark'

/** The theming props of `ConsentGate` and `DocumentReader`. */
export interface ThemeProps {
  /**
   * Colours per mode, corner radius and font. Each token set here wins over
   * the workspace's Appearance from the panel, which wins over the defaults.
   */
  theme?: ConsentTheme
  /** Light, dark, or `auto` (the default) for the system setting. */
  colorScheme?: ColorScheme
  /**
   * Renders the bare markup with the `oc-…` class names and no styles or
   * theme variables, for apps that style it themselves.
   */
  unstyled?: boolean
}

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

/** The CSS font stack for a family name: the name, then the system font. */
export function fontStack(family: string | null): string {
  if (!family) return SYSTEM_FONT
  return `"${family.replace(/["\\]/g, '\\$&')}",${SYSTEM_FONT}`
}

/**
 * The CSS custom properties that theme a gate or reader: the colours of both
 * modes (`--oc-l-…`, `--oc-d-…`; the stylesheet picks one by
 * `prefers-color-scheme` or `data-oc-scheme`), the radii and the font.
 * `theme` is merged already (see `mergeThemes`).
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

export interface ThemeRoot {
  /** Props for the root element (and the reader's dialog). */
  props: { className?: string; style?: CSSProperties; 'data-oc-scheme'?: 'light' | 'dark' }
  /** The stylesheet element, or null when unstyled. */
  styles: ReactNode
}

/** Merges the app's theme over the server's and returns the root props. */
export function useThemeRoot({ theme, colorScheme = 'auto', unstyled }: ThemeProps, server?: ServerTheme | null): ThemeRoot {
  const key = JSON.stringify([theme ?? null, server ?? null])
  // eslint-disable-next-line react-hooks/exhaustive-deps
  const merged = useMemo(() => mergeThemes(theme, fromServerTheme(server)), [key])
  // eslint-disable-next-line react-hooks/exhaustive-deps
  const vars = useMemo(() => (unstyled ? null : themeVariables(merged)), [merged, unstyled])
  useThemeWarnings(unstyled ? null : merged, colorScheme, theme, server)
  if (unstyled || !vars) return { props: {}, styles: null }
  return {
    props: {
      className: 'oc-themed',
      style: vars as CSSProperties,
      ...(colorScheme === 'light' || colorScheme === 'dark' ? { 'data-oc-scheme': colorScheme } : {}),
    },
    styles: <StyleSheet />,
  }
}

/**
 * The stylesheet, once per page: React 19 hoists a <style> with `href` and
 * `precedence` into <head> and dedupes it, on the server too. React 18 keeps
 * it in place, which works the same.
 */
function StyleSheet() {
  return (
    <style href="openconsentry-ui" precedence="default">
      {css}
    </style>
  )
}

/** Debug builds only: `process.env.NODE_ENV` is replaced by bundlers; without one there are no warnings. */
export function isDebug(): boolean {
  try {
    return process.env.NODE_ENV !== 'production'
  } catch {
    return false
  }
}

const warned = new Set<string>()

/** Logs a warning once per page (debug builds only). Never throws. */
export function warnOnce(message: string): void {
  if (!isDebug() || warned.has(message)) return
  warned.add(message)
  try {
    console.warn(message)
  } catch {
    // no console
  }
}

/** Forgets the warnings already logged; for tests. */
export function resetWarnings(): void {
  warned.clear()
}

function useThemeWarnings(merged: ConsentTheme | null, scheme: ColorScheme, code?: ConsentTheme, server?: ServerTheme | null) {
  const key = merged ? JSON.stringify([merged, scheme, code ?? null, server ?? null]) : ''
  useEffect(() => {
    if (!merged || !isDebug()) return
    try {
      for (const m of invalidThemeValues(code)) warnOnce(`[OpenConsentry] theme: ${m}; it is ignored`)
      const modes: ColorMode[] = scheme === 'auto' ? ['light', 'dark'] : [scheme]
      for (const mode of modes) {
        for (const c of resolveTheme(mode, merged).report) if (!c.ok) warnOnce(contrastWarning(c, mode))
      }
      if (merged.fontFamily) checkFont(merged.fontFamily)
    } catch {
      // a warning must never break the gate
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key])
}

/**
 * Warns when the page does not have the font: OpenConsentry never downloads
 * fonts, so the CSS falls back to the system font. `document.fonts.check`
 * catches a declared @font-face that is not loaded; for a name with no
 * @font-face at all it answers true, so the text is also measured against the
 * generic families.
 */
function checkFont(family: string) {
  const doc = typeof document === 'undefined' ? undefined : document
  const fonts = doc?.fonts
  const warn = () => warnOnce(`[OpenConsentry] theme: the font "${family}" is not loaded on this page; the system font is used instead`)
  const check = () => {
    try {
      const q = `16px "${family.replace(/["\\]/g, '\\$&')}"`
      if (fonts && typeof fonts.check === 'function' && !fonts.check(q)) return warn()
      if (!measurable(doc!, family)) warn()
    } catch {
      // nothing to check with
    }
  }
  if (fonts?.ready && typeof fonts.ready.then === 'function') void fonts.ready.then(check, () => {})
  else check()
}

/** Whether text in `family` measures differently from every generic fallback (no canvas: assume it does). */
function measurable(doc: Document, family: string): boolean {
  let ctx: CanvasRenderingContext2D | null = null
  try {
    ctx = doc.createElement('canvas').getContext('2d')
  } catch {
    return true
  }
  if (!ctx) return true
  const sample = 'mmmmmmmmmmlli1WQ@#'
  const name = `"${family.replace(/["\\]/g, '\\$&')}"`
  return ['monospace', 'serif', 'sans-serif'].some((generic) => {
    ctx!.font = `72px ${generic}`
    const base = ctx!.measureText(sample).width
    ctx!.font = `72px ${name},${generic}`
    return ctx!.measureText(sample).width !== base
  })
}

// Icons (24 grid, stroke). Width and height are set on the element so the
// unstyled markup has sane sizes too.
const svg = (size: number, children: ReactNode, strokeWidth = 2, extra: Record<string, unknown> = {}) => (
  <svg
    width={size}
    height={size}
    viewBox="0 0 24 24"
    fill="none"
    stroke="currentColor"
    strokeWidth={strokeWidth}
    strokeLinecap="round"
    strokeLinejoin="round"
    aria-hidden="true"
    focusable="false"
    {...extra}
  >
    {children}
  </svg>
)

export const Icon = {
  doc: (size = 18) =>
    svg(
      size,
      <>
        <path d="M14 3H6a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V9z" />
        <path d="M14 3v6h6M8 13h8M8 17h5" />
      </>,
    ),
  chevron: () => svg(18, <path d="M9 6l6 6-6 6" />),
  tick: () => svg(16, <path d="M5 12.5l4.5 4.5L19 7.5" />, 3.2),
  tickThin: () => svg(14, <path d="M5 12.5l4.5 4.5L19 7.5" />, 2.4),
  lock: () =>
    svg(
      13,
      <>
        <rect x="5" y="11" width="14" height="10" rx="2" />
        <path d="M8 11V8a4 4 0 0 1 8 0v3" />
      </>,
      2.6,
    ),
  info: () =>
    svg(
      16,
      <>
        <circle cx="12" cy="12" r="9" />
        <path d="M12 11v5M12 8h.01" />
      </>,
    ),
  close: () => svg(18, <path d="M6 6l12 12M18 6L6 18" />, 2.2),
  alert: (size = 18) =>
    svg(
      size,
      <>
        <circle cx="12" cy="12" r="9" />
        <path d="M12 7.5v5.5M12 16.5h.01" />
      </>,
      2.2,
    ),
  reload: () =>
    svg(
      18,
      <>
        <path d="M20 12a8 8 0 1 1-2.34-5.66" />
        <path d="M20 4v5h-5" />
      </>,
      2.2,
    ),
  spinner: (size = 18) =>
    svg(
      size,
      <>
        <circle cx="12" cy="12" r="9" opacity=".25" />
        <path d="M21 12a9 9 0 0 0-9-9" />
      </>,
      2.6,
      { className: 'oc-spinner' },
    ),
  pending: () => svg(16, <circle cx="12" cy="12" r="9" strokeDasharray="3 3.3" />),
  done: (size = 16) =>
    svg(
      size,
      <>
        <circle cx="12" cy="12" r="9" />
        <path d="M8 12.5l2.8 2.8L16.5 9.5" />
      </>,
      2.2,
    ),
  inbox: () =>
    svg(
      26,
      <>
        <path d="M4 13l2.5-7h11L20 13v6H4z" />
        <path d="M4 13h4.5l1 2h5l1-2H20" />
      </>,
    ),
}

export function cls(...c: (string | false | null | undefined)[]): string {
  return c.filter(Boolean).join(' ')
}
