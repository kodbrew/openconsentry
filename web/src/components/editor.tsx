import { useEffect, useRef, useState, type CSSProperties, type ReactNode } from 'react'
import { EditorContent, useEditor, useEditorState, type Editor } from '@tiptap/react'
import StarterKit from '@tiptap/starter-kit'
import { TableKit } from '@tiptap/extension-table'
import { Popover as P } from 'radix-ui'
import {
  Bold,
  Braces,
  Columns3,
  Italic,
  Link2,
  List,
  ListOrdered,
  Plus,
  Redo2,
  Rows3,
  Table2,
  Trash2,
  Underline,
  Undo2,
  Unlink,
} from 'lucide-react'
import { useI18n } from '@/i18n'
import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/field'
import { Menu, MenuContent, MenuItem, MenuSeparator, MenuTrigger } from '@/components/ui/menu'
import { Select } from '@/components/ui/select'
import { Tip } from '@/components/ui/misc'
import type { PhItem } from '@/lib/placeholders'
import { chipHTML, refreshChips, storedHTML, VARIABLE, variableNode, type DeclaredNames } from '@/components/variable-node'

// Built once per editor, so the editor is not reconfigured on every render.
const baseExtensions = () => [
  StarterKit.configure({
    heading: { levels: [1, 2, 3, 4] },
    code: false,
    codeBlock: false,
    blockquote: false,
    horizontalRule: false,
    strike: false,
    link: { openOnClick: false, protocols: ['mailto', 'tel'], HTMLAttributes: { rel: 'noreferrer', target: '_blank' } },
  }),
  TableKit.configure({ table: { resizable: false } }),
]
/** The editor's extensions; declared tells the chips which names are declared. */
export const legalExtensions = (declared: DeclaredNames) => [...baseExtensions(), variableNode(declared)]

const editorProps = { attributes: { class: 'legal mx-auto min-h-[50vh] outline-none' } }

const isMac = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform)
const mod = isMac ? '⌘' : 'Ctrl+'

/** Number of words in a piece of legal HTML or plain text. */
export function countWords(text: string) {
  const m = text.match(/[\p{L}\p{N}]+(?:['’-][\p{L}\p{N}]+)*/gu)
  return m ? m.length : 0
}

/** The variables of the draft, for the toolbar's Insert variable menu and the chips. */
export interface EditorVariables {
  items: PhItem[]
  /** The language of the text: chips show the variable's label in it. */
  language?: string
  /** Opens the form for a new variable; insert puts the new one at the cursor once it is declared. */
  onNew?: (insert: (name: string) => void) => void
}

/**
 * Rich text editor for legal texts. It only produces what the server keeps:
 * paragraphs, headings, lists, tables and links. Anything else is stripped on save.
 * A {{name}} placeholder is an atomic chip while editing and plain {{name}} text when saved.
 *
 * onChange fires only for edits made in the editor, never when a new value is
 * loaded, so opening a draft can't mark it as changed.
 */
export function LegalEditor({
  value,
  onChange,
  readOnly,
  placeholder,
  header,
  toolbarEnd,
  stickyClassName = 'top-[calc(var(--band)+3.5rem)]',
  bodyClassName,
  onWords,
  variables,
}: {
  value: string
  onChange: (html: string) => void
  readOnly?: boolean
  placeholder?: string
  /** Rendered above the text, under the toolbar (the title field). */
  header?: ReactNode
  /** Rendered at the right end of the toolbar. */
  toolbarEnd?: ReactNode
  /** Tailwind classes that place the sticky toolbar under the page header. */
  stickyClassName?: string
  /** Classes for the box around the text (padding). */
  bodyClassName?: string
  onWords?: (n: number) => void
  /** Turns on the Insert variable menu; without it chips are still shown. */
  variables?: EditorVariables
}) {
  const { t } = useI18n()
  const last = useRef(value)
  const onChangeRef = useRef(onChange)
  onChangeRef.current = onChange
  const onWordsRef = useRef(onWords)
  onWordsRef.current = onWords
  const [initial] = useState(value)
  const [initialEditable] = useState(!readOnly)
  const [declared] = useState<DeclaredNames>(() => ({ names: null, labels: new Map(), undeclaredHint: '' }))
  const [extensions] = useState(() => legalExtensions(declared))

  const editor = useEditor({
    extensions,
    content: chipHTML(initial),
    editable: initialEditable,
    immediatelyRender: true,
    shouldRerenderOnTransaction: false,
    editorProps,
    onCreate: ({ editor }) => onWordsRef.current?.(countWords(editor.state.doc.textContent)),
    onUpdate: ({ editor, transaction }) => {
      if (!transaction.docChanged) return
      onWordsRef.current?.(countWords(editor.state.doc.textContent))
      const html = editor.isEmpty ? '' : storedHTML(editor.state.doc, editor.schema)
      if (html === last.current) return
      last.current = html
      onChangeRef.current(html)
    },
  })

  // Load a value that did not come from this editor (a reload after a conflict).
  useEffect(() => {
    if (!editor || value === last.current) return
    last.current = value
    editor.commands.setContent(chipHTML(value), { emitUpdate: false })
    onWordsRef.current?.(countWords(editor.state.doc.textContent))
  }, [editor, value])

  useEffect(() => {
    // The second argument keeps setEditable from announcing a change that never happened.
    editor?.setEditable(!readOnly, false)
  }, [editor, readOnly])

  // Chips show their label, and chips of names the declaration does not have
  // are marked once something is declared: before that every chip is plain.
  const lang = variables?.language ?? ''
  const shown =
    variables && variables.items.length > 0
      ? JSON.stringify(variables.items.map((i) => [i.name, i.labels?.[lang as keyof NonNullable<PhItem['labels']>] ?? '']))
      : null
  useEffect(() => {
    const pairs: [string, string][] = shown === null ? [] : JSON.parse(shown)
    declared.names = shown === null ? null : new Set(pairs.map(([n]) => n))
    declared.labels = new Map(pairs.filter(([, l]) => l !== ''))
    declared.undeclaredHint = t('ph.chipUndeclared')
    if (editor && !editor.isDestroyed) refreshChips(editor)
  }, [editor, shown, declared, t])

  const empty = useEditorState({ editor, selector: ({ editor: e }) => e?.isEmpty ?? true })

  return (
    <div className="oc-editor" data-empty={empty || undefined} style={{ '--oc-placeholder': JSON.stringify(placeholder ?? '') } as CSSProperties}>
      {!readOnly && editor && <Toolbar editor={editor} end={toolbarEnd} className={stickyClassName} variables={variables} />}
      {header}
      <div className={bodyClassName}>
        <EditorContent editor={editor} />
      </div>
    </div>
  )
}

type Block = 'p' | 'h2' | 'h3' | 'h4'

function Toolbar({ editor, end, className, variables }: { editor: Editor; end?: ReactNode; className?: string; variables?: EditorVariables }) {
  const { t } = useI18n()
  const s = useEditorState({
    editor,
    selector: ({ editor: e }) => ({
      block: (e.isActive('heading', { level: 2 })
        ? 'h2'
        : e.isActive('heading', { level: 3 })
          ? 'h3'
          : e.isActive('heading', { level: 4 })
            ? 'h4'
            : 'p') as Block,
      bold: e.isActive('bold'),
      italic: e.isActive('italic'),
      underline: e.isActive('underline'),
      ul: e.isActive('bulletList'),
      ol: e.isActive('orderedList'),
      link: e.isActive('link'),
      table: e.isActive('table'),
      undo: e.can().undo(),
      redo: e.can().redo(),
    }),
  })
  const chain = () => editor.chain().focus()
  const setBlock = (b: Block) => {
    if (b === 'p') chain().setParagraph().run()
    else chain().setHeading({ level: Number(b[1]) as 2 | 3 | 4 }).run()
  }

  return (
    <div
      role="toolbar"
      aria-label={t('doc.toolbar')}
      className={cn(
        'sticky z-10 flex items-center gap-0.5 overflow-x-auto border-b border-rule bg-sheet/95 px-2 py-1.5 backdrop-blur',
        '[scrollbar-width:none] [&::-webkit-scrollbar]:hidden',
        className,
      )}
    >
      <Tool label={t('editor.undo')} keys={`${mod}Z`} disabled={!s.undo} onClick={() => chain().undo().run()} icon={<Undo2 />} />
      <Tool label={t('editor.redo')} keys={isMac ? '⇧⌘Z' : 'Ctrl+Y'} disabled={!s.redo} onClick={() => chain().redo().run()} icon={<Redo2 />} />
      <Sep />
      <Select<Block>
        size="sm"
        aria-label={t('doc.textStyle')}
        className="w-[7.5rem] shrink-0 border-transparent hover:bg-wash sm:w-[8.5rem]"
        value={s.block}
        onChange={setBlock}
        options={[
          { value: 'p', label: t('editor.paragraph') },
          { value: 'h2', label: t('editor.heading') },
          { value: 'h3', label: t('editor.subheading') },
          { value: 'h4', label: t('doc.smallHeading') },
        ]}
      />
      <Sep />
      <Tool label={t('editor.bold')} keys={`${mod}B`} active={s.bold} onClick={() => chain().toggleBold().run()} icon={<Bold />} />
      <Tool label={t('editor.italic')} keys={`${mod}I`} active={s.italic} onClick={() => chain().toggleItalic().run()} icon={<Italic />} />
      <Tool label={t('editor.underline')} keys={`${mod}U`} active={s.underline} onClick={() => chain().toggleUnderline().run()} icon={<Underline />} />
      <LinkTool editor={editor} active={s.link} />
      <Sep />
      <Tool label={t('editor.bullets')} active={s.ul} onClick={() => chain().toggleBulletList().run()} icon={<List />} />
      <Tool label={t('editor.numbers')} active={s.ol} onClick={() => chain().toggleOrderedList().run()} icon={<ListOrdered />} />
      <TableTool editor={editor} inTable={s.table} />
      {variables && (
        // First and pinned to the left on a phone, so it is always in reach;
        // at the end of the row on a wider screen.
        <span className="sticky left-0 z-[1] order-first -ml-2 flex shrink-0 items-center border-r border-rule bg-sheet pr-1 pl-2 sm:static sm:order-none sm:ml-0 sm:border-r-0 sm:bg-transparent sm:p-0">
          <Sep className="hidden sm:block" />
          <VariableTool editor={editor} variables={variables} />
        </span>
      )}
      {end && (
        <>
          <span className="min-w-3 flex-1" />
          <div className="flex shrink-0 items-center gap-2">{end}</div>
        </>
      )}
    </div>
  )
}

function LinkTool({ editor, active }: { editor: Editor; active: boolean }) {
  const { t } = useI18n()
  const [open, setOpen] = useState(false)
  const [url, setUrl] = useState('')
  const apply = () => {
    const href = url.trim()
    const c = editor.chain().focus().extendMarkRange('link')
    if (href === '') c.unsetLink().run()
    else c.setLink({ href: /^(https?:|mailto:|tel:)/i.test(href) ? href : `https://${href}` }).run()
    setOpen(false)
  }
  return (
    <P.Root
      open={open}
      onOpenChange={(o) => {
        if (o) setUrl((editor.getAttributes('link').href as string | undefined) ?? '')
        setOpen(o)
      }}
    >
      <Tip content={t('editor.link')}>
        <P.Trigger asChild>
          <button type="button" aria-label={t('editor.link')} aria-pressed={active} className={toolClass(active)}>
            <Link2 />
          </button>
        </P.Trigger>
      </Tip>
      <P.Portal>
        <P.Content
          sideOffset={6}
          collisionPadding={8}
          align="start"
          className="z-50 max-h-(--radix-popover-content-available-height) w-[min(22rem,calc(100vw-2rem))] overflow-y-auto rounded-md border border-rule bg-sheet p-3 shadow-lg shadow-ink/10"
          onCloseAutoFocus={(e) => {
            e.preventDefault()
            editor.commands.focus()
          }}
        >
          <form
            className="space-y-2.5"
            onSubmit={(e) => {
              e.preventDefault()
              apply()
            }}
          >
            <label className="block text-[13px] font-medium" htmlFor="oc-link-url">
              {t('doc.linkAddress')}
            </label>
            <Input id="oc-link-url" autoFocus value={url} onChange={(e) => setUrl(e.target.value)} placeholder="https://" />
            <div className="flex items-center justify-between gap-2">
              {active ? (
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  onClick={() => {
                    editor.chain().focus().extendMarkRange('link').unsetLink().run()
                    setOpen(false)
                  }}
                >
                  <Unlink />
                  {t('doc.removeLink')}
                </Button>
              ) : (
                <span />
              )}
              <Button type="submit" size="sm" variant="primary">
                {t('doc.applyLink')}
              </Button>
            </div>
          </form>
        </P.Content>
      </P.Portal>
    </P.Root>
  )
}

function TableTool({ editor, inTable }: { editor: Editor; inTable: boolean }) {
  const { t } = useI18n()
  const chain = () => editor.chain().focus()
  if (!inTable)
    return (
      <Tool
        label={t('editor.table')}
        onClick={() => chain().insertTable({ rows: 3, cols: 3, withHeaderRow: true }).run()}
        icon={<Table2 />}
      />
    )
  return (
    <Menu>
      <Tip content={t('doc.tableMenu')}>
        <MenuTrigger asChild>
          <button type="button" aria-label={t('doc.tableMenu')} className={toolClass(true)}>
            <Table2 />
          </button>
        </MenuTrigger>
      </Tip>
      <MenuContent align="start">
        <MenuItem onSelect={() => chain().addRowAfter().run()}>
          <Rows3 />
          {t('doc.addRow')}
        </MenuItem>
        <MenuItem onSelect={() => chain().addColumnAfter().run()}>
          <Columns3 />
          {t('doc.addColumn')}
        </MenuItem>
        <MenuSeparator />
        <MenuItem onSelect={() => chain().deleteRow().run()}>
          <Rows3 />
          {t('doc.deleteRow')}
        </MenuItem>
        <MenuItem onSelect={() => chain().deleteColumn().run()}>
          <Columns3 />
          {t('doc.deleteColumn')}
        </MenuItem>
        <MenuItem danger onSelect={() => chain().deleteTable().run()}>
          <Trash2 />
          {t('editor.removeTable')}
        </MenuItem>
      </MenuContent>
    </Menu>
  )
}

/** Puts a variable chip at the cursor. */
export function insertVariable(editor: Editor, name: string) {
  editor.chain().focus().insertContent({ type: VARIABLE, attrs: { name } }).run()
}

function VariableTool({ editor, variables }: { editor: Editor; variables: EditorVariables }) {
  const { t } = useI18n()
  return (
    <Menu>
      <Tip content={t('ph.insert')}>
        <MenuTrigger asChild>
          <button
            type="button"
            aria-label={t('ph.insert')}
            className="inline-flex h-8 shrink-0 items-center gap-1.5 rounded px-2 touch:h-10 touch:min-w-10 touch:justify-center text-[13px] font-medium whitespace-nowrap text-ink-2 hover:bg-wash hover:text-ink [&_svg]:size-4"
          >
            <Braces />
            <span className="hidden sm:inline">{t('ph.insert')}</span>
          </button>
        </MenuTrigger>
      </Tip>
      <MenuContent align="start" collisionPadding={16}>
        {variables.items.length === 0 && <p className="max-w-60 px-2 py-1.5 text-[12.5px] text-muted">{t('ph.insertNone')}</p>}
        {variables.items.map((it) => (
          <MenuItem key={it.name} onSelect={() => insertVariable(editor, it.name)}>
            <span className="min-w-0 font-mono text-[12.5px]">{it.name}</span>
            <span className="ml-auto pl-4 text-[12px] text-muted">{t(`ph.type.${it.type}`)}</span>
          </MenuItem>
        ))}
        {variables.onNew && (
          <>
            {variables.items.length > 0 && <MenuSeparator />}
            <MenuItem onSelect={() => variables.onNew?.((name) => insertVariable(editor, name))}>
              <Plus />
              {t('ph.new')}
            </MenuItem>
          </>
        )}
      </MenuContent>
    </Menu>
  )
}

function Sep({ className }: { className?: string }) {
  return <span className={cn('mx-1 h-5 w-px shrink-0 bg-rule', className)} />
}

const toolClass = (active?: boolean) =>
  cn(
    'grid size-8 shrink-0 place-items-center rounded text-ink-2 touch:size-10 hover:bg-wash hover:text-ink disabled:opacity-35 disabled:hover:bg-transparent [&_svg]:size-4',
    active && 'bg-wash text-ink shadow-[inset_0_0_0_1px_var(--rule-strong)]',
  )

function Tool({
  label,
  keys,
  icon,
  onClick,
  active,
  disabled,
}: {
  label: string
  keys?: string
  icon: ReactNode
  onClick: () => void
  active?: boolean
  disabled?: boolean
}) {
  return (
    <Tip content={keys ? `${label} (${keys})` : label}>
      <button type="button" aria-label={label} aria-pressed={active} disabled={disabled} onClick={onClick} className={toolClass(active)}>
        {icon}
      </button>
    </Tip>
  )
}
