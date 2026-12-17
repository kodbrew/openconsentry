// The reader: a native <dialog> opened with showModal(), which keeps focus
// inside and closes on Escape. Full screen under 600 px, a 760 px modal from
// 600 px up. From the gate it has a reading-progress bar and the Accept
// footer; from a paywall link (openDocument) only Close.
import { useEffect, useId, useLayoutEffect, useRef, useState, type KeyboardEvent, type ReactNode } from 'react'
import type { ConsentDocument } from './client.js'
import { readerLine, type ConsentLabels } from './labels.js'
import { Icon, cls, type ThemeRoot } from './ui.js'

export type ReaderContent =
  | { kind: 'loading' }
  | { kind: 'error'; retry: () => void }
  | { kind: 'doc'; doc: ConsentDocument }

/** The gate's part: the end rule and the Accept button. */
export interface ReaderGate {
  /** Accept stays disabled until the end of the text was reached. */
  requireScrollToEnd: boolean
  /** Called once, when the end of the text is reached. */
  onEnd: () => void
  /** Accept: ticks the box and closes. */
  onAccept: () => void
}

export interface ReaderViewProps {
  content: ReaderContent
  /** Changes when another document (or another opening of the same one) is shown. */
  contentKey?: string | number
  labels: ConsentLabels
  root: ThemeRoot['props']
  className?: string
  gate?: ReaderGate
  /** Called once the document is on screen. */
  onShown?: () => void
  onClose: () => void
}

/** The dialog. It stays open while its content changes (loading, then the document). */
export function ReaderView({ content, contentKey, labels, root, className, gate, onShown, onClose }: ReaderViewProps) {
  const ref = useRef<HTMLDialogElement>(null)
  const id = useId()

  // Layout effect: the dialog is open before the content's effects measure it.
  useLayoutEffect(() => {
    const el = ref.current
    const before = typeof document !== 'undefined' ? (document.activeElement as HTMLElement | null) : null
    // showModal puts the dialog in the top layer, keeps focus inside and
    // closes on Escape. Without it (an old browser) it is shown open.
    if (el && typeof el.showModal === 'function' && !el.open) {
      try {
        el.showModal()
      } catch {
        el.setAttribute('open', '')
      }
    } else if (el && !el.open) el.setAttribute('open', '')
    return () => {
      // Back to the control that opened it (the Read button), when it is still there.
      if (el?.open && typeof el.close === 'function') el.close()
      if (before && before.isConnected && typeof before.focus === 'function') before.focus()
    }
  }, [])

  const doc = content.kind === 'doc' ? content.doc : null

  return (
    <dialog
      ref={ref}
      {...root}
      className={cls('oc-reader', root.className, className)}
      aria-labelledby={`${id}-title`}
      aria-busy={content.kind === 'loading' || undefined}
      lang={doc?.language || undefined}
      onCancel={(e) => {
        e.preventDefault()
        onClose()
      }}
      onKeyDown={(e) => trapWithoutModal(e, ref.current, onClose)}
    >
      <ReaderBody key={`${contentKey ?? ''}:${doc ? doc.version_id : content.kind}`} id={id} content={content} labels={labels} gate={gate} onShown={onShown} onClose={onClose} />
    </dialog>
  )
}

/**
 * Escape and Tab for a dialog shown without showModal (an old browser or a
 * test DOM): showModal does both natively.
 */
function trapWithoutModal(e: KeyboardEvent<HTMLDialogElement>, el: HTMLDialogElement | null, onClose: () => void) {
  if (!el || isModal(el)) return
  if (e.key === 'Escape') {
    e.preventDefault()
    onClose()
    return
  }
  if (e.key !== 'Tab') return
  const items = [...el.querySelectorAll<HTMLElement>('button:not([disabled]), a[href], [tabindex]:not([tabindex="-1"])')]
  if (items.length === 0) return
  const first = items[0]
  const last = items[items.length - 1]
  const active = el.ownerDocument.activeElement
  if (e.shiftKey && active === first) {
    e.preventDefault()
    last.focus()
  } else if (!e.shiftKey && active === last) {
    e.preventDefault()
    first.focus()
  }
}

function isModal(el: HTMLDialogElement): boolean {
  try {
    return el.matches(':modal')
  } catch {
    return false
  }
}

function ReaderBody({
  id,
  content,
  labels,
  gate,
  onShown,
  onClose,
}: {
  id: string
  content: ReaderContent
  labels: ConsentLabels
  gate?: ReaderGate
  onShown?: () => void
  onClose: () => void
}) {
  const doc = content.kind === 'doc' ? content.doc : null
  const empty = !!doc && !(doc.body_html ?? '').trim()
  const body = useRef<HTMLDivElement>(null)
  const end = useRef<HTMLDivElement>(null)
  // Every open starts at the top with no progress and Accept locked: reaching
  // the end is evidence for this open only, even when an earlier one got there.
  const [progress, setProgress] = useState(0)
  const [ended, setEnded] = useState(false)
  const endedRef = useRef(false)
  const gateRef = useRef(gate)
  gateRef.current = gate

  useEffect(() => {
    if (doc) onShown?.()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  // The end: the last element has been in view inside the scroll box. A
  // screen reader that moves to it scrolls it into view, so it counts too. A
  // text short enough to fit is at its end at once.
  useEffect(() => {
    if (!doc) return
    const reach = () => {
      setProgress(1)
      if (endedRef.current) return
      endedRef.current = true
      setEnded(true)
      gateRef.current?.onEnd()
    }
    if (empty) {
      reach()
      return
    }
    const b = body.current
    const e = end.current
    if (!b || !e) return
    const update = () => {
      if (b.clientHeight === 0) return // not laid out
      const max = b.scrollHeight - b.clientHeight
      if (max <= 2 || b.scrollTop >= max - 2) return reach()
      setProgress((p) => (endedRef.current ? 1 : Math.max(p, Math.min(1, b.scrollTop / max))))
    }
    b.addEventListener('scroll', update, { passive: true })
    const win = b.ownerDocument.defaultView
    win?.addEventListener('resize', update)
    update()
    let io: IntersectionObserver | undefined
    if (typeof IntersectionObserver !== 'undefined') {
      io = new IntersectionObserver((entries) => entries.some((x) => x.isIntersecting) && reach(), { root: b, threshold: 0 })
      io.observe(e)
    }
    return () => {
      b.removeEventListener('scroll', update)
      win?.removeEventListener('resize', update)
      io?.disconnect()
    }
  }, [doc, empty])

  let main: ReactNode
  if (content.kind === 'loading') {
    main = <ReaderLoading labels={labels} />
  } else if (content.kind === 'error') {
    main = (
      <div className="oc-state" role="alert">
        <div className="oc-state__icon oc-state__icon--error">{Icon.alert(26)}</div>
        <h2 className="oc-state__title">{labels.documentErrorTitle}</h2>
        <p className="oc-state__text">{labels.errorMessage}</p>
        <button type="button" className="oc-button oc-button--primary oc-reader__retry" onClick={content.retry}>
          {Icon.reload()}
          {labels.retry}
        </button>
      </div>
    )
  } else if (empty) {
    main = (
      <div className="oc-state oc-reader__empty">
        <div className="oc-state__icon">{Icon.inbox()}</div>
        <h2 className="oc-state__title">{labels.documentEmptyTitle}</h2>
        <p className="oc-state__text">{labels.documentEmptyMessage}</p>
      </div>
    )
  } else {
    main = (
      <div ref={body} className="oc-reader__body" tabIndex={0} aria-labelledby={`${id}-title`} role="document">
        {/* body_html is sanitized by the server before it is stored. */}
        <div className="oc-reader__text" dangerouslySetInnerHTML={{ __html: doc!.body_html ?? '' }} />
        <div ref={end} className="oc-reader__end" aria-hidden="true" />
      </div>
    )
  }

  const locked = !!gate && gate.requireScrollToEnd && !ended
  return (
    <>
      <div className="oc-reader__head">
        <div className="oc-reader__heading">
          {/* Before the document is known the dialog keeps a name for screen readers, without repeating the state's title. */}
          <h2 id={`${id}-title`} className={cls('oc-reader__title', !doc && 'oc-sr-only')}>
            {doc ? doc.title : content.kind === 'loading' ? labels.loadingDocument : labels.documentErrorTitle}
          </h2>
          {doc && <p className="oc-reader__meta">{readerLine(labels, doc.version, doc.language)}</p>}
        </div>
        <button type="button" className="oc-button oc-button--plain oc-reader__close" onClick={onClose}>
          {Icon.close()}
          <span>{labels.close}</span>
        </button>
        {gate && doc && <div className="oc-reader__progress" aria-hidden="true" style={{ width: `${Math.round(progress * 100)}%` }} />}
      </div>
      {main}
      {gate && doc && (
        <div className="oc-reader__footer">
          {locked ? (
            <button type="button" className="oc-button oc-reader__accept" disabled aria-disabled="true">
              {labels.scrollToEnd}
            </button>
          ) : (
            <button type="button" className="oc-button oc-button--primary oc-reader__accept" onClick={() => gate.onAccept()}>
              {Icon.tick()}
              {labels.acceptAndClose}
            </button>
          )}
        </div>
      )}
    </>
  )
}

function ReaderLoading({ labels }: { labels: ConsentLabels }) {
  const late = useLate()
  return (
    <div className="oc-reader__body">
      <div className="oc-reader__loading">
        <p className="oc-gate__progress" role="status">
          {Icon.spinner(16)}
          <span>{labels.loadingDocument}</span>
        </p>
        {late &&
          [96, 88, 92, 60, 0, 40, 94, 90, 70].map((w, i) =>
            w ? <span key={i} className="oc-skeleton" style={{ height: 14, width: `${w}%` }} /> : <span key={i} style={{ height: 10 }} />,
          )}
      </div>
    </div>
  )
}

/** True after 150 ms: skeletons appear only for a load that takes a while. */
export function useLate(ms = 150): boolean {
  const [late, setLate] = useState(false)
  useEffect(() => {
    const t = setTimeout(() => setLate(true), ms)
    return () => clearTimeout(t)
  }, [ms])
  return late
}
