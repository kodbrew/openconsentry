/**
 * The consent gate and the document reader without UI: their state, the
 * checks, the form and the recording (`@openconsentry/react/headless`). The
 * `ConsentGate` and `DocumentReader` of this package and of
 * `@openconsentry/react-native` are built on these hooks; they also serve a
 * UI of your own. No DOM: they run wherever React runs.
 */
import { useCallback, useEffect, useRef, useState } from 'react'
import {
  ConsentError,
  attachDocumentReader,
  isAllowed,
  type BrowserClient,
  type ClientDocument,
  type ConsentDocument,
  type DecisionInput,
  type DocumentReaderHost,
  type GateResult,
  type Presentation,
  type Receipt,
} from './client.js'
import { newKey } from './key.js'

export interface ConsentGateOptions {
  client: BrowserClient
  /** Gate key, e.g. "signup". */
  gate: string
  language?: string
  /** Also show optional documents when the gate already allows. They never block. */
  offerOptional?: boolean
  /** Stored with the decisions, e.g. { screen: 'signup' }. */
  metadata?: Record<string, unknown>
  /** Called once the gate allows, with the receipt when decisions were just recorded. The latest one is called. */
  onAllow?: (res: GateResult, receipt?: Receipt) => void
  /** Called when the check or the recording fails. The latest one is called. */
  onError?: (err: unknown) => void
}

/** What the gate shows: nothing yet, its children, the error state with Try again, or the form. */
export type ConsentGateState = { kind: 'loading' } | { kind: 'allowed' } | { kind: 'error' } | { kind: 'consent'; res: GateResult }

export interface ConsentGateHandle {
  state: ConsentGateState
  /** Checks the gate again: Try again, and Continue on the empty form. */
  check: () => Promise<void>
  /**
   * Records the form's decisions. It rejects when the form should keep the
   * answers and show "not saved" (no answer, 408, 429 or 5xx); Continue then
   * sends the same decisions with the same idempotency key, so a save that
   * did reach the server is not recorded twice. Any other failure checks the
   * gate again.
   */
  submit: (decisions: DecisionInput[], presentation: Presentation) => Promise<void>
}

/** What a state was produced for; a state is shown only while it matches the options. */
interface Key {
  client: BrowserClient
  gate: string
  language?: string
  offerOptional: boolean
}

type Stored = { kind: 'loading' } | { kind: 'allowed'; key: Key } | { kind: 'error'; key: Key } | { kind: 'consent'; res: GateResult; key: Key }

const LOADING = { kind: 'loading' } as const

const sameKey = (a: Key, b: Key) => a.client === b.client && a.gate === b.gate && a.language === b.language && a.offerOptional === b.offerOptional

/** A recording failure worth retrying as it is; anything else means the server's state changed. */
const keepAnswers = (e: unknown) => !(e instanceof ConsentError) || e.status === 0 || e.status >= 500 || e.status === 408 || e.status === 429

/** A recording failure after which the server may have stored the decisions anyway. */
const ambiguous = (e: unknown) =>
  e instanceof ConsentError && (e.status >= 500 || (e.status === 0 && (e.code === 'network' || e.code === 'timeout' || e.code === 'bad_response')))

/**
 * The gate's state: it checks the gate, and checks again when the client,
 * gate, language or offerOptional changes. Answers that arrive after one of
 * those changed, after a newer check, or after unmount are dropped, and a
 * state is never shown for options it was not made for.
 *
 * One idempotency key is kept while the form is on screen. It changes when
 * the request would change (decisions, presentation, metadata, language or
 * gate) and is dropped after a recording and on every new check. When a save
 * failed without a clear answer (no answer, a broken body or a 5xx) and only
 * the presentation or metadata then changes, the gate is checked first: if the
 * documents are no longer pending, the first save landed and counts as the
 * recording, so the decisions are not stored twice under a new key. Changed
 * decisions are a new choice and are always sent.
 */
export function useConsentGate(o: ConsentGateOptions): ConsentGateHandle {
  const { client, gate, language, metadata } = o
  const offerOptional = !!o.offerOptional
  const [stored, setStored] = useState<Stored>(LOADING)
  // After the client, gate, language or offerOptional changes, the old state
  // (an allow for another customer, say) is never returned, not even for the
  // one render before the new check starts: it counts as loading.
  const key: Key = { client, gate, language, offerOptional }
  const state: Stored = stored.kind === 'loading' || sameKey(stored.key, key) ? stored : LOADING
  const callbacks = useRef({ onAllow: o.onAllow, onError: o.onError })
  callbacks.current = { onAllow: o.onAllow, onError: o.onError }
  // Each check and submit remembers the run it started in and the client and
  // gate it asked about.
  const run = useRef(0)
  const live = useRef({ client, gate })
  live.current = { client, gate }
  const idempotency = useRef<{ body: string; decisions: string; key: string; unsure: boolean } | null>(null)

  /** Shows a gate answer: allowed, the form, or an error. */
  const settle = useCallback((res: GateResult, key: Key) => {
    if (isAllowed(res) && !(offerOptional && res.optional_pending.length > 0)) {
      setStored({ kind: 'allowed', key })
      callbacks.current.onAllow?.(res)
    } else if (res.decision === 'allow' || res.decision === 'consent_required') {
      setStored({ kind: 'consent', res, key })
    } else {
      setStored({ kind: 'error', key })
    }
  }, [offerOptional])

  const check = useCallback(async () => {
    const mine = ++run.current
    const key: Key = { client, gate, language, offerOptional }
    const stale = () => mine !== run.current || live.current.client !== client || live.current.gate !== gate
    idempotency.current = null
    setStored(LOADING)
    try {
      const res = await client.checkGate(gate, { language })
      if (stale()) return
      settle(res, key)
    } catch (e) {
      if (stale()) return
      setStored({ kind: 'error', key })
      callbacks.current.onError?.(e)
    }
  }, [client, gate, language, offerOptional, settle])

  useEffect(() => {
    void check()
    return () => {
      // A counter, not a DOM node: bumping it drops the answers still on their way.
      // eslint-disable-next-line react-hooks/exhaustive-deps
      run.current++
    }
  }, [check])

  const submit = async (decisions: DecisionInput[], presentation: Presentation) => {
    if (state.kind !== 'consent') return
    const mine = run.current
    const shown = state.res
    const stale = () => mine !== run.current || live.current.client !== client || live.current.gate !== gate
    const input = { gate, language: shown.language, decisions, metadata, presentation }
    const body = JSON.stringify(input)
    const chosen = JSON.stringify(decisions)
    let receipt: Receipt
    try {
      if (idempotency.current?.body !== body) {
        if (idempotency.current?.unsure && idempotency.current.decisions === chosen) {
          // The last save may have landed, and the decisions are the same (only the
          // presentation or metadata changed). A new key would record them again, so
          // ask first. Changed decisions are a new choice and are always sent.
          const now = await client.checkGate(gate, { language })
          if (stale()) return
          const asked = new Set([...shown.pending, ...shown.optional_pending].map((d) => d.version_id))
          const open = [...now.pending, ...now.optional_pending].some((d) => asked.has(d.version_id))
          if (!open) {
            // It landed: that save is the recording. Show what the gate asks for now.
            idempotency.current = null
            settle(now, key)
            return
          }
        }
        idempotency.current = { body, decisions: chosen, key: newKey(), unsure: false }
      }
      receipt = await client.record({ ...input, idempotency_key: idempotency.current.key })
    } catch (e) {
      if (stale()) return
      if (idempotency.current?.body === body && ambiguous(e)) idempotency.current.unsure = true
      callbacks.current.onError?.(e)
      if (keepAnswers(e)) throw e // the form shows "not saved" and keeps the answers
      await check()
      return
    }
    if (stale()) return
    idempotency.current = null
    const after = receipt.gate
    if (after && (after.gate !== gate || after.customer !== shown.customer)) {
      await check() // the receipt is for another gate or customer: ask again
    } else if (isAllowed(after)) {
      setStored({ kind: 'allowed', key })
      callbacks.current.onAllow?.(after, receipt)
    } else if (after?.decision === 'consent_required') {
      setStored({ kind: 'consent', res: after, key }) // a newer version appeared meanwhile
    } else {
      await check()
    }
  }

  const visible: ConsentGateState = state.kind === 'consent' ? { kind: 'consent', res: state.res } : { kind: state.kind }
  return { state: visible, check, submit }
}

export interface ConsentFormState {
  /** The required documents, then the optional ones. */
  docs: ConsentDocument[]
  required: number
  accepted: number
  /** Every required document is accepted: Continue is enabled. */
  ready: boolean
  busy: boolean
  /** The last Continue failed; the answers are kept. */
  saveError: boolean
  /** The document in the reader, or null. */
  reading: ConsentDocument | null
  /** Its box can be ticked: it was opened, or read to the end when that is required. */
  unlocked: (d: ConsentDocument) => boolean
  agreed: (d: ConsentDocument) => boolean
  /** Opens the reader on `d` (not while saving). */
  read: (d: ConsentDocument) => void
  /** Ticks or unticks `d`'s box (not while saving). */
  agree: (d: ConsentDocument, value: boolean) => void
  /** The reader shows `d`: it counts as opened. Calling it again is harmless. */
  shown: (d: ConsentDocument) => void
  /** The reader reached the end of `d`'s text. */
  ended: (d: ConsentDocument) => void
  /** Accept in the reader: ticks the box of the document in it and closes it. */
  acceptReading: () => void
  closeReader: () => void
  /** Continue: records the decisions with the presentation, unless not ready or busy. */
  submit: () => Promise<void>
}

export interface ConsentFormOptions {
  res: GateResult
  requireScrollToEnd: boolean
  /** The gate's `submit`. */
  onSubmit: (decisions: DecisionInput[], presentation: Presentation) => Promise<void>
  /** Called when a document is shown, e.g. `client.markDocumentOpened`. */
  onOpened?: (d: ConsentDocument) => void
}

/**
 * The form's state for one gate answer: what was opened, read to the end and
 * ticked, the reader, and Continue. Key the component that uses it by the
 * answer, so a new answer starts a new form with no evidence.
 */
export function useConsentForm({ res, requireScrollToEnd, onSubmit, onOpened }: ConsentFormOptions): ConsentFormState {
  const docs = [...res.pending, ...res.optional_pending]
  const [opened, setOpened] = useState<Record<string, boolean>>({})
  const [ended, setEnded] = useState<Record<string, boolean>>({})
  const [agreed, setAgreed] = useState<Record<string, boolean>>({})
  const [reading, setReading] = useState<ConsentDocument | null>(null)
  const [busy, setBusy] = useState(false)
  const [saveError, setSaveError] = useState(false)
  const required = res.pending.length
  const accepted = res.pending.filter((d) => agreed[d.version_id]).length
  const ready = accepted === required

  const submit = async () => {
    if (!ready || busy) return
    setBusy(true)
    setSaveError(false)
    const keys = (set: Record<string, boolean>) => docs.filter((d) => opened[d.version_id] && set[d.version_id]).map((d) => d.document)
    try {
      await onSubmit(
        docs.map((d) => ({ document: d.document, version_id: d.version_id, sha256: d.sha256, action: agreed[d.version_id] ? 'accept' : 'decline' })),
        { method: 'explicit', opened_documents: keys(opened), scrolled_documents: keys(ended), scroll_required: requireScrollToEnd },
      )
    } catch {
      setSaveError(true)
    } finally {
      setBusy(false)
    }
  }

  return {
    docs,
    required,
    accepted,
    ready,
    busy,
    saveError,
    reading,
    unlocked: (d) => (requireScrollToEnd ? !!ended[d.version_id] : !!opened[d.version_id]),
    agreed: (d) => !!agreed[d.version_id],
    read: (d) => void (!busy && setReading(d)),
    agree: (d, value) => void (!busy && setAgreed((a) => ({ ...a, [d.version_id]: value }))),
    shown: (d) => {
      setOpened((x) => (x[d.version_id] ? x : { ...x, [d.version_id]: true }))
      onOpened?.(d)
    },
    ended: (d) => setEnded((x) => (x[d.version_id] ? x : { ...x, [d.version_id]: true })),
    acceptReading: () => {
      if (!reading) return
      setAgreed((a) => ({ ...a, [reading.version_id]: true }))
      setReading(null)
    },
    closeReader: () => setReading(null),
    submit,
  }
}

/** What a `DocumentReader` shows; `n` changes with every new opening. */
export type DocumentReaderState = { n: number } & (
  | { kind: 'loading'; key: string }
  | { kind: 'error'; key: string; retry: () => void }
  | { kind: 'doc'; doc: ClientDocument; shown: () => void; done: () => void }
)

export interface DocumentReaderHandle {
  /** Null while nothing is open. */
  open: DocumentReaderState | null
  /** The document is on screen: adds it to `client.openedDocuments`. */
  shown: () => void
  /** Closes the reader; `openDocument` resolves. */
  close: () => void
}

/**
 * Makes this component the reader that `client.openDocument` shows documents
 * in, while it is mounted (the last one mounted wins). A newer document, a
 * close or an unmount settles the document on screen.
 */
export function useDocumentReaderHost(client: BrowserClient): DocumentReaderHandle {
  const [open, setOpen] = useState<DocumentReaderState | null>(null)
  const current = useRef<DocumentReaderState | null>(null)
  const seq = useRef(0)

  const show = useCallback((next: DocumentReaderState | null) => {
    const prev = current.current
    if (prev?.kind === 'doc') prev.done() // a newer document, a loading state or a close replaces the one on screen
    current.current = next
    setOpen(next)
  }, [])

  useEffect(() => {
    const host: DocumentReaderHost = (doc, shown) => new Promise<void>((done) => show({ n: ++seq.current, kind: 'doc', doc, shown, done }))
    host.loading = (key, retry) => {
      show({ n: ++seq.current, kind: 'loading', key })
      return (error) => {
        const now = current.current
        if (now?.kind !== 'loading' || now.key !== key) return
        // Loaded: the document follows at once (or another reader shows it).
        show(error === undefined ? null : { n: ++seq.current, kind: 'error', key, retry })
      }
    }
    return attachDocumentReader(client, host)
  }, [client, show])

  // A reader that goes away settles the document it was showing.
  useEffect(
    () => () => {
      const o = current.current
      if (o?.kind === 'doc') o.done()
    },
    [],
  )

  return {
    open,
    shown: () => {
      const o = current.current
      if (o?.kind === 'doc') o.shown()
    },
    close: () => show(null),
  }
}

/** True after `ms` (150 by default): a loading state appears only for a load that takes a while. */
export function useLate(ms = 150): boolean {
  const [late, setLate] = useState(false)
  useEffect(() => {
    const t = setTimeout(() => setLate(true), ms)
    return () => clearTimeout(t)
  }, [ms])
  return late
}
