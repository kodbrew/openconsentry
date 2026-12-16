import { describe, expect, it } from 'vitest'
import { resolveTheme, themeInput, type ThemeMode } from './theme'
// The vectors live once in the repository and every SDK tests against the same file.
import raw from '../../../sdk/theme-vectors.json'

const vectors = raw as unknown as {
  mode: ThemeMode
  input: Record<string, string>
  tokens: Record<string, string>
  derived: Record<string, unknown>
  failed_checks: string[]
}[]

describe('resolveTheme', () => {
  it('has vectors to check', () => {
    expect(vectors.length).toBeGreaterThan(0)
  })
  for (const v of vectors) {
    it(`${v.mode} ${JSON.stringify(v.input)}`, () => {
      const th = resolveTheme(v.mode, v.input)
      expect(th.tokens).toEqual(v.tokens)
      expect(th.derived).toEqual(v.derived)
      expect(th.failedChecks).toEqual(v.failed_checks)
    })
  }
  it('uses snake_case token names, as on the wire', () => {
    for (const v of vectors) {
      for (const k of [...Object.keys(v.input), ...Object.keys(v.tokens), ...Object.keys(v.derived)]) expect(k).toMatch(/^[a-z]+(_[a-z]+)*$/)
    }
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
