// @vitest-environment happy-dom
import { afterEach, describe, expect, it } from 'vitest'
import { Editor } from '@tiptap/core'
import { legalExtensions } from '@/components/editor'
import { chipHTML, refreshChips, storedHTML, VARIABLE, type DeclaredNames } from '@/components/variable-node'

const editors: Editor[] = []
afterEach(() => {
  for (const e of editors.splice(0)) e.destroy()
})

function open(html: string, names: string[] | null = null, declared: DeclaredNames = { names: names && new Set(names), labels: new Map(), undeclaredHint: 'not declared' }) {
  const element = document.createElement('div')
  document.body.append(element)
  const editor = new Editor({ element, extensions: legalExtensions(declared), content: chipHTML(html) })
  editors.push(editor)
  return editor
}

const chips = (e: Editor) => {
  const out: string[] = []
  e.state.doc.descendants((n) => {
    if (n.type.name === VARIABLE) out.push(n.attrs.name as string)
  })
  return out
}
const saved = (e: Editor) => storedHTML(e.state.doc, e.schema)

describe('variable chips', () => {
  it('loads {{x}} as a chip and saves it as {{x}} again', () => {
    const e = open('<p>Fiyat {{price}}, <strong>{{period}}</strong> ödenir. Again {{price}}.</p>')
    expect(chips(e)).toEqual(['price', 'period', 'price'])
    expect(e.state.doc.textContent).not.toContain('{{')
    expect(saved(e)).toBe('<p>Fiyat {{price}}, <strong>{{period}}</strong> ödenir. Again {{price}}.</p>')
  })

  it('keeps a chip inside a link and leaves link addresses alone', () => {
    const html = '<p><a target="_blank" rel="noreferrer" href="https://shop.example.com/?p={{price}}">{{price}}</a></p>'
    const e = open(html)
    expect(chips(e)).toEqual(['price'])
    expect(saved(e)).toBe(html)
  })

  it('leaves what is not a token as text', () => {
    const html = '<p>{{ price }} {{Price}} {"a":{"b":1}} }} {{unclosed</p>'
    const e = open(html)
    expect(chips(e)).toEqual([])
    expect(saved(e)).toBe(html)
  })

  it('turns typed braces into a chip once they close', () => {
    const e = open('<p>Total:</p>')
    e.commands.focus('end')
    for (const ch of '{{total}}') e.commands.insertContent(ch)
    expect(chips(e)).toEqual(['total'])
    expect(saved(e)).toBe('<p>Total:{{total}}</p>')
  })

  it('turns pasted text and HTML into chips', () => {
    const e = open('<p></p>')
    e.commands.focus('end')
    e.view.pasteText('Pay {{price}} now ')
    e.view.pasteHTML('<p>by <em>{{start}}</em></p>')
    expect(chips(e)).toEqual(['price', 'start'])
    expect(saved(e)).toBe('<p>Pay {{price}} now by <em>{{start}}</em></p>')
  })

  it('formatting cannot split a chip', () => {
    const e = open('<p>Fiyat {{price}} ödenir</p>')
    // Select from inside the word before the chip to the middle of the text after it, then make it bold.
    e.chain().setTextSelection({ from: 4, to: 12 }).toggleBold().run()
    const html = saved(e)
    expect(html).toContain('{{price}}')
    expect(html).toMatch(/<strong>[^<]*\{\{price\}\}[^<]*<\/strong>/)
    expect(chips(e)).toEqual(['price'])
  })

  it('removes a chip whole with one Backspace', () => {
    const e = open('<p>A {{price}}</p>')
    e.commands.focus('end')
    e.commands.deleteRange({ from: e.state.doc.content.size - 2, to: e.state.doc.content.size - 1 })
    expect(chips(e)).toEqual([])
    expect(saved(e)).toBe('<p>A </p>')
  })

  it('marks chips whose name is not declared', () => {
    const e = open('<p>{{price}} {{total}}</p>', ['price'])
    const marked = Array.from(e.view.dom.querySelectorAll('.oc-chip')).map((el) => [el.getAttribute('data-oc-ph'), el.classList.contains('oc-chip-undeclared')])
    expect(marked).toEqual([
      ['price', false],
      ['total', true],
    ])
  })

  it('shows nothing as undeclared while nothing is declared', () => {
    const e = open('<p>{{price}} {{total}}</p>', null)
    expect(e.view.dom.querySelectorAll('.oc-chip-undeclared').length).toBe(0)
  })

  it('shows a declared label on the chip and still saves {{name}}', () => {
    const declared: DeclaredNames = { names: new Set(['buyer', 'price']), labels: new Map(), undeclaredHint: 'not declared' }
    const e = open('<p>{{buyer}} pays {{price}}.</p>', null, declared)
    const shown = () => Array.from(e.view.dom.querySelectorAll('.oc-chip')).map((el) => [el.textContent, el.getAttribute('title')])
    expect(shown()).toEqual([
      ['{ }buyer', null],
      ['{ }price', null],
    ])
    declared.labels = new Map([['buyer', 'Alıcı adı']])
    refreshChips(e)
    expect(shown()).toEqual([
      ['{ }Alıcı adı', '{{buyer}}'],
      ['{ }price', null],
    ])
    expect(saved(e)).toBe('<p>{{buyer}} pays {{price}}.</p>')
  })
})
