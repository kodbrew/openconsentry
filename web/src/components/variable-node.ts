// The editor's variable chip. A {{name}} placeholder is an inline atom while
// it is edited, so formatting cannot split it and Backspace removes it whole;
// it is stored as the plain text {{name}}, which is what the server checks.
import { Node, type Editor } from '@tiptap/core'
import { DOMSerializer, type Node as PMNode, type Schema } from '@tiptap/pm/model'
import { Plugin, PluginKey, type EditorState, type Transaction } from '@tiptap/pm/state'
import { Decoration, DecorationSet } from '@tiptap/pm/view'
import { NAME_RE, TOKEN_RE } from '@/lib/placeholders'

export const VARIABLE = 'ocVariable'

/** The names the editor knows as declared; null shows every chip as plain. */
export interface DeclaredNames {
  names: Set<string> | null
  /** The label a chip shows instead of its name, by name. */
  labels: Map<string, string>
  /** The tooltip of a chip whose name is not declared. */
  undeclaredHint: string
}

const scanKey = new PluginKey('ocVariableScan')
const marksKey = new PluginKey<DecorationSet>('ocVariableMarks')

/**
 * Turns every {{name}} written in one piece of text into a chip. Runs after
 * any change (typing the closing braces, pasting, loading a text) and when
 * asked with the scan meta. A token split by formatting ({{pri<b>ce</b>}})
 * is left as text: the server reports it as split.
 */
export function chipTokens(state: EditorState): Transaction | null {
  const type = state.schema.nodes[VARIABLE]
  const found: { from: number; to: number; name: string; node: PMNode }[] = []
  state.doc.descendants((node, pos) => {
    if (!node.isText || !node.text?.includes('{{')) return
    for (const m of node.text.matchAll(TOKEN_RE)) {
      found.push({ from: pos + m.index!, to: pos + m.index! + m[0].length, name: m[1], node })
    }
  })
  if (found.length === 0) return null
  const tr = state.tr
  for (let i = found.length - 1; i >= 0; i--) {
    const f = found[i]
    tr.replaceWith(f.from, f.to, type.create({ name: f.name }, null, f.node.marks))
  }
  return tr
}

/**
 * Marks the tokens of a stored text as chips before the editor reads it, so
 * loading a text is not an edit. Only text nodes are looked at.
 */
export function chipHTML(html: string): string {
  if (!html.includes('{{')) return html
  const doc = new DOMParser().parseFromString(`<body>${html}</body>`, 'text/html')
  const walker = doc.createTreeWalker(doc.body, NodeFilter.SHOW_TEXT)
  const texts: Text[] = []
  for (let n = walker.nextNode(); n; n = walker.nextNode()) if ((n as Text).data.includes('{{')) texts.push(n as Text)
  for (const t of texts) {
    const parts = t.data.split(new RegExp(TOKEN_RE.source))
    if (parts.length === 1) continue
    // split with one group alternates text, name, text, name, ..., text.
    const frag = doc.createDocumentFragment()
    parts.forEach((p, i) => {
      if (i % 2 === 0) {
        if (p) frag.append(doc.createTextNode(p))
      } else {
        const span = doc.createElement('span')
        span.setAttribute('data-oc-ph', p)
        span.textContent = `{{${p}}}`
        frag.append(span)
      }
    })
    t.replaceWith(frag)
  }
  return doc.body.innerHTML
}

/** Redraws the chips after the declaration changed. */
export function refreshChips(editor: Editor) {
  editor.view.dispatch(editor.state.tr.setMeta(marksKey, true).setMeta('addToHistory', false))
}

/**
 * The marks of each chip: undeclared ones, and the label a chip shows (as
 * data-label, so a changed label redraws the chip through the node view's update).
 */
function chipMarks(doc: PMNode, declared: DeclaredNames): DecorationSet {
  if (!declared.names && declared.labels.size === 0) return DecorationSet.empty
  const decos: Decoration[] = []
  doc.descendants((node, pos) => {
    if (node.type.name !== VARIABLE) return
    const name = node.attrs.name as string
    if (declared.names && !declared.names.has(name)) {
      decos.push(Decoration.node(pos, pos + node.nodeSize, { class: 'oc-chip-undeclared', title: declared.undeclaredHint }))
    } else if (declared.labels.has(name)) {
      decos.push(Decoration.node(pos, pos + node.nodeSize, { 'data-label': declared.labels.get(name)!, title: `{{${name}}}` }))
    }
  })
  return DecorationSet.create(doc, decos)
}

export function variableNode(declared: DeclaredNames) {
  return Node.create({
    name: VARIABLE,
    group: 'inline',
    inline: true,
    atom: true,
    selectable: true,
    draggable: false,

    addAttributes() {
      return {
        name: {
          default: '',
          parseHTML: (el: HTMLElement) => el.getAttribute('data-oc-ph') ?? '',
          renderHTML: (attrs: { name: string }) => ({ 'data-oc-ph': attrs.name }),
        },
      }
    },

    // Copying a chip inside the editor keeps it a chip when pasted back.
    parseHTML() {
      return [{ tag: 'span[data-oc-ph]', getAttrs: (el: HTMLElement) => (NAME_RE.test(el.getAttribute('data-oc-ph') ?? '') ? null : false) }]
    },

    // The span is only a carrier for the copy buffer; storedHTML unwraps it.
    renderHTML({ node, HTMLAttributes }) {
      return ['span', HTMLAttributes, `{{${node.attrs.name}}}`]
    },

    renderText({ node }) {
      return `{{${node.attrs.name}}}`
    },

    addNodeView() {
      return ({ node }) => {
        const dom = document.createElement('span')
        dom.className = 'oc-chip'
        dom.contentEditable = 'false'
        dom.setAttribute('data-oc-ph', node.attrs.name as string)
        const brace = document.createElement('span')
        brace.className = 'oc-chip-brace'
        brace.setAttribute('aria-hidden', 'true')
        brace.textContent = '{ }'
        const text = document.createTextNode('')
        dom.append(brace, text)
        // A declared variable with a label in this language shows the label.
        const draw = (n: PMNode) => {
          const name = n.attrs.name as string
          const label = declared.names?.has(name) ? declared.labels.get(name) : undefined
          text.data = label ?? name
          dom.classList.toggle('oc-chip-label', !!label)
        }
        draw(node)
        return {
          dom,
          update: (n: PMNode) => {
            if (n.type.name !== VARIABLE) return false
            draw(n)
            return true
          },
        }
      }
    },

    addProseMirrorPlugins() {
      return [
        new Plugin({
          key: scanKey,
          appendTransaction: (trs, _old, state) => (trs.some((t) => t.docChanged) ? chipTokens(state) : null),
        }),
        new Plugin<DecorationSet>({
          key: marksKey,
          state: {
            init: (_, state) => chipMarks(state.doc, declared),
            apply: (tr, old, _oldState, state) => (tr.docChanged || tr.getMeta(marksKey) ? chipMarks(state.doc, declared) : old),
          },
          props: { decorations: (state) => marksKey.getState(state) },
        }),
      ]
    },
  })
}

/**
 * The HTML that is saved: the editor's HTML with each chip back to the plain
 * text {{name}}.
 */
export function storedHTML(doc: PMNode, schema: Schema): string {
  const html = document.implementation.createHTMLDocument('')
  const div = html.createElement('div')
  div.appendChild(DOMSerializer.fromSchema(schema).serializeFragment(doc.content, { document: html }))
  for (const el of Array.from(div.querySelectorAll('span[data-oc-ph]'))) el.replaceWith(html.createTextNode(el.textContent ?? ''))
  return div.innerHTML
}
