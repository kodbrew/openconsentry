import { useEffect } from 'react'
import { EditorContent, useEditor, useEditorState, type Editor } from '@tiptap/react'
import StarterKit from '@tiptap/starter-kit'
import { TableKit } from '@tiptap/extension-table'
import {
  Bold,
  Heading2,
  Heading3,
  Italic,
  Link2,
  List,
  ListOrdered,
  Pilcrow,
  Redo2,
  Table2,
  Underline,
  Undo2,
} from 'lucide-react'
import { useI18n } from '@/i18n'
import { cn } from '@/lib/utils'

/**
 * Rich text editor for legal texts. It only produces what the server keeps:
 * paragraphs, headings, lists, tables and links. Anything else is stripped on save.
 */
export function LegalEditor({ value, onChange, readOnly }: { value: string; onChange: (html: string) => void; readOnly?: boolean }) {
  const editor = useEditor({
    extensions: [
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
    ],
    content: value,
    editable: !readOnly,
    immediatelyRender: true,
    shouldRerenderOnTransaction: false,
    editorProps: { attributes: { class: 'legal min-h-[420px] px-10 py-9 outline-none' } },
    onUpdate: ({ editor }) => onChange(editor.isEmpty ? '' : editor.getHTML()),
  })

  // Replace the content when a different draft or language is loaded.
  useEffect(() => {
    if (editor && value !== editor.getHTML() && !(value === '' && editor.isEmpty)) {
      editor.commands.setContent(value, { emitUpdate: false })
    }
  }, [editor, value])

  useEffect(() => {
    editor?.setEditable(!readOnly)
  }, [editor, readOnly])

  return (
    <div className="overflow-hidden rounded-lg border border-rule-strong bg-sheet focus-within:border-focus/60">
      {!readOnly && editor && <Toolbar editor={editor} />}
      <EditorContent editor={editor} />
    </div>
  )
}

function Toolbar({ editor }: { editor: Editor }) {
  const { t } = useI18n()
  const s = useEditorState({
    editor,
    selector: ({ editor: e }) => ({
      p: e.isActive('paragraph'),
      h2: e.isActive('heading', { level: 2 }),
      h3: e.isActive('heading', { level: 3 }),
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
  const setLink = () => {
    const prev = editor.getAttributes('link').href as string | undefined
    const url = window.prompt(t('editor.linkPrompt'), prev ?? 'https://')
    if (url === null) return
    if (url.trim() === '') chain().extendMarkRange('link').unsetLink().run()
    else chain().extendMarkRange('link').setLink({ href: url.trim() }).run()
  }
  return (
    <div className="sticky top-0 z-10 flex flex-wrap items-center gap-0.5 border-b border-rule bg-sheet/95 px-2 py-1.5 backdrop-blur">
      <Tool label={t('editor.paragraph')} active={s.p} onClick={() => chain().setParagraph().run()} icon={<Pilcrow />} />
      <Tool label={t('editor.heading')} active={s.h2} onClick={() => chain().toggleHeading({ level: 2 }).run()} icon={<Heading2 />} />
      <Tool label={t('editor.subheading')} active={s.h3} onClick={() => chain().toggleHeading({ level: 3 }).run()} icon={<Heading3 />} />
      <Sep />
      <Tool label={t('editor.bold')} active={s.bold} onClick={() => chain().toggleBold().run()} icon={<Bold />} />
      <Tool label={t('editor.italic')} active={s.italic} onClick={() => chain().toggleItalic().run()} icon={<Italic />} />
      <Tool label={t('editor.underline')} active={s.underline} onClick={() => chain().toggleUnderline().run()} icon={<Underline />} />
      <Tool label={t('editor.link')} active={s.link} onClick={setLink} icon={<Link2 />} />
      <Sep />
      <Tool label={t('editor.bullets')} active={s.ul} onClick={() => chain().toggleBulletList().run()} icon={<List />} />
      <Tool label={t('editor.numbers')} active={s.ol} onClick={() => chain().toggleOrderedList().run()} icon={<ListOrdered />} />
      <Tool
        label={s.table ? t('editor.removeTable') : t('editor.table')}
        active={s.table}
        onClick={() => (s.table ? chain().deleteTable().run() : chain().insertTable({ rows: 3, cols: 3, withHeaderRow: true }).run())}
        icon={<Table2 />}
      />
      <span className="flex-1" />
      <Tool label={t('editor.undo')} disabled={!s.undo} onClick={() => chain().undo().run()} icon={<Undo2 />} />
      <Tool label={t('editor.redo')} disabled={!s.redo} onClick={() => chain().redo().run()} icon={<Redo2 />} />
    </div>
  )
}

function Sep() {
  return <span className="mx-1 h-5 w-px bg-rule" />
}

function Tool({ label, icon, onClick, active, disabled }: { label: string; icon: React.ReactNode; onClick: () => void; active?: boolean; disabled?: boolean }) {
  return (
    <button
      type="button"
      title={label}
      aria-label={label}
      aria-pressed={active}
      disabled={disabled}
      onClick={onClick}
      className={cn(
        'grid size-8 place-items-center rounded text-ink-2 hover:bg-wash disabled:opacity-40 [&_svg]:size-4',
        active && 'bg-ink text-paper hover:bg-ink',
      )}
    >
      {icon}
    </button>
  )
}
