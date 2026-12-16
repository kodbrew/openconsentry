import { useCallback, useEffect, useRef, useState, type CSSProperties, type ReactNode } from 'react'
import { isAllowed, type BrowserClient, type ConsentDocument, type GateResult, type Receipt } from './client.js'

export interface ConsentLabels {
  title: string
  intro: string
  updated: (from: number, to: number) => string
  scrollHint: string
  agree: string
  optional: string
  submit: string
  submitting: string
  loading: string
  error: string
  retry: string
  /** The close button of `DocumentReader`. */
  close: string
}

export const labelsEn: ConsentLabels = {
  title: 'Before you continue',
  intro: 'Please read and accept the following.',
  updated: (from, to) => `Updated: you accepted version ${from}, this is version ${to}.`,
  scrollHint: 'Scroll to the end to accept.',
  agree: 'I have read and accept this',
  optional: 'Optional',
  submit: 'Continue',
  submitting: 'Saving…',
  loading: 'Checking…',
  error: 'We could not check your consent right now.',
  retry: 'Try again',
  close: 'Close',
}

export const labelsTr: ConsentLabels = {
  title: 'Devam etmeden önce',
  intro: 'Lütfen aşağıdakileri okuyup onaylayın.',
  updated: (from, to) => `Güncellendi: ${from}. sürümü onaylamıştınız, bu ${to}. sürüm.`,
  scrollHint: 'Onaylamak için sonuna kadar kaydırın.',
  agree: 'Okudum, onaylıyorum',
  optional: 'İsteğe bağlı',
  submit: 'Devam et',
  submitting: 'Kaydediliyor…',
  loading: 'Kontrol ediliyor…',
  error: 'Onay durumunuz şu anda kontrol edilemedi.',
  retry: 'Yeniden dene',
  close: 'Kapat',
}

export interface ConsentGateProps {
  client: BrowserClient
  /** Gate key, e.g. "signup". */
  gate: string
  language?: string
  /** Rendered only after the server answers allow. */
  children: ReactNode
  labels?: Partial<ConsentLabels>
  /** Shown while checking (default: a short text). */
  loading?: ReactNode
  /** Called once the gate allows, with the receipt when decisions were just recorded. */
  onAllow?: (res: GateResult, receipt?: Receipt) => void
  /** Called when the check or the recording fails. The gate stays closed. */
  onError?: (err: unknown) => void
  /**
   * Also show optional documents (for example marketing consent) when the gate
   * already allows. They are unticked and never block: Continue stays enabled.
   * Off by default, so an allowed gate renders its children straight away.
   */
  offerOptional?: boolean
  /** Metadata stored with the decisions, e.g. { screen: 'signup' }. */
  metadata?: Record<string, unknown>
  className?: string
}

/** What a state was produced for; a state is shown only while it matches the props. */
interface Key {
  client: BrowserClient
  gate: string
  language?: string
  offerOptional: boolean
}

type State = { kind: 'loading' } | { kind: 'allowed'; key: Key } | { kind: 'error'; key: Key } | { kind: 'consent'; res: GateResult; key: Key }

const sameKey = (a: Key, b: Key) =>
  a.client === b.client && a.gate === b.gate && a.language === b.language && a.offerOptional === b.offerOptional

/**
 * Shows the gate's pending documents and blocks its children until the
 * customer accepts every required one. Each accept box unlocks only after the
 * text was scrolled to the end. Optional documents are unticked boxes that
 * never block; an unticked one is recorded as declined. Errors keep the gate
 * closed.
 */
export function ConsentGate({ client, gate, language, children, labels: custom, loading, onAllow, onError, metadata, className, offerOptional }: ConsentGateProps) {
  const labels = { ...labelsEn, ...custom }
  const [stored, setState] = useState<State>({ kind: 'loading' })
  // After the client, gate, language or offerOptional changes, the old state
  // (an allow for another customer, say) is never rendered, not even for the
  // one frame before the new check starts: it counts as loading.
  const key: Key = { client, gate, language, offerOptional: !!offerOptional }
  const state: State = stored.kind === 'loading' || sameKey(stored.key, key) ? stored : { kind: 'loading' }
  // Answers that arrive after the client or gate changed, after a newer
  // check, or after unmount are dropped: each check and submit remembers the
  // run it started in and the client and gate it asked about.
  const run = useRef(0)
  const live = useRef({ client, gate })
  live.current = { client, gate }
  const isStale = (mine: number) => mine !== run.current || live.current.client !== client || live.current.gate !== gate

  const check = useCallback(async () => {
    const mine = ++run.current
    setState({ kind: 'loading' })
    try {
      const res = await client.checkGate(gate, { language })
      if (isStale(mine)) return
      if (isAllowed(res) && offerOptional && res.optional_pending.length > 0) {
        setState({ kind: 'consent', res, key })
      } else if (isAllowed(res)) {
        setState({ kind: 'allowed', key })
        onAllow?.(res)
      } else if (res.decision === 'consent_required') {
        setState({ kind: 'consent', res, key })
      } else {
        setState({ kind: 'error', key })
      }
    } catch (e) {
      if (isStale(mine)) return
      setState({ kind: 'error', key })
      onError?.(e)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [client, gate, language, offerOptional])

  useEffect(() => {
    void check()
    return () => {
      run.current++
    }
  }, [check])

  if (state.kind === 'allowed') return <>{children}</>
  if (state.kind === 'loading') return <>{loading ?? <p className="oc-gate__status">{labels.loading}</p>}</>
  if (state.kind === 'error')
    return (
      <div className={cls('oc-gate oc-gate--error', className)} role="alert">
        <p>{labels.error}</p>
        <button type="button" onClick={() => void check()}>
          {labels.retry}
        </button>
      </div>
    )
  return (
    <ConsentForm
      res={state.res}
      labels={labels}
      className={className}
      onSubmit={async (decisions) => {
        const mine = run.current
        const shown = state.res
        try {
          const receipt = await client.record({ gate, language: shown.language, decisions, metadata })
          if (isStale(mine)) return
          if (receipt.gate && (receipt.gate.gate !== gate || receipt.gate.customer !== shown.customer)) {
            await check() // the receipt is for another gate or customer: ask again
          } else if (receipt.gate && isAllowed(receipt.gate)) {
            setState({ kind: 'allowed', key })
            onAllow?.(receipt.gate, receipt)
          } else if (receipt.gate?.decision === 'consent_required') {
            setState({ kind: 'consent', res: receipt.gate, key }) // a newer version appeared meanwhile
          } else {
            await check()
          }
        } catch (e) {
          if (isStale(mine)) return
          onError?.(e)
          await check()
        }
      }}
    />
  )
}

function ConsentForm({
  res,
  labels,
  className,
  onSubmit,
}: {
  res: GateResult
  labels: ConsentLabels
  className?: string
  onSubmit: (d: { document: string; version_id: string; sha256: string; action: 'accept' | 'decline' }[]) => Promise<void>
}) {
  const docs = [...res.pending, ...res.optional_pending]
  const [read, setRead] = useState<Record<string, boolean>>({})
  const [agreed, setAgreed] = useState<Record<string, boolean>>({})
  const [busy, setBusy] = useState(false)
  const ready = res.pending.every((d) => agreed[d.version_id])

  return (
    <form
      className={cls('oc-gate', className)}
      onSubmit={async (e) => {
        e.preventDefault()
        if (!ready || busy) return
        setBusy(true)
        try {
          await onSubmit(
            docs.map((d) => ({
              document: d.document,
              version_id: d.version_id,
              sha256: d.sha256,
              action: agreed[d.version_id] ? 'accept' : 'decline',
            })),
          )
        } finally {
          setBusy(false)
        }
      }}
    >
      <h2 className="oc-gate__title">{labels.title}</h2>
      <p className="oc-gate__intro">{labels.intro}</p>
      {docs.map((d) => (
        <DocumentBlock
          key={d.version_id}
          doc={d}
          labels={labels}
          read={!!read[d.version_id]}
          agreed={!!agreed[d.version_id]}
          onRead={() => setRead((r) => ({ ...r, [d.version_id]: true }))}
          onAgree={(v) => setAgreed((a) => ({ ...a, [d.version_id]: v }))}
        />
      ))}
      <button type="submit" className="oc-gate__submit" disabled={!ready || busy} style={{ marginTop: 16 }}>
        {busy ? labels.submitting : labels.submit}
      </button>
    </form>
  )
}

function DocumentBlock({
  doc,
  labels,
  read,
  agreed,
  onRead,
  onAgree,
}: {
  doc: ConsentDocument
  labels: ConsentLabels
  read: boolean
  agreed: boolean
  onRead: () => void
  onAgree: (v: boolean) => void
}) {
  const box = useRef<HTMLDivElement>(null)
  const end = useRef<HTMLDivElement>(null)

  // The accept box unlocks once the end of the text has been in view inside
  // its scroll box (immediately when the text is short enough to fit).
  useEffect(() => {
    if (read || !box.current || !end.current) return
    const io = new IntersectionObserver((entries) => entries.some((e) => e.isIntersecting) && onRead(), { root: box.current, threshold: 1 })
    io.observe(end.current)
    return () => io.disconnect()
  }, [read, onRead])

  const id = `oc-${doc.version_id}`
  return (
    <section className="oc-gate__doc" aria-labelledby={`${id}-title`} style={{ marginTop: 16 }}>
      <h3 id={`${id}-title`} className="oc-gate__doc-title">
        {doc.title} {!doc.required && <small className="oc-gate__optional">({labels.optional})</small>}
      </h3>
      {doc.accepted_version !== undefined && doc.accepted_version !== doc.version && (
        <p className="oc-gate__updated">{labels.updated(doc.accepted_version, doc.version)}</p>
      )}
      <div
        ref={box}
        className="oc-gate__body"
        tabIndex={0}
        style={{ ...bodyStyle, maxHeight: 280 }}
      >
        {/* body_html is sanitized by the server before it is stored. */}
        <div dangerouslySetInnerHTML={{ __html: doc.body_html ?? '' }} />
        <div ref={end} style={{ height: 1 }} />
      </div>
      <label className="oc-gate__agree" style={{ display: 'flex', gap: 8, alignItems: 'center', marginTop: 8, opacity: read ? 1 : 0.55 }}>
        <input type="checkbox" checked={agreed} disabled={!read} onChange={(e) => onAgree(e.target.checked)} />
        {labels.agree}
      </label>
      {!read && <p className="oc-gate__hint" style={{ fontSize: '0.85em', opacity: 0.7 }}>{labels.scrollHint}</p>}
    </section>
  )
}

/** The scroll box of a document's text, in the gate and in `DocumentReader`. */
export const bodyStyle: CSSProperties = { overflowY: 'auto', border: '1px solid rgba(127,127,127,.35)', borderRadius: 6, padding: '8px 12px' }

function cls(...c: (string | undefined)[]) {
  return c.filter(Boolean).join(' ')
}
