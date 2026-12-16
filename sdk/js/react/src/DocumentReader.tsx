import { useEffect, useRef, useState } from 'react'
import { attachDocumentReader, type BrowserClient, type ClientDocument } from './client.js'
import { bodyStyle, labelsEn, type ConsentLabels } from './ConsentGate.js'

export interface DocumentReaderProps {
  /** The client whose `openDocument` shows documents here. */
  client: BrowserClient
  /** Only `close` is used: the close button's text. */
  labels?: Partial<ConsentLabels>
  /** For styling. Class names start with `oc-reader`. */
  className?: string
}

interface Open {
  doc: ClientDocument
  shown: () => void
  done: () => void
}

/**
 * The reader that `client.openDocument(key)` shows a document in: a modal
 * dialog with the title, the text in the gate's text box and a close button,
 * and no accept button. Mount one anywhere in the tree, for example next to
 * your app's root; it renders nothing until a document is opened. The key is
 * added to `client.openedDocuments` once the dialog is on screen.
 */
export function DocumentReader({ client, labels: custom, className }: DocumentReaderProps) {
  const labels = { ...labelsEn, ...custom }
  const [open, setOpen] = useState<Open | null>(null)

  useEffect(
    () =>
      attachDocumentReader(
        client,
        (doc, shown) =>
          new Promise<void>((done) => {
            setOpen((prev) => {
              prev?.done() // a newer document replaces the one on screen
              return { doc, shown, done }
            })
          }),
      ),
    [client],
  )

  // A reader that goes away settles the document it was showing.
  const current = useRef<Open | null>(null)
  current.current = open
  useEffect(() => () => current.current?.done(), [])

  if (!open) return null
  return (
    <ReaderDialog
      key={open.doc.version_id}
      open={open}
      closeLabel={labels.close}
      className={className}
      onClose={() => {
        open.done()
        setOpen((o) => (o === open ? null : o))
      }}
    />
  )
}

function ReaderDialog({ open, closeLabel, className, onClose }: { open: Open; closeLabel: string; className?: string; onClose: () => void }) {
  const ref = useRef<HTMLDialogElement>(null)
  const { doc } = open
  const id = `oc-reader-${doc.version_id}`

  useEffect(() => {
    const el = ref.current
    // showModal puts the dialog in the top layer, keeps focus inside and
    // closes on Escape. Without it (an old browser) it is shown open.
    if (el && typeof el.showModal === 'function' && !el.open) el.showModal()
    else if (el) el.setAttribute('open', '')
    open.shown()
  }, [open])

  return (
    <dialog
      ref={ref}
      className={['oc-reader', className].filter(Boolean).join(' ')}
      aria-labelledby={`${id}-title`}
      lang={doc.language}
      onCancel={(e) => {
        e.preventDefault()
        onClose()
      }}
      style={{ width: 'min(720px, calc(100vw - 32px))', boxSizing: 'border-box' }}
    >
      <div style={{ display: 'flex', alignItems: 'center', gap: 12, marginBottom: 12 }}>
        <h2 id={`${id}-title`} className="oc-reader__title" style={{ flex: 1, margin: 0 }}>
          {doc.title}
        </h2>
        <button type="button" className="oc-reader__close" onClick={onClose}>
          {closeLabel}
        </button>
      </div>
      <div className="oc-reader__body" tabIndex={0} style={{ ...bodyStyle, maxHeight: 'calc(100vh - 160px)' }}>
        {/* body_html is sanitized by the server before it is stored. */}
        <div dangerouslySetInnerHTML={{ __html: doc.body_html ?? '' }} />
      </div>
    </dialog>
  )
}
