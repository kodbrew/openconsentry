import type { BrowserClient } from './client.js'
import { useDocumentReaderHost } from './headless.js'
import { labelsEn, type ConsentLabels } from './labels.js'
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
  const { open, shown, close } = useDocumentReaderHost(client)
  const theme = useThemeRoot(props, open?.kind === 'doc' ? open.doc.theme : undefined)

  if (!open) return null
  const content: ReaderContent =
    open.kind === 'doc' ? { kind: 'doc', doc: open.doc } : open.kind === 'error' ? { kind: 'error', retry: open.retry } : { kind: 'loading' }
  return (
    <>
      {theme.styles}
      <ReaderView content={content} contentKey={open.n} labels={labels} root={theme.props} className={className} onShown={shown} onClose={close} />
    </>
  )
}
