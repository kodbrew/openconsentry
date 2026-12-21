import { describe, expect, it } from 'vitest'
import type { ReactNode } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { Tooltip } from 'radix-ui'
import { ApiError } from '@/lib/api'
import { I18nProvider, type Locale } from '@/i18n'
import {
  amountToMinor,
  emptyItem,
  fromForm,
  labelTokens,
  mapServerError,
  minorToAmount,
  toDeclaration,
  toForm,
  usedNames,
  validateItems,
  type Declaration,
  type ItemForm,
} from '@/lib/placeholders'
import { ItemCard, VariablesCard } from '@/components/doc/variables'

const html = (node: ReactNode, locale: Locale = 'en') =>
  renderToStaticMarkup(
    <I18nProvider locale={locale}>
      <Tooltip.Provider>{node}</Tooltip.Provider>
    </I18nProvider>,
  )

/** One variable of each type, as a sales contract would declare them. */
const contract: Declaration = {
  format_version: 1,
  items: [
    { name: 'product', type: 'text', required: true, personal: false, max_length: 120, example: 'Pro plan' },
    { name: 'seats', type: 'integer', required: false, personal: false, example: 12 },
    { name: 'price', type: 'money', required: true, personal: false, currencies: ['TRY', 'USD'], example: { minor: 14900, currency: 'TRY' } },
    { name: 'start', type: 'date', required: true, personal: false, display: 'long', example: '2026-12-10' },
    {
      name: 'period',
      type: 'enum',
      required: true,
      personal: false,
      options: [
        { key: 'month_3', labels: { tr: 'her 3 ayda bir', en: 'every 3 months' } },
        { key: 'year', labels: { tr: 'yılda bir', en: 'once a year' } },
      ],
      example: 'month_3',
    },
    {
      name: 'buyer',
      type: 'text',
      required: true,
      personal: true,
      max_length: 200,
      example: 'Ayşe Yılmaz',
      labels: { tr: 'Alıcı adı', en: 'Buyer name' },
    },
  ],
}

const form = (p: Partial<ItemForm>): ItemForm => ({ ...emptyItem(p.type), name: 'x', example: '', ...p })

describe('declaration form', () => {
  it('reads a declaration and gives the same declaration back', () => {
    const forms = contract.items.map(toForm)
    expect(validateItems(forms)).toEqual({})
    expect(toDeclaration(forms)).toEqual(contract)
  })

  it('writes money examples in minor units of the currency', () => {
    expect(minorToAmount(14900, 'TRY')).toBe('149.00')
    expect(minorToAmount(5, 'KWD')).toBe('0.005')
    expect(minorToAmount(1500, 'JPY')).toBe('1500')
    expect(amountToMinor('149,9', 'TRY')).toBe(14990)
    expect(amountToMinor('1.234', 'KWD')).toBe(1234)
    expect(amountToMinor('1.5', 'JPY')).toBeNull()
    expect(amountToMinor('1.999', 'EUR')).toBeNull()
    expect(amountToMinor('-1', 'EUR')).toBeNull()
    expect(fromForm(form({ type: 'money', currencies: ['EUR'], example: '9.5', exampleCurrency: 'EUR' })).example).toEqual({ minor: 950, currency: 'EUR' })
  })

  it('checks names like the server', () => {
    const errs = (name: string) => validateItems([form({ name })])
    expect(errs('price')).toEqual({})
    for (const bad of ['', 'Price', '1price', 'pri ce', 'fiyat_ç', 'a'.repeat(41)]) {
      const f = form({ name: bad })
      expect(validateItems([f])[f.id]?.name, bad).toEqual({ key: 'ph.err.name' })
    }
    const a = form({ name: 'price' })
    const b = form({ name: 'price' })
    expect(validateItems([a, b])[b.id].name).toEqual({ key: 'ph.err.nameTaken' })
    const many = Array.from({ length: 31 }, (_, i) => form({ name: `v${i}` }))
    expect(validateItems(many)[''].items).toEqual({ key: 'ph.err.tooMany', vars: { n: 30 } })
  })

  it('checks each type’s rules and example', () => {
    const one = (p: Partial<ItemForm>) => {
      const f = form(p)
      return validateItems([f])[f.id] ?? {}
    }
    expect(one({ type: 'text', maxLength: '0' }).max_length).toBeDefined()
    expect(one({ type: 'text', maxLength: '1001' }).max_length).toBeDefined()
    expect(one({ type: 'text', maxLength: '5', example: 'too long' }).example).toEqual({ key: 'ph.err.exampleText', vars: { n: 5 } })
    expect(one({ type: 'text', example: ' padded' }).example).toBeDefined()
    expect(one({ type: 'text', example: 'zero' + String.fromCharCode(0x200b) + 'width' }).example).toBeDefined()
    expect(one({ type: 'integer', example: '12' })).toEqual({})
    expect(one({ type: 'integer', example: '012' }).example).toEqual({ key: 'ph.err.exampleInteger' })
    expect(one({ type: 'integer', example: '9007199254740993' }).example).toBeDefined()
    expect(one({ type: 'money', currencies: [] }).currencies).toEqual({ key: 'ph.err.currencies' })
    expect(one({ type: 'money', currencies: ['TRY'], example: '1.234', exampleCurrency: 'TRY' }).example).toBeDefined()
    expect(one({ type: 'money', currencies: ['TRY'], example: '10', exampleCurrency: 'USD' }).example).toBeDefined()
    expect(one({ type: 'date', example: '2026-02-30' }).example).toEqual({ key: 'ph.err.exampleDate' })
    expect(one({ type: 'date', example: '2026-02-28' })).toEqual({})
    const opts = (o: ItemForm['options']) => one({ type: 'enum', options: o })
    expect(opts([])).toHaveProperty('options')
    expect(opts([{ id: 'a', key: 'Bad Key', tr: 'x', en: '' }])).toHaveProperty(['options.0.key'])
    expect(opts([{ id: 'a', key: 'k', tr: '', en: '' }])).toHaveProperty(['options.0.labels'])
    expect(opts([{ id: 'a', key: 'k', tr: 'x', en: '' }, { id: 'b', key: 'k', tr: 'y', en: '' }])).toHaveProperty(['options.1.key'])
    expect(one({ type: 'enum', options: [{ id: 'a', key: 'k', tr: 'x', en: 'x' }], example: 'other' }).example).toEqual({ key: 'ph.err.exampleEnum' })
  })

  it('checks labels like the server and keeps only the workspace’s languages', () => {
    const label = (tr: string) => {
      const f = form({ labels: { tr, en: '' } })
      return validateItems([f])[f.id]?.['labels.tr']
    }
    expect(label('')).toBeUndefined()
    expect(label('Alıcı adı')).toBeUndefined()
    const bad = { key: 'ph.err.itemLabel', vars: { n: 60 } }
    expect(label('x'.repeat(61))).toEqual(bad)
    expect(label('Alıcı' + String.fromCharCode(7))).toEqual(bad)
    expect(label('Alıcı {{buyer}}')).toEqual(bad)
    expect(label(' Alıcı')).toEqual(bad)
    const buyer = toForm(contract.items[5])
    expect(buyer.labels).toEqual({ tr: 'Alıcı adı', en: 'Buyer name' })
    expect(fromForm(buyer, ['tr']).labels).toEqual({ tr: 'Alıcı adı' })
    expect(fromForm({ ...buyer, labels: { tr: '', en: '' } }).labels).toBeUndefined()
  })

  it('has a label input per language of the workspace', () => {
    const f = toForm(contract.items[5])
    const card = (langs: string[]) =>
      html(<ItemCard form={f} open onToggle={() => {}} errors={{}} readOnly={false} locked={false} used={[]} langs={langs} onChange={() => {}} onRemove={() => {}} />, 'tr')
    const both = card(['tr', 'en'])
    expect(both).toContain('>Türkçe<')
    expect(both).toContain('>İngilizce<')
    expect(both).toContain('value="Alıcı adı"')
    expect(both).toContain('value="Buyer name"')
    const tr = card(['tr', 'de'])
    expect(tr).toContain('>Türkçe<')
    expect(tr).not.toContain('value="Buyer name"')
    expect(tr).not.toContain('Almanca')
  })
})

describe('server errors', () => {
  const forms = contract.items.map(toForm)
  const id = (name: string) => forms.find((f) => f.name === name)!.id

  it('puts a declaration error at its variable and field', () => {
    const e = new ApiError(400, 'placeholder_declaration_invalid', 'placeholders: the tr label of option "year" is not valid', {
      field: 'items[4].options[1].labels.tr',
      name: 'period',
    })
    expect(mapServerError(e, forms)).toMatchObject({ id: id('period'), field: 'options.1.labels' })
    const cur = new ApiError(400, 'placeholder_declaration_invalid', 'x', { field: 'items[2].currencies[0]', name: 'price' })
    expect(mapServerError(cur, forms)).toMatchObject({ id: id('price'), field: 'currencies', error: { key: 'ph.err.currencies' } })
    const ex = new ApiError(400, 'placeholder_declaration_invalid', 'x', { field: 'items[1].example', name: 'seats' })
    expect(mapServerError(ex, forms)).toMatchObject({ id: id('seats'), field: 'example' })
    const label = new ApiError(400, 'placeholder_declaration_invalid', 'x', { field: 'items[5].labels.en', name: 'buyer', language: 'en', reason: 'too_long' })
    expect(mapServerError(label, forms)).toMatchObject({ id: id('buyer'), field: 'labels.en', error: { key: 'ph.err.itemLabel', vars: { n: 60 } } })
    const lang = new ApiError(400, 'placeholder_declaration_invalid', 'x', { field: 'items[5].labels', name: 'buyer', language: 'tr' })
    expect(mapServerError(lang, forms)).toMatchObject({ id: id('buyer'), field: 'labels.tr', error: { key: 'ph.err.itemLabelLang', vars: { lang: 'tr' } } })
    const list = new ApiError(400, 'placeholder_declaration_invalid', 'at most 30 placeholders per version', { field: 'items' })
    expect(mapServerError(list, forms)).toEqual({ id: null, field: 'items', error: { text: 'at most 30 placeholders per version' } })
  })

  it('puts a text error at the variable it names, with the language', () => {
    const split = new ApiError(422, 'placeholder_malformed', 'x', { reason: 'split', language: 'tr', name: 'price' })
    expect(mapServerError(split, forms)).toEqual({
      id: id('price'),
      field: 'name',
      language: 'tr',
      error: { key: 'ph.reason.split', vars: { token: '{{price}}', lang: 'tr' } },
    })
    // An undeclared name has no variable: the error is about the text.
    const undeclared = new ApiError(422, 'placeholder_malformed', 'x', { reason: 'undeclared', language: 'en', name: 'total' })
    expect(mapServerError(undeclared, forms)).toMatchObject({ id: null, error: { key: 'ph.reason.undeclared' } })
    const mismatch = new ApiError(422, 'placeholder_language_mismatch', 'x', { reason: 'missing', language: 'en', name: 'period' })
    expect(mapServerError(mismatch, forms)).toMatchObject({ id: id('period'), error: { key: 'ph.reason.missing' } })
    const odd = new ApiError(422, 'placeholder_malformed', 'something new', { reason: 'future_reason', language: 'tr' })
    expect(mapServerError(odd, forms)?.error).toEqual({ text: 'something new' })
  })

  it('puts a preview error at the example', () => {
    const missing = new ApiError(400, 'placeholder_missing', 'x', { name: 'buyer', missing: ['buyer'] })
    expect(mapServerError(missing, forms)).toMatchObject({ id: id('buyer'), field: 'example', error: { key: 'ph.err.needsExample' } })
    expect(mapServerError(new ApiError(409, 'stale_revision', 'x'), forms)).toBeNull()
    expect(mapServerError(new Error('offline'), forms)).toBeNull()
  })

  it('shows the error next to the field, in the panel’s language', () => {
    const f = forms.find((x) => x.name === 'period')!
    const err = mapServerError(new ApiError(400, 'placeholder_declaration_invalid', 'x', { field: 'items[4].options[1].labels.tr' }), forms)!
    const out = html(<ItemCard form={f} open onToggle={() => {}} errors={{ [err.field]: err.error }} readOnly={false} locked={false} used={['tr']} onChange={() => {}} onRemove={() => {}} />, 'tr')
    expect(out).toContain('En az bir dilde')
    expect(out).toContain('Kullanıldığı yer: Türkçe')
    // The option row with the problem is marked invalid.
    expect(out.match(/aria-invalid="true"/g)?.length).toBe(2)
  })
})

describe('published versions', () => {
  it('shows the frozen declaration without ways to change it', () => {
    const out = html(<VariablesCard declaration={contract} readOnly frozen onOpen={() => {}} />)
    for (const it of contract.items) expect(out).toContain(`>${it.name}<`)
    expect(out).toContain('Published: the variables cannot change.')
    expect(out).toContain('>View<')
    expect(out).not.toContain('Add variable')
    expect(out).toContain('Personal data')
  })

  it('shows a variable by its label, with the key under it', () => {
    const en = html(<VariablesCard declaration={contract} readOnly onOpen={() => {}} />)
    expect(en.indexOf('>Buyer name<')).toBeGreaterThan(-1)
    expect(en.indexOf('>Buyer name<')).toBeLessThan(en.indexOf('>buyer<'))
    const tr = html(<VariablesCard declaration={contract} readOnly onOpen={() => {}} />, 'tr')
    expect(tr).toContain('>Alıcı adı<')
    expect(tr).not.toContain('>Buyer name<')
    // Without labels the key alone is the main line.
    expect(en.match(/>product</g)?.length).toBe(1)
  })

  it('opens every field read-only', () => {
    const f = toForm(contract.items[4])
    const out = html(<ItemCard form={f} open onToggle={() => {}} errors={{}} readOnly locked used={[]} onChange={() => {}} onRemove={() => {}} />)
    const inputs = out.match(/<input[^>]*>/g) ?? []
    expect(inputs.length).toBeGreaterThan(4)
    for (const i of inputs) expect(i).toContain('disabled')
    expect(out).not.toContain('Remove')
    expect(out).not.toContain('Add option')
    expect(out).toContain('every 3 months')
  })

  it('labels each variable of a published text as [label] or [name]', () => {
    const body = '<p>Fiyat {{price}}, <b>{{period}}</b> ödenir. {{ x }} {{buyer}}</p>'
    expect(labelTokens(body, contract, 'tr')).toBe(
      '<p>Fiyat <span class="oc-ph">[price]</span>, <b><span class="oc-ph">[period]</span></b> ödenir. {{ x }} <span class="oc-ph">[Alıcı adı]</span></p>',
    )
    expect(labelTokens(body, null, 'tr')).toBe(body)
    const odd: Declaration = { format_version: 1, items: [{ name: 'buyer', type: 'text', required: true, personal: false, labels: { en: 'A <b>&</b>' } }] }
    expect(labelTokens('<p>{{buyer}}</p>', odd, 'en')).toBe('<p><span class="oc-ph">[A &lt;b&gt;&amp;&lt;/b&gt;]</span></p>')
    expect(usedNames(body)).toEqual(['price', 'period', 'buyer'])
  })
})
