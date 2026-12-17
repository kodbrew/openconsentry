import { useCallback, useEffect, useId, useRef, useState, type ReactNode } from 'react'
import { ConsentError, isAllowed, type BrowserClient, type ConsentDocument, type DecisionInput, type GateResult, type Presentation, type Receipt } from './client.js'
import { labelsEn as coreEn, labelsTr as coreTr, versionLine, upper, type ConsentLabels as CoreLabels } from './labels.js'
import { ReaderView, useLate } from './Reader.js'
import { Icon, cls, useThemeRoot, type ThemeProps, type ThemeRoot } from './ui.js'

/** The texts of `ConsentGate` and `DocumentReader`. Start from `labelsEn` or `labelsTr` and override what you need. */
export interface ConsentLabels extends CoreLabels {
  /** @deprecated Since 0.2.0 the gate shows `version` and `acceptedVersion` instead. Not shown. */
  updated: (from: number, to: number) => string
  /** @deprecated Since 0.2.0 the gate shows `readFirst` under a locked box and `scrollToEnd` in the reader. Not shown. */
  scrollHint: string
}

export const labelsEn: ConsentLabels = {
  ...coreEn,
  updated: (from, to) => `Updated: you accepted version ${from}, this is version ${to}.`,
  scrollHint: 'Scroll to the end to accept.',
}

export const labelsTr: ConsentLabels = {
  ...coreTr,
  updated: (from, to) => `Güncellendi: ${from}. sürümü kabul etmiştiniz, bu ${to}. sürüm.`,
  scrollHint: 'Kabul etmek için sonuna kadar kaydırın.',
}

export interface ConsentGateProps extends ThemeProps {
  client: BrowserClient
  /** Gate key, e.g. "signup". */
  gate: string
  language?: string
  /** Rendered only after the server answers allow. */
  children: ReactNode
  labels?: Partial<ConsentLabels>
  /** Shown while checking, instead of the gate's own loading state. */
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
  /**
   * Whether a box unlocks only once its text was read to the end (true) or
   * once it was opened (false). Overrides the gate's "Require reading to the
   * end" setting from the panel, for this screen.
   */
  requireScrollToEnd?: boolean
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

/** A recording failure worth retrying as it is; anything else means the server's state changed. */
const retryable = (e: unknown) => !(e instanceof ConsentError) || e.status >= 500 || e.status === 408 || e.status === 429

/**
 * Shows the gate's pending documents and blocks its children until the
 * customer accepts every required one. Each document has a Read button that
 * opens it in the reader; its box unlocks once it was opened, or once it was
 * read to the end when that is required. Optional documents are unticked
 * boxes that never block; an unticked one is recorded as declined. Errors
 * keep the gate closed.
 */
export function ConsentGate(props: ConsentGateProps) {
  const { client, gate, language, children, labels: custom, loading, onAllow, onError, metadata, className, offerOptional, requireScrollToEnd } = props
  const labels = { ...labelsEn, ...custom }
  const [stored, setState] = useState<State>({ kind: 'loading' })
  // After the client, gate, language or offerOptional changes, the old state
  // (an allow for another customer, say) is never rendered, not even for the
  // one frame before the new check starts: it counts as loading.
  const key: Key = { client, gate, language, offerOptional: !!offerOptional }
  const state: State = stored.kind === 'loading' || sameKey(stored.key, key) ? stored : { kind: 'loading' }
  const theme = useThemeRoot(props, state.kind === 'consent' ? state.res.theme : undefined)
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
  if (state.kind === 'loading') return <>{loading ?? <GateLoading labels={labels} theme={theme} className={className} />}</>
  if (state.kind === 'error')
    return (
      <div {...theme.props} className={cls('oc-gate oc-gate--error', theme.props.className, className)} lang={labels.locale}>
        {theme.styles}
        <div className="oc-state" role="alert">
          <div className="oc-state__icon oc-state__icon--error">{Icon.alert(26)}</div>
          <h2 className="oc-state__title">{labels.error}</h2>
          <p className="oc-state__text">{labels.errorMessage}</p>
          <button type="button" className="oc-button oc-button--primary oc-gate__retry" onClick={() => void check()}>
            {Icon.reload()}
            {labels.retry}
          </button>
        </div>
      </div>
    )
  return (
    <ConsentForm
      key={state.res.checked_at + state.res.pending.map((d) => d.version_id).join()}
      res={state.res}
      labels={labels}
      theme={theme}
      className={className}
      requireScrollToEnd={requireScrollToEnd ?? !!state.res.require_scroll_to_end}
      onOpened={(d) => client.markDocumentOpened?.(d.document)}
      onEmpty={() => void check()}
      onSubmit={async (decisions, presentation) => {
        const mine = run.current
        const shown = state.res
        let receipt: Receipt
        try {
          receipt = await client.record({ gate, language: shown.language, decisions, metadata, presentation })
        } catch (e) {
          if (isStale(mine)) return
          onError?.(e)
          if (retryable(e)) throw e // the form shows "not saved" and keeps the answers
          await check()
          return
        }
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
      }}
    />
  )
}

/** The real title and intro, two skeleton cards and a disabled Continue; nothing for the first 150 ms. */
function GateLoading({ labels, theme, className }: { labels: ConsentLabels; theme: ThemeRoot; className?: string }) {
  const late = useLate()
  if (!late) return null
  return (
    <div {...theme.props} className={cls('oc-gate oc-gate--loading', theme.props.className, className)} lang={labels.locale} aria-busy="true">
      {theme.styles}
      <div className="oc-gate__main">
        <h2 className="oc-gate__title">{labels.title}</h2>
        <p className="oc-gate__intro">{labels.intro}</p>
        <div className="oc-gate__docs" aria-hidden="true">
          {[62, 48].map((w) => (
            <div key={w} className="oc-gate__skeleton">
              <span className="oc-skeleton" style={{ height: 18, width: `${w}%` }} />
              <span className="oc-skeleton" style={{ height: 12, width: '26%' }} />
              <span className="oc-skeleton" style={{ height: 48, marginTop: 6, borderRadius: 'var(--oc-radius)' }} />
              <span className="oc-skeleton" style={{ height: 20, width: '70%', marginTop: 6 }} />
            </div>
          ))}
        </div>
      </div>
      <div className="oc-gate__footer">
        <p className="oc-gate__progress oc-gate__status" role="status">
          {Icon.spinner(16)}
          <span>{labels.loading}</span>
        </p>
        <button type="button" className="oc-button oc-gate__submit" aria-disabled="true">
          {labels.submit}
        </button>
      </div>
    </div>
  )
}

function ConsentForm({
  res,
  labels,
  theme,
  className,
  requireScrollToEnd,
  onOpened,
  onEmpty,
  onSubmit,
}: {
  res: GateResult
  labels: ConsentLabels
  theme: ThemeRoot
  className?: string
  requireScrollToEnd: boolean
  onOpened: (d: ConsentDocument) => void
  onEmpty: () => void
  onSubmit: (d: DecisionInput[], p: Presentation) => Promise<void>
}) {
  const docs = [...res.pending, ...res.optional_pending]
  const [opened, setOpened] = useState<Record<string, boolean>>({})
  const [ended, setEnded] = useState<Record<string, boolean>>({})
  const [agreed, setAgreed] = useState<Record<string, boolean>>({})
  const [reading, setReading] = useState<ConsentDocument | null>(null)
  const [busy, setBusy] = useState(false)
  const [saveError, setSaveError] = useState(false)
  const id = useId()
  const required = res.pending.length
  const accepted = res.pending.filter((d) => agreed[d.version_id]).length
  const ready = accepted === required
  const unlocked = (d: ConsentDocument) => (requireScrollToEnd ? !!ended[d.version_id] : !!opened[d.version_id])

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

  const root = (body: ReactNode) => (
    <div {...theme.props} className={cls('oc-gate', theme.props.className, className)} lang={labels.locale}>
      {theme.styles}
      {body}
    </div>
  )

  if (docs.length === 0)
    return root(
      <div className="oc-state oc-gate__empty">
        <div className="oc-state__icon">{Icon.done(26)}</div>
        <h2 className="oc-state__title">{labels.emptyTitle}</h2>
        <p className="oc-state__text">{labels.emptyMessage}</p>
        <button type="button" className="oc-button oc-button--primary oc-gate__submit" onClick={onEmpty}>
          {labels.submit}
        </button>
      </div>,
    )

  return root(
    <>
      <form
        className="oc-gate__form"
        aria-labelledby={`${id}-title`}
        aria-busy={busy || undefined}
        noValidate
        onSubmit={(e) => {
          e.preventDefault()
          void submit()
        }}
      >
        <div className="oc-gate__main">
          <h2 id={`${id}-title`} className="oc-gate__title">
            {labels.title}
          </h2>
          <p className="oc-gate__intro">{labels.intro}</p>
          <div className="oc-gate__docs">
            {docs.map((d) => (
              <DocumentCard
                key={d.version_id}
                doc={d}
                labels={labels}
                read={!!opened[d.version_id]}
                unlocked={unlocked(d)}
                agreed={!!agreed[d.version_id]}
                onRead={() => !busy && setReading(d)}
                onAgree={(v) => !busy && setAgreed((a) => ({ ...a, [d.version_id]: v }))}
              />
            ))}
          </div>
        </div>
        <div className="oc-gate__footer">
          {saveError ? (
            <p className="oc-gate__banner" role="alert">
              {Icon.alert()}
              <span>{labels.saveError}</span>
            </p>
          ) : (
            required > 0 && (
              <p className="oc-gate__progress" aria-live="polite">
                {ready ? Icon.done() : Icon.pending()}
                <span>{ready ? labels.allAccepted(required) : labels.progress(accepted, required)}</span>
              </p>
            )
          )}
          {busy ? (
            <button type="submit" className="oc-button oc-button--primary oc-button--busy oc-gate__submit" aria-disabled="true" aria-busy="true">
              {Icon.spinner()}
              {labels.submitting}
            </button>
          ) : (
            <button
              type="submit"
              className={cls('oc-button oc-gate__submit', ready && 'oc-button--primary')}
              aria-disabled={ready ? undefined : true}
            >
              {labels.submit}
            </button>
          )}
        </div>
      </form>
      {reading && (
        <ReaderView
          content={{ kind: 'doc', doc: reading }}
          labels={labels}
          root={theme.props}
          gate={{
            requireScrollToEnd,
            ended: !!ended[reading.version_id],
            onEnd: () => setEnded((x) => ({ ...x, [reading.version_id]: true })),
            onAccept: () => {
              setAgreed((a) => ({ ...a, [reading.version_id]: true }))
              setReading(null)
            },
          }}
          onShown={() => {
            setOpened((x) => ({ ...x, [reading.version_id]: true }))
            onOpened(reading)
          }}
          onClose={() => setReading(null)}
        />
      )}
    </>,
  )
}

function DocumentCard({
  doc,
  labels,
  read,
  unlocked,
  agreed,
  onRead,
  onAgree,
}: {
  doc: ConsentDocument
  labels: ConsentLabels
  read: boolean
  unlocked: boolean
  agreed: boolean
  onRead: () => void
  onAgree: (v: boolean) => void
}) {
  const id = useId()
  return (
    <section className="oc-gate__doc" aria-labelledby={`${id}-title`} data-state={agreed ? 'accepted' : unlocked ? 'unlocked' : 'locked'}>
      <div className="oc-gate__doc-head">
        <div>
          <h3 id={`${id}-title`} className="oc-gate__doc-title">
            {doc.title}
          </h3>
          <p className={cls('oc-gate__meta', doc.accepted_version !== undefined && doc.accepted_version !== doc.version && 'oc-gate__updated')}>
            {versionLine(labels, doc.version, doc.accepted_version)}
          </p>
        </div>
        {!doc.required && <span className="oc-gate__optional">{upper(labels, labels.optional)}</span>}
      </div>
      <div className="oc-gate__read-row">
        {/* One button for Read and Read again, so focus comes back to it when the reader closes. */}
        <button
          type="button"
          className={cls('oc-gate__read', read && 'oc-gate__read--again')}
          aria-haspopup="dialog"
          aria-describedby={`${id}-title`}
          onClick={onRead}
        >
          {Icon.doc(read ? 16 : 18)}
          <span className="oc-gate__read-label">{read ? labels.reread : labels.read}</span>
          {!read && <span className="oc-gate__chevron">{Icon.chevron()}</span>}
        </button>
        {read && (
          <span className="oc-gate__readmark">
            {Icon.tickThin()}
            {labels.readDone}
          </span>
        )}
      </div>
      <div className="oc-gate__sep" />
      <label className={cls('oc-gate__agree', !unlocked && 'oc-gate__agree--locked')}>
        <input
          type="checkbox"
          className="oc-gate__check"
          checked={agreed}
          disabled={!unlocked}
          aria-describedby={unlocked ? undefined : `${id}-hint`}
          onChange={(e) => onAgree(e.target.checked)}
        />
        <span className="oc-gate__box" aria-hidden="true">
          {!unlocked ? Icon.lock() : agreed ? Icon.tick() : null}
        </span>
        <span className="oc-gate__agree-text">{labels.agree}</span>
      </label>
      {!unlocked && (
        <p id={`${id}-hint`} className="oc-gate__hint">
          {Icon.info()}
          <span>{labels.readFirst}</span>
        </p>
      )}
    </section>
  )
}
