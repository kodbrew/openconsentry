import { describe, expect, it } from 'vitest'
import { mergeLevels, resolveTheme, themeInput, type ThemeMode } from './theme'
// The vectors live once in the repository and every SDK tests against the same file.
import raw from '../../../sdk/theme-vectors.json'

const vectors = raw as unknown as {
  mode: ThemeMode
  /** The code level alone (no server theme). */
  input?: Record<string, string>
  /** Two levels: the code (SDK) and the server (panel). */
  code?: Record<string, string>
  server?: Record<string, string>
  tokens: Record<string, string>
  derived: Record<string, unknown>
  failed_checks: string[]
}[]

describe('resolveTheme', () => {
  it('has vectors to check', () => {
    expect(vectors.length).toBeGreaterThanOrEqual(12)
  })
  for (const v of vectors) {
    const name = v.input ? JSON.stringify(v.input) : `code ${JSON.stringify(v.code)} server ${JSON.stringify(v.server)}`
    it(`${v.mode} ${name}`, () => {
      const th = resolveTheme(v.mode, mergeLevels(v.input ?? v.code, v.server))
      expect(th.tokens).toEqual(v.tokens)
      expect(th.derived).toEqual(v.derived)
      expect(th.failedChecks).toEqual(v.failed_checks)
    })
  }
  it('uses snake_case token names, as on the wire', () => {
    for (const v of vectors) {
      for (const k of [...Object.keys({ ...v.input, ...v.code, ...v.server }), ...Object.keys(v.tokens), ...Object.keys(v.derived)]) expect(k).toMatch(/^[a-z]+(_[a-z]+)*$/)
    }
  })
  it('resolves accent and accent_foreground as one pair', () => {
    const fg = (code: object, server: object) => resolveTheme('light', mergeLevels(code, server)).tokens.accent_foreground
    const server = { accent: '#F59E0B', accent_foreground: '#FFFFFF' }
    expect(fg({ accent: '#2563EB' }, server)).toBe('#FFFFFF')
    expect(fg({ accent: '#F59E0B' }, { accent_foreground: '#FFFFFF' })).toBe('#0E1222')
    expect(fg({ accent: '#F59E0B', accent_foreground: '#000000' }, server)).toBe('#000000')
    expect(fg({}, server)).toBe('#FFFFFF')
    expect(fg({}, { accent: '#F59E0B' })).toBe('#0E1222')
    expect(fg({ accent_foreground: '#000000' }, server)).toBe('#000000')
    expect(fg({ accent_foreground: '#000000' }, {})).toBe('#000000')
    expect(mergeLevels({ accent: '#2563EB' }, { accent_foreground: '#000000', text: '#111111' })).toEqual({ accent: '#2563EB', text: '#111111' })
  })
  it('passes every check with the defaults', () => {
    for (const mode of ['light', 'dark'] as const) expect(resolveTheme(mode).report.every((c) => c.ok)).toBe(true)
  })
  it('reads a workspace appearance per mode, with the shared radius and font', () => {
    const a = { light: { accent: '#2563EB' }, corner_radius: 12, font_family: 'Inter' }
    const light = resolveTheme('light', themeInput(a, 'light'))
    const dark = resolveTheme('dark', themeInput(a, 'dark'))
    expect(light.tokens.accent).toBe('#2563EB')
    expect(dark.tokens.accent).toBe('#3FB9A7')
    expect([light.radius, dark.radius, light.fontFamily]).toEqual([12, 12, 'Inter'])
    expect(resolveTheme('light', themeInput({}, 'light')).radius).toBe(8)
  })
})
