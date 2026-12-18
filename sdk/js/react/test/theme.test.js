// The theme resolver against the shared vectors, the merge order, the contrast
// maths and the CSS variables.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import {
  autoForeground,
  contrastRatio,
  contrastWarning,
  defaultTheme,
  fromServerTheme,
  mergeThemes,
  mixColors,
  resolveTheme,
  validateTheme,
  wireName,
  themeVariables,
  fontStack,
  consentStylesheet,
  cssFontName,
} from '../dist/theme.js'
import * as root from '../dist/index.js'

const vectors = JSON.parse(readFileSync(new URL('../../../theme-vectors.json', import.meta.url), 'utf8'))

/** The SDK's names as the wire writes them (accentForeground → accent_foreground), recursively. */
const wire = (o) =>
  o && typeof o === 'object' && !Array.isArray(o) ? Object.fromEntries(Object.entries(o).map(([k, v]) => [wireName(k), wire(v)])) : o

/** A mode's colours from the wire as the code level passes them (accent_foreground → accentForeground). */
const camel = (o) => Object.fromEntries(Object.entries(o ?? {}).map(([k, v]) => [k.replace(/_([a-z])/g, (_, c) => c.toUpperCase()), v]))

test('theme-vectors.json (snake_case): tokens, derived colours and failed checks match exactly', () => {
  assert.ok(vectors.length >= 12)
  for (const v of vectors) {
    // `input` is the code level alone; `code` and `server` are two levels.
    const code = { [v.mode]: camel(v.input ?? v.code) }
    const server = fromServerTheme({ [v.mode]: v.server ?? {} })
    const r = resolveTheme(v.mode, mergeThemes(code, server))
    const name = `${v.mode} ${JSON.stringify(v.input ?? { code: v.code, server: v.server })}`
    assert.deepEqual(wire(r.tokens), v.tokens, name)
    assert.deepEqual(wire(r.derived), v.derived, name)
    const failed = r.report.filter((c) => !c.ok).map((c) => `${wireName(c.fg)} on ${wireName(c.bg)} ${c.ratio.toFixed(2)}:1 < ${c.min}:1`)
    assert.deepEqual(failed, v.failed_checks, name)
  }
})

test('accent and accentForeground resolve as one pair', () => {
  const fg = (...levels) => resolveTheme('light', mergeThemes(...levels)).tokens.accentForeground
  const server = fromServerTheme({ light: { accent: '#F59E0B', accent_foreground: '#FFFFFF' } })
  // Code sets the accent only: the server's foreground is ignored and one is computed.
  assert.equal(fg({ light: { accent: '#2563EB' } }, server), '#FFFFFF')
  assert.equal(fg({ light: { accent: '#F59E0B' } }, fromServerTheme({ light: { accent_foreground: '#FFFFFF' } })), '#0E1222')
  // Code sets both: the code's pair.
  assert.equal(fg({ light: { accent: '#F59E0B', accentForeground: '#000000' } }, server), '#000000')
  // Code sets neither: the server's pair; the server's accent alone gets a computed foreground.
  assert.equal(fg({}, server), '#FFFFFF')
  assert.equal(fg({}, fromServerTheme({ light: { accent: '#F59E0B' } })), '#0E1222')
  // Code sets the foreground only: used with the accent in effect.
  assert.equal(fg({ light: { accentForeground: '#000000' } }, server), '#000000')
  assert.equal(fg({ light: { accentForeground: '#000000' } }), '#000000')
  // Per mode: a dark accent in code leaves the light pair of the server alone.
  const m = mergeThemes({ dark: { accent: '#2563EB' } }, server)
  assert.deepEqual(m.light, { accent: '#F59E0B', accentForeground: '#FFFFFF' })
  assert.deepEqual(m.dark, { accent: '#2563EB' })
  // Nested code levels follow the same rule, and merging is associative.
  const a = { light: { accent: '#2563EB' } }
  const b = { light: { accentForeground: '#000000', text: '#111111' } }
  assert.deepEqual(mergeThemes(a, mergeThemes(b, server)), mergeThemes(a, b, server))
  assert.deepEqual(mergeThemes(a, b, server).light, { accent: '#2563EB', text: '#111111' })
})

test('the theme module has no DOM or React dependency; the root export leaves its maths out', () => {
  const src = readFileSync(new URL('../dist/theme.js', import.meta.url), 'utf8')
  // Its only import is the stylesheet, a string.
  assert.deepEqual(src.match(/^import .*$/gm), ["import { css } from './styles.js';"])
  assert.doesNotMatch(readFileSync(new URL('../dist/styles.js', import.meta.url), 'utf8'), /^import /m)
  for (const name of ['resolveTheme', 'mergeThemes', 'mixColors', 'autoForeground', 'wireName', 'themeVariables', 'fontStack', 'consentStylesheet'])
    assert.equal(root[name], undefined, name)
  // What left the root is in /theme, for server rendering and shadow DOM.
  assert.match(fontStack('Inter'), /^"Inter",/)
  assert.match(consentStylesheet, /\.oc-gate/)
})

test('contrast maths: WCAG ratios and mixing', () => {
  assert.equal(contrastRatio('#000000', '#FFFFFF'), 21)
  assert.equal(contrastRatio('#FFFFFF', '#FFFFFF'), 1)
  assert.equal(contrastRatio('#0E7A6D', '#FFFFFF').toFixed(2), '5.22')
  assert.equal(contrastRatio('#3FB9A7', '#151A2E').toFixed(2), '7.14')
  assert.equal(contrastRatio('#596178', '#F5F6F8').toFixed(2), '5.70')
  assert.equal(contrastRatio('#7A8297', '#FFFFFF').toFixed(2), '3.84')
  assert.equal(mixColors('#000000', '#FFFFFF', 0), '#000000')
  assert.equal(mixColors('#000000', '#FFFFFF', 1), '#FFFFFF')
  assert.equal(mixColors('#000000', '#FFFFFF', 0.5), '#808080', 'rounded half up: 127.5 gives 128')
  assert.equal(autoForeground('#2563EB'), '#FFFFFF')
  assert.equal(autoForeground('#F59E0B'), '#0E1222')
  assert.equal(autoForeground('#777777'), '#000000')
})

test('the defaults pass every check in both modes', () => {
  assert.deepEqual(validateTheme(), [])
  assert.deepEqual(validateTheme({ light: defaultTheme.light, dark: defaultTheme.dark }), [])
})

test('validateTheme lists the failed checks per mode, and the warning reads as documented', () => {
  const failed = validateTheme({ light: { accent: '#F59E0B', accentForeground: '#FFFFFF' } })
  assert.equal(failed.length, 1)
  assert.equal(failed[0].mode, 'light')
  assert.equal(contrastWarning(failed[0]), '[OpenConsentry] theme: accent_foreground on accent is 2.15:1, needs 4.5:1')
  assert.equal(contrastWarning(failed[0], 'light'), '[OpenConsentry] theme: accent_foreground on accent is 2.15:1, needs 4.5:1 (light)')
})

test('merge: code over server over defaults, token by token', () => {
  const server = fromServerTheme({ light: { accent: '#2563EB', text: '#111111' }, dark: { surface: '#000000' }, corner_radius: 12, font_family: 'Inter' })
  assert.deepEqual(server, { light: { accent: '#2563EB', text: '#111111' }, dark: { surface: '#000000' }, cornerRadius: 12, fontFamily: 'Inter' })
  const code = { light: { accent: '#F59E0B' }, cornerRadius: 4 }
  const m = mergeThemes(code, server)
  assert.deepEqual(m.light, { accent: '#F59E0B', text: '#111111' })
  assert.deepEqual(m.dark, { surface: '#000000' })
  assert.equal(m.cornerRadius, 4)
  assert.equal(m.fontFamily, 'Inter')
  const light = resolveTheme('light', m)
  assert.equal(light.tokens.accent, '#F59E0B')
  assert.equal(light.tokens.accentForeground, '#0E1222', 'derived for the accent that won')
  assert.equal(light.tokens.background, defaultTheme.light.background, 'unset falls through to the default')
  assert.equal(light.radius, 4)
  assert.equal(light.radiusLarge, 8)
  assert.equal(light.radiusSmall, 2)
  // null in code asks for the system font over the server's.
  assert.equal(mergeThemes({ fontFamily: null }, server).fontFamily, null)
  assert.equal(resolveTheme('light', mergeThemes({ fontFamily: null }, server)).fontFamily, null)
})

test('server theme: {} and missing are no theme; only valid values are kept', () => {
  assert.deepEqual(fromServerTheme({}), {})
  assert.deepEqual(fromServerTheme(undefined), {})
  assert.deepEqual(fromServerTheme(null), {})
  assert.deepEqual(fromServerTheme({ light: { accent: '#2563eb', border: 'red' }, corner_radius: 40, font_family: '' }), { light: { accent: '#2563EB' } })
  assert.deepEqual(resolveTheme('dark', fromServerTheme({})), resolveTheme('dark'))
})

test('server theme: snake_case keys map to the tokens; camelCase keys are ignored', () => {
  const t = fromServerTheme({
    light: { accent_foreground: '#0E1222', secondary_text: '#444444', accent: '#F59E0B' },
    dark: { accentForeground: '#FFFFFF', secondaryText: '#AAAAAA', cornerRadius: 3 },
    corner_radius: 6,
    font_family: 'Inter',
    cornerRadius: 20,
    fontFamily: 'Other',
  })
  assert.deepEqual(t, { light: { accent: '#F59E0B', accentForeground: '#0E1222', secondaryText: '#444444' }, cornerRadius: 6, fontFamily: 'Inter' })
  assert.deepEqual(fromServerTheme({ light: { accentForeground: '#FFFFFF' } }), {})
})

test('invalid code values fall through to the server and the defaults', () => {
  const m = mergeThemes({ light: { accent: 'blue' }, cornerRadius: -1, fontFamily: '   ' }, { light: { accent: '#2563EB' }, cornerRadius: 16 })
  assert.equal(m.light.accent, '#2563EB')
  assert.equal(m.cornerRadius, 16)
  assert.equal(m.fontFamily, undefined)
  assert.equal(resolveTheme('light', { cornerRadius: 30 }).radius, 8)
  assert.equal(resolveTheme('light', { cornerRadius: 24 }).radiusSmall, 6)
  assert.equal(resolveTheme('light', { cornerRadius: 0 }).radiusSmall, 2)
})

test('themeVariables: both modes, radii and the font stack', () => {
  const v = themeVariables({ light: { accent: '#F59E0B' }, cornerRadius: 12, fontFamily: 'IBM Plex Sans' })
  assert.equal(v['--oc-l-accent'], '#F59E0B')
  assert.equal(v['--oc-l-accent-fg'], '#0E1222')
  assert.equal(v['--oc-l-accent-text'], '#875F23')
  assert.equal(v['--oc-l-accent-edge'], '#B37819', 'a bright accent gets an accentLine edge')
  assert.equal(v['--oc-d-accent'], '#3FB9A7', 'dark keeps its default')
  assert.equal(v['--oc-d-accent-edge'], '#3FB9A7')
  assert.equal(v['--oc-l-scrim'], 'rgba(24,32,58,0.4)')
  assert.equal(v['--oc-d-scrim'], 'rgba(0,0,0,0.6)')
  assert.equal(v['--oc-radius'], '12px')
  assert.equal(v['--oc-radius-lg'], '16px')
  assert.equal(v['--oc-radius-sm'], '6px')
  assert.match(v['--oc-font'], /^"IBM Plex Sans",-apple-system/)
  assert.match(themeVariables({})['--oc-font'], /^-apple-system/)
})

test('fontStack escapes the family name: it stays one CSS string, even in a <style> element', () => {
  const sys = fontStack(null)
  assert.equal(fontStack('Inter'), `"Inter",${sys}`)
  assert.equal(fontStack('İnter Şans'), `"İnter Şans",${sys}`, 'Turkish letters stay as they are')
  assert.equal(fontStack("Open Sans 3.0, O'Neil_x-y"), `"Open Sans 3.0, O'Neil_x-y",${sys}`)
  assert.equal(cssFontName('a"b'), '"a\\22 b"')
  assert.equal(cssFontName('a\\b'), '"a\\5c b"')
  assert.equal(cssFontName('a\nb'), '"a\\a b"')
  const evil = cssFontName('x</style><script>alert(1)</script>')
  assert.equal(evil, '"x\\3c \\2f style\\3e \\3c script\\3e alert\\28 1\\29 \\3c \\2f script\\3e "')
  for (const bad of ['<', '>', '/', '"', '\\', '\n', ';', '}', '{']) assert.ok(!evil.slice(1, -1).replace(/\\[0-9a-f]+ /g, '').includes(bad), bad)
  assert.equal(fontStack('x'.repeat(101)), sys, 'a name over 100 characters falls back')
  assert.equal(fontStack('Ş'.repeat(100)), `"${'Ş'.repeat(100)}",${sys}`)
  assert.equal(fontStack(''), sys)
  // themeVariables uses the same helper.
  const v = themeVariables({ fontFamily: 'İnter Şans' })
  assert.equal(v['--oc-font'], `"İnter Şans",${sys}`)
})
