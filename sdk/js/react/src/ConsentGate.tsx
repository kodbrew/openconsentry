import { useId, type ReactNode } from 'react'
import type { BrowserClient, DecisionInput, GateResult, Presentation, Receipt, ConsentDocument } from './client.js'
import { useConsentForm, useConsentGate, useLate } from './headless.js'
import { labelsFor, versionLine, upper, type ConsentLabels } from './labels.js'
import { ReaderView } from './Reader.js'
import { Icon, cls, useThemeRoot, type ThemeProps, type ThemeRoot } from './ui.js'

export { labelsEn, labelsTr } from './labels.js'
export type { ConsentLabels } from './labels.js'

export interface ConsentGateProps extends ThemeProps {
  client: BrowserClient
  /** Gate key, e.g. "signup". */
  gate: string
  /** The documents' language; `tr` also makes the built-in labels Turkish. */
  language?: string
  /** Rendered only after the server answers allow. */
  children: ReactNode
  /** Over the built-in labels for `language` (`labelsTr` for `tr`, else `labelsEn`). */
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
  const labels = { ...labelsFor(language), ...custom }
  const { state, check, submit } = useConsentGate({ client, gate, language, offerOptional, metadata, onAllow, onError })
  const theme = useThemeRoot(props, state.kind === 'consent' ? state.res.theme : undefined)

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
      onOpened={(d) => client.markDocumentOpened(d.document)}
      onEmpty={() => void check()}
      onSubmit={submit}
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
  const form = useConsentForm({ res, requireScrollToEnd, onSubmit, onOpened })
  const { docs, required, accepted, ready, busy, saveError, reading } = form
  const id = useId()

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
          void form.submit()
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
                unlocked={form.unlocked(d)}
                agreed={form.agreed(d)}
                onRead={() => form.read(d)}
                onAgree={(v) => form.agree(d, v)}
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
          gate={{ requireScrollToEnd, onEnd: () => form.ended(reading), onAccept: form.acceptReading }}
          onShown={() => form.shown(reading)}
          onClose={form.closeReader}
        />
      )}
    </>,
  )
}

function DocumentCard({
  doc,
  labels,
  unlocked,
  agreed,
  onRead,
  onAgree,
}: {
  doc: ConsentDocument
  labels: ConsentLabels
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
          className={cls('oc-gate__read', unlocked && 'oc-gate__read--again')}
          aria-haspopup="dialog"
          aria-describedby={`${id}-title`}
          onClick={onRead}
        >
          {Icon.doc(unlocked ? 16 : 18)}
          <span className="oc-gate__read-label">{unlocked ? labels.reread : labels.read}</span>
          {!unlocked && <span className="oc-gate__chevron">{Icon.chevron()}</span>}
        </button>
        {unlocked && (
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
