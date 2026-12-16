// The theme for React Native: a provider, the merge with the server's
// Appearance, and the styles built from the resolved tokens. The resolver is
// the one the web SDK uses (`@openconsentry/react/theme`).
import { createContext, useContext, useEffect, useMemo, type ReactNode } from 'react'
import { StyleSheet, useColorScheme } from 'react-native'
import {
  contrastWarning,
  fromServerTheme,
  invalidThemeValues,
  mergeThemes,
  resolveTheme,
  type ColorMode,
  type ConsentTheme,
  type ResolvedTheme,
  type ServerTheme,
} from '@openconsentry/react/theme'

/** `auto` follows the system setting (`useColorScheme`). */
export type ColorScheme = 'auto' | 'light' | 'dark'

/** The theming props of `ConsentGate` and `DocumentReader`. */
export interface ThemeProps {
  /** Colours per mode, corner radius and font; wins over `ConsentThemeProvider` and the panel's Appearance. */
  theme?: ConsentTheme
  /** Light, dark, or `auto` (the default) for the system setting. */
  colorScheme?: ColorScheme
  /** @deprecated Use `theme={{ light: { accent }, dark: { accent } }}`. The accent in both modes. */
  accentColor?: string
}

interface ThemeContext {
  theme?: ConsentTheme
  colorScheme?: ColorScheme
}

const Ctx = createContext<ThemeContext>({})

export interface ConsentThemeProviderProps {
  /** The theme for every OpenConsentry gate and reader inside. A nested provider wins token by token. */
  theme?: ConsentTheme
  colorScheme?: ColorScheme
  children: ReactNode
}

/**
 * Themes every `ConsentGate` and `DocumentReader` inside it. A `theme` prop on
 * a component wins over the provider, which wins over the workspace's
 * Appearance from the panel, which wins over the defaults; token by token.
 */
export function ConsentThemeProvider({ theme, colorScheme, children }: ConsentThemeProviderProps) {
  const outer = useContext(Ctx)
  const key = JSON.stringify([theme ?? null, outer.theme ?? null])
  // eslint-disable-next-line react-hooks/exhaustive-deps
  const merged = useMemo(() => mergeThemes(theme, outer.theme), [key])
  const value = useMemo(() => ({ theme: merged, colorScheme: colorScheme ?? outer.colorScheme }), [merged, colorScheme, outer.colorScheme])
  return <Ctx.Provider value={value}>{children}</Ctx.Provider>
}

declare const __DEV__: boolean | undefined
declare const process: { env: Record<string, string | undefined> }

/** Debug builds: React Native's `__DEV__`, else `process.env.NODE_ENV`. */
function isDebug(): boolean {
  try {
    if (typeof __DEV__ !== 'undefined') return !!__DEV__
  } catch {
    // not defined
  }
  try {
    return process.env.NODE_ENV !== 'production'
  } catch {
    return false
  }
}

const warned = new Set<string>()

function warnOnce(message: string) {
  if (!isDebug() || warned.has(message)) return
  warned.add(message)
  try {
    console.warn(message)
  } catch {
    // no console
  }
}

/** Forgets the warnings already logged; for tests. */
export function resetThemeWarnings(): void {
  warned.clear()
}

/** The resolved theme for a component: its props, the provider, the server's theme and the defaults. */
export function useResolvedTheme(props: ThemeProps, server?: ServerTheme | null): ResolvedTheme {
  const ctx = useContext(Ctx)
  const system = useColorScheme()
  const scheme = props.colorScheme ?? ctx.colorScheme ?? 'auto'
  const mode: ColorMode = scheme === 'auto' ? (system === 'dark' ? 'dark' : 'light') : scheme
  const alias = props.accentColor ? { light: { accent: props.accentColor }, dark: { accent: props.accentColor } } : undefined
  const key = JSON.stringify([props.theme ?? null, ctx.theme ?? null, alias ?? null, server ?? null, mode])
  // eslint-disable-next-line react-hooks/exhaustive-deps
  const merged = useMemo(() => mergeThemes(props.theme, ctx.theme, alias, fromServerTheme(server)), [key])
  // eslint-disable-next-line react-hooks/exhaustive-deps
  const resolved = useMemo(() => resolveTheme(mode, merged), [merged, mode])
  useEffect(() => {
    if (!isDebug()) return
    try {
      for (const m of invalidThemeValues(props.theme)) warnOnce(`[OpenConsentry] theme: ${m}; it is ignored`)
      if (props.accentColor && invalidThemeValues(alias).length > 0) warnOnce(`[OpenConsentry] theme: accentColor ${JSON.stringify(props.accentColor)} is not a #RRGGBB colour; it is ignored`)
      for (const c of resolved.report) if (!c.ok) warnOnce(contrastWarning(c, mode))
    } catch {
      // a warning must never break the gate
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [resolved])
  return resolved
}

const MONO = { ios: 'Menlo', default: 'monospace' }

/** The styles of the gate and the reader for a resolved theme. */
export function makeStyles(r: ResolvedTheme, platform: string) {
  const t = r.tokens
  const d = r.derived
  const font = r.fontFamily ? { fontFamily: r.fontFamily } : {}
  const mono = { fontFamily: platform === 'ios' ? MONO.ios : MONO.default }
  const edge = d.accentNeedsEdge ? d.accentLine : t.accent
  return StyleSheet.create({
    flex: { flex: 1 },
    screen: { flex: 1, backgroundColor: t.background },
    panel: { flex: 1, width: '100%', alignSelf: 'center', backgroundColor: t.background },
    panelWide: { maxWidth: 560, marginVertical: 24, borderWidth: 1, borderColor: d.divider, borderRadius: r.radiusLarge, overflow: 'hidden' },
    main: { paddingHorizontal: 20, paddingTop: 24, paddingBottom: 16 },
    mainWide: { paddingHorizontal: 28, paddingTop: 28, paddingBottom: 20 },
    title: { ...font, fontSize: 24, lineHeight: 30, fontWeight: '600', letterSpacing: -0.24, color: t.text },
    intro: { ...font, marginTop: 6, fontSize: 16, lineHeight: 24, color: t.secondaryText },
    docs: { marginTop: 20, gap: 12 },
    card: { backgroundColor: t.surface, borderWidth: 1, borderColor: d.divider, borderRadius: r.radius, paddingTop: 16, paddingHorizontal: 16, paddingBottom: 8 },
    cardHead: { flexDirection: 'row', alignItems: 'flex-start', justifyContent: 'space-between', gap: 8 },
    cardHeadText: { flexShrink: 1 },
    docTitle: { ...font, fontSize: 17, lineHeight: 24, fontWeight: '600', color: t.text },
    meta: { ...mono, marginTop: 2, fontSize: 12, lineHeight: 16, fontWeight: '500', letterSpacing: 0.72, color: t.secondaryText },
    badge: { marginTop: 2, minHeight: 22, paddingHorizontal: 7, justifyContent: 'center', borderRadius: r.radiusSmall, backgroundColor: d.subtleFill, borderWidth: 1, borderColor: d.divider },
    badgeText: { ...mono, fontSize: 12, lineHeight: 16, fontWeight: '500', letterSpacing: 0.72, color: t.secondaryText },
    readRow: { marginTop: 12, flexDirection: 'row', alignItems: 'center', justifyContent: 'space-between', gap: 12 },
    readButton: { flex: 1, minHeight: 48, flexDirection: 'row', alignItems: 'center', gap: 8, paddingHorizontal: 16, borderWidth: 1, borderColor: t.border, borderRadius: r.radius, backgroundColor: t.surface },
    readButtonPressed: { backgroundColor: d.subtleFill },
    readLabel: { ...font, flex: 1, fontSize: 16, lineHeight: 20, fontWeight: '600', color: t.text },
    chevron: { fontSize: 22, lineHeight: 22, color: t.secondaryText },
    rereadButton: { minHeight: 48, flexDirection: 'row', alignItems: 'center', gap: 6 },
    rereadLabel: { ...font, fontSize: 15, lineHeight: 20, fontWeight: '600', color: d.accentText, textDecorationLine: 'underline' },
    readMark: { ...font, fontSize: 14, lineHeight: 20, color: t.secondaryText },
    sep: { height: 1, backgroundColor: d.divider, marginTop: 8 },
    agreeRow: { minHeight: 48, flexDirection: 'row', alignItems: 'flex-start', gap: 12, paddingTop: 12, paddingBottom: 4 },
    box: { width: 24, height: 24, borderRadius: r.radiusSmall, borderWidth: 2, borderColor: t.border, backgroundColor: t.surface, alignItems: 'center', justifyContent: 'center' },
    boxOn: { backgroundColor: t.accent, borderColor: edge },
    boxLocked: { backgroundColor: d.subtleFill },
    tick: { fontSize: 15, lineHeight: 17, fontWeight: '800', color: t.accentForeground },
    agreeLabel: { ...font, flexShrink: 1, fontSize: 16, lineHeight: 24, color: t.text },
    agreeLabelLocked: { color: t.secondaryText },
    hint: { flexDirection: 'row', gap: 8, alignItems: 'flex-start', paddingLeft: 36, paddingBottom: 8 },
    hintText: { ...font, flexShrink: 1, fontSize: 14, lineHeight: 20, color: t.secondaryText },
    footer: { backgroundColor: t.surface, borderTopWidth: 1, borderTopColor: d.divider, paddingHorizontal: 20, paddingTop: 12, paddingBottom: 12 },
    footerWide: { flexDirection: 'row', alignItems: 'center', justifyContent: 'space-between', gap: 16, paddingHorizontal: 28, paddingVertical: 16 },
    progress: { flexDirection: 'row', alignItems: 'center', gap: 8, marginBottom: 10 },
    progressWide: { marginBottom: 0, flexShrink: 1 },
    progressText: { ...font, flexShrink: 1, fontSize: 14, lineHeight: 20, color: t.secondaryText },
    banner: { flexDirection: 'row', gap: 10, alignItems: 'flex-start', marginBottom: 12, paddingVertical: 10, paddingHorizontal: 12, borderWidth: 1, borderColor: t.error, borderRadius: r.radius, backgroundColor: d.errorSurface },
    bannerWide: { marginBottom: 0, flex: 1 },
    bannerText: { ...font, flexShrink: 1, fontSize: 14, lineHeight: 20, color: t.error },
    button: { minHeight: 48, flexDirection: 'row', alignItems: 'center', justifyContent: 'center', gap: 8, paddingHorizontal: 16, borderRadius: r.radius, borderWidth: 1 },
    buttonWide: { minWidth: 180 },
    buttonPrimary: { backgroundColor: t.accent, borderColor: edge },
    buttonPrimaryPressed: { backgroundColor: d.accentPressed },
    buttonDisabled: { backgroundColor: d.disabledFill, borderColor: t.border },
    buttonPlain: { backgroundColor: 'transparent', borderColor: 'transparent', minWidth: 48, paddingHorizontal: 12 },
    buttonText: { ...font, fontSize: 16, lineHeight: 20, fontWeight: '600', color: t.accentForeground, textAlign: 'center' },
    buttonTextDisabled: { color: t.secondaryText },
    buttonTextPlain: { color: t.text },
    focusRing: { position: 'absolute', top: -4, left: -4, right: -4, bottom: -4, borderWidth: 2, borderColor: d.accentLine, borderRadius: r.radius + 4 },
    skeletonCard: { backgroundColor: t.surface, borderWidth: 1, borderColor: d.divider, borderRadius: r.radius, padding: 16, gap: 10 },
    skeleton: { backgroundColor: d.subtleFill, borderRadius: 4 },
    state: { flex: 1, alignItems: 'center', justifyContent: 'center', paddingHorizontal: 32, paddingVertical: 48 },
    stateIcon: { width: 56, height: 56, borderRadius: 28, alignItems: 'center', justifyContent: 'center', marginBottom: 16, backgroundColor: d.subtleFill, borderWidth: 1, borderColor: d.divider },
    stateIconError: { backgroundColor: d.errorSurface, borderColor: t.error },
    stateIconText: { fontSize: 24, lineHeight: 28, fontWeight: '700', color: t.text },
    stateIconTextError: { color: t.error },
    stateTitle: { ...font, fontSize: 19, lineHeight: 26, fontWeight: '600', color: t.text, textAlign: 'center' },
    stateText: { ...font, marginTop: 6, maxWidth: 320, fontSize: 16, lineHeight: 24, color: t.secondaryText, textAlign: 'center' },
    stateButton: { marginTop: 20, minWidth: 180 },
    // Reader
    scrim: { flex: 1, alignItems: 'center', justifyContent: 'center', backgroundColor: hexA(d.scrim.color, d.scrim.alpha) },
    readerCard: { overflow: 'hidden', backgroundColor: t.surface, borderWidth: 1, borderColor: d.divider, borderRadius: r.radiusLarge },
    reader: { flex: 1, backgroundColor: t.surface },
    readerHead: { flexDirection: 'row', alignItems: 'center', gap: 12, paddingVertical: 8, paddingLeft: 20, paddingRight: 8, borderBottomWidth: 1, borderBottomColor: d.divider, backgroundColor: t.surface },
    readerHeading: { flex: 1, minWidth: 0, paddingVertical: 4 },
    readerTitle: { ...font, fontSize: 17, lineHeight: 22, fontWeight: '600', color: t.text },
    readerMeta: { ...mono, marginTop: 3, fontSize: 12, lineHeight: 16, fontWeight: '500', letterSpacing: 0.72, color: t.secondaryText },
    readerProgress: { position: 'absolute', left: 0, bottom: -1, height: 3, backgroundColor: d.accentLine },
    readerFoot: { borderTopWidth: 1, borderTopColor: d.divider, paddingHorizontal: 20, paddingVertical: 12, backgroundColor: t.surface },
    readerFootWide: { flexDirection: 'row', justifyContent: 'flex-end', paddingHorizontal: 28, paddingVertical: 16 },
    readerLoading: { padding: 20, gap: 12 },
    icon: { fontSize: 18, lineHeight: 20, color: t.text },
  })
}

export type Styles = ReturnType<typeof makeStyles>

function hexA(hex: string, a: number): string {
  return `rgba(${parseInt(hex.slice(1, 3), 16)},${parseInt(hex.slice(3, 5), 16)},${parseInt(hex.slice(5, 7), 16)},${a})`
}

/** The CSS custom properties and rules the reader's web page uses, from the same tokens. */
export function readerCss(r: ResolvedTheme): string {
  const t = r.tokens
  const d = r.derived
  const family = r.fontFamily ? `"${r.fontFamily.replace(/["\\<>]/g, '')}",` : ''
  return `:root{--oc-text:${t.text};--oc-surface:${t.surface};--oc-accent-text:${d.accentText};--oc-divider:${d.divider};--oc-subtle:${d.subtleFill};--oc-font:${family}-apple-system,system-ui,Roboto,sans-serif;color-scheme:${r.mode}}
body{font:16px/26px var(--oc-font);color:var(--oc-text);background:var(--oc-surface);margin:0;padding:20px 20px 32px;-webkit-text-size-adjust:100%;overflow-wrap:break-word}
main{max-width:68ch}h1,h2,h3{font-size:19px;line-height:26px;font-weight:600;margin:24px 0 6px}main>:first-child{margin-top:0}
p{margin:0 0 12px}ul,ol{margin:0 0 12px;padding-left:22px}li{margin-bottom:4px}
a{color:var(--oc-accent-text);text-decoration:underline;text-underline-offset:2px}
table{border-collapse:collapse;width:100%;font-size:15px;line-height:22px;margin:4px 0 12px}
th,td{border:1px solid var(--oc-divider);padding:6px 10px;text-align:start;vertical-align:top}th{background:var(--oc-subtle);font-weight:600}
#oc-end{height:1px}`
}
