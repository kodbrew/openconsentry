import { useEffect, useRef, useState } from 'react'
import { attachDocumentReader, type BrowserClient, type ClientDocument, type DocumentReaderHost } from './client.js'
import { labelsEn, type ConsentLabels } from './ConsentGate.js'
import { ReaderView, type ReaderContent } from './Reader.js'
import { useThemeRoot, type ThemeProps } from './ui.js'

export interface DocumentReaderProps extends ThemeProps {
  /** The client whose `openDocument` shows documents here. */
  client: BrowserClient
  /** The reader uses `close`, `locale`, `version`, `loadingDocument`, `documentErrorTitle`, `errorMessage`, `retry` and the empty texts. */
  labels?: Partial<ConsentLabels>
  /** For styling. Class names start with `oc-reader`. */
  className?: string
}

type Open = { n: number } & (
  | { kind: 'loading'; key: string }
  | { kind: 'error'; key: string; retry: () => void }
  | { kind: 'doc'; doc: ClientDocument; shown: () => void; done: () => void }
)

let seq = 0

/**
 * The reader that `client.openDocument(key)` shows a document in: a modal
 * dialog (full screen under 600 px wide) with the title, the version and
 * language, the text and Close, and no accept button. Mount one anywhere in
 * the tree, for example next to your app's root; it renders nothing until a
 * document is opened. It shows the loading and a failed load itself, with Try
 * again. The key is added to `client.openedDocuments` once the text is on
 * screen.
 */
export function DocumentReader(props: DocumentReaderProps) {
  const { client, labels: custom, className } = props
  const labels = { ...labelsEn, ...custom }
  const [open, setOpen] = useState<Open | null>(null)
  const theme = useThemeRoot(props, open?.kind === 'doc' ? open.doc.theme : undefined)

  useEffect(() => {
    const host: DocumentReaderHost = (doc, shown) =>
      new Promise<void>((done) => {
        setOpen((prev) => {
          if (prev?.kind === 'doc') prev.done() // a newer document replaces the one on screen
          return { n: ++seq, kind: 'doc', doc, shown, done }
        })
      })
    host.loading = (key, retry) => {
      setOpen((prev) => {
        if (prev?.kind === 'doc') prev.done()
        return { n: ++seq, kind: 'loading', key }
      })
      return (error) =>
        setOpen((prev) => {
          if (prev?.kind !== 'loading' || prev.key !== key) return prev
          // Loaded: the document follows at once (or another reader shows it).
          return error === undefined ? null : { n: ++seq, kind: 'error', key, retry }
        })
    }
    return attachDocumentReader(client, host)
  }, [client])

  // A reader that goes away settles the document it was showing.
  const current = useRef<Open | null>(null)
  current.current = open
  useEffect(
    () => () => {
      const o = current.current
      if (o?.kind === 'doc') o.done()
    },
    [],
  )

  if (!open) return null
  const content: ReaderContent =
    open.kind === 'doc' ? { kind: 'doc', doc: open.doc } : open.kind === 'error' ? { kind: 'error', retry: open.retry } : { kind: 'loading' }
  return (
    <>
      {theme.styles}
      <ReaderView
        content={content}
        contentKey={open.n}
        labels={labels}
        root={theme.props}
        className={className}
        onShown={() => {
          if (open.kind === 'doc') open.shown()
        }}
        onClose={() => {
          if (open.kind === 'doc') open.done()
          setOpen((o) => (o === open ? null : o))
        }}
      />
    </>
  )
}
