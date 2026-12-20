import { describe, expect, it } from 'vitest'
import type { ReactNode } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { I18nProvider, type Locale } from '@/i18n'
import { RetentionFields, fromRetentionForm, sameRetention, toRetentionForm } from '@/components/doc/retention'

const html = (node: ReactNode, locale: Locale = 'en') => renderToStaticMarkup(<I18nProvider locale={locale}>{node}</I18nProvider>)

describe('evidence retention form', () => {
  it('reads the setting into the form and back', () => {
    expect(toRetentionForm('none')).toEqual({ keep: false, years: '10', basis: 'Evidence of the decision' })
    expect(toRetentionForm({ years: 3, basis: 'Sözleşme delili' })).toEqual({ keep: true, years: '3', basis: 'Sözleşme delili' })
    expect(fromRetentionForm({ keep: false, years: '7', basis: 'x' })).toEqual({ value: 'none' })
    expect(fromRetentionForm({ keep: true, years: ' 12 ', basis: '  Dava  ' })).toEqual({ value: { years: 12, basis: 'Dava' } })
  })

  it('refuses years outside 1-100, a missing basis and a long basis', () => {
    for (const years of ['0', '101', '2.5', '', 'ten', '-1']) {
      expect(fromRetentionForm({ keep: true, years, basis: 'b' })).toEqual({ error: 'retention.badYears' })
    }
    expect(fromRetentionForm({ keep: true, years: '10', basis: 'ş'.repeat(201) })).toEqual({ error: 'retention.longBasis' })
    expect(fromRetentionForm({ keep: true, years: '10', basis: '   ' })).toEqual({ error: 'retention.basisRequired' })
    expect(fromRetentionForm({ keep: true, years: '10', basis: 'ş'.repeat(200) })).toEqual({ value: { years: 10, basis: 'ş'.repeat(200) } })
  })

  it('compares settings', () => {
    expect(sameRetention('none', 'none')).toBe(true)
    expect(sameRetention('none', { years: 10, basis: '' })).toBe(false)
    expect(sameRetention({ years: 10, basis: 'a' }, { years: 10, basis: 'a' })).toBe(true)
    expect(sameRetention({ years: 10, basis: 'a' }, { years: 10, basis: 'b' })).toBe(false)
  })

  it('shows years and basis only when evidence is kept, and tells non-admins why it is locked', () => {
    const kept = html(<RetentionFields value={{ keep: true, years: '10', basis: 'b' }} onChange={() => {}} />)
    expect(kept).toContain('Retention (years)')
    expect(kept).toContain('value="b"')
    expect(kept).toContain('Changes apply to decisions recorded from now on.')
    const none = html(<RetentionFields value={{ keep: false, years: '10', basis: '' }} onChange={() => {}} />)
    expect(none).not.toContain('Retention (years)')
    expect(none).toContain('deletes the text they were shown')
    const locked = html(<RetentionFields value={{ keep: true, years: '10', basis: '' }} onChange={() => {}} disabled />, 'tr')
    expect(locked).toContain('disabled')
    // The switch is muted when disabled, on or off.
    expect(locked).toMatch(/<button[^>]*role="switch"[^>]*disabled=""[^>]*class="[^"]*disabled:data-\[state=checked\]:bg-muted/)
    expect(locked).toContain('yalnızca Yöneticiler')
    const bad = html(<RetentionFields value={{ keep: true, years: '0', basis: '' }} onChange={() => {}} error="retention.badYears" />)
    expect(bad).toContain('aria-invalid="true"')
    expect(bad).toContain('from 1 to 100')
  })
})
