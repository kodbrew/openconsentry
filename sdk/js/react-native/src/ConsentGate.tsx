import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { ActivityIndicator, Platform, Pressable, SafeAreaView, ScrollView, Text, View, useWindowDimensions, type ViewStyle } from 'react-native'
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
} from '@openconsentry/react/client'
import { labelsEn, labelsTr, upper, versionLine, type ConsentLabels } from '@openconsentry/react/labels'
import { Reader, type ReaderContent } from './Reader.js'
import { makeStyles, useResolvedTheme, type Styles, type ThemeProps } from './theme.js'
import { Button, Glyph, StateView, useFocusRing } from './ui.js'

export { labelsEn, labelsTr }
export type { ConsentLabels }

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
  /** Also offer optional documents when the gate already allows. They never block. */
  offerOptional?: boolean
  /** Stored with the decisions, e.g. { screen: 'signup' }. */
  metadata?: Record<string, unknown>
  /**
   * Whether a box unlocks only once its text was read to the end (true) or
   * once it was opened (false). Overrides the gate's "Require reading to the
   * end" setting from the panel, for this screen.
   */
  requireScrollToEnd?: boolean
  style?: ViewStyle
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

/** Styles for the theme, recomputed only when it changes. */
function useStyles(props: ThemeProps, server?: GateResult['theme']) {
  const theme = useResolvedTheme(props, server)
  const s = useMemo(() => makeStyles(theme, Platform.OS), [theme])
  return { theme, s }
}

/**
 * Shows the gate's pending documents and renders its children only after the
 * server answers allow. Each document has a Read button that opens it in the
 * reader; its box unlocks once it was opened, or once it was read to the end
 * when that is required. Optional documents are unticked boxes that never
 * block; an unticked one is recorded as declined. Errors keep the gate closed.
 */
export function ConsentGate(props: ConsentGateProps) {
  const { client, gate, language, children, labels: custom, loading, onAllow, onError, offerOptional, metadata, requireScrollToEnd, style } = props
  const labels = { ...labelsEn, ...custom }
  const [stored, setState] = useState<State>({ kind: 'loading' })
  // After the client, gate, language or offerOptional changes, the old state
  // (an allow for another customer, say) is never rendered, not even for the
  // one frame before the new check starts: it counts as loading.
  const key: Key = { client, gate, language, offerOptional: !!offerOptional }
  const state: State = stored.kind === 'loading' || sameKey(stored.key, key) ? stored : { kind: 'loading' }
  const { theme, s } = useStyles(props, state.kind === 'consent' ? state.res.theme : undefined)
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
  if (state.kind === 'loading') return <>{loading ?? <GateLoading s={s} theme={theme} labels={labels} style={style} />}</>
  if (state.kind === 'error')
    return (
      <SafeAreaView style={[s.screen, style]}>
        <StateView s={s} error title={labels.error} text={labels.errorMessage} action={{ label: labels.retry, glyph: 'reload', onPress: () => void check() }} />
      </SafeAreaView>
    )
  return (
    <ConsentForm
      key={state.res.checked_at + state.res.pending.map((d) => d.version_id).join()}
      res={state.res}
      labels={labels}
      s={s}
      theme={theme}
      style={style}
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

type Theme = ReturnType<typeof useResolvedTheme>

/** The title and intro, two skeleton cards and a disabled Continue; nothing for the first 150 ms. */
function GateLoading({ s, theme, labels, style }: { s: Styles; theme: Theme; labels: ConsentLabels; style?: ViewStyle }) {
  const late = useLate()
  const wide = useWindowDimensions().width >= 600
  if (!late) return null
  return (
    <SafeAreaView style={[s.screen, style]} accessibilityState={{ busy: true }}>
      <View style={[s.panel, wide && s.panelWide]}>
        <ScrollView style={s.flex} contentContainerStyle={[s.main, wide && s.mainWide]}>
          <Text style={s.title} accessibilityRole="header">
            {labels.title}
          </Text>
          <Text style={s.intro}>{labels.intro}</Text>
          <View style={s.docs} importantForAccessibility="no-hide-descendants">
            {[62, 48].map((w) => (
              <View key={w} style={s.skeletonCard}>
                <View style={[s.skeleton, { height: 18, width: `${w}%` }]} />
                <View style={[s.skeleton, { height: 12, width: '26%' }]} />
                <View style={[s.skeleton, { height: 48, marginTop: 6, borderRadius: theme.radius }]} />
                <View style={[s.skeleton, { height: 20, width: '70%', marginTop: 6 }]} />
              </View>
            ))}
          </View>
        </ScrollView>
        <View style={[s.footer, wide && s.footerWide]}>
          <View style={[s.progress, wide && s.progressWide]} accessibilityRole="progressbar">
            <ActivityIndicator size="small" color={theme.tokens.secondaryText} />
            <Text style={s.progressText}>{labels.loading}</Text>
          </View>
          <Button s={s} variant="disabled" wide={wide} label={labels.submit} onPress={() => {}} />
        </View>
      </View>
    </SafeAreaView>
  )
}

function ConsentForm({
  res,
  labels,
  s,
  theme,
  style,
  requireScrollToEnd,
  onOpened,
  onEmpty,
  onSubmit,
}: {
  res: GateResult
  labels: ConsentLabels
  s: Styles
  theme: Theme
  style?: ViewStyle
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
  const wide = useWindowDimensions().width >= 600
  const required = res.pending.length
  const accepted = res.pending.filter((d) => agreed[d.version_id]).length
  const ready = accepted === required
  const unlocked = (d: ConsentDocument) => (requireScrollToEnd ? !!ended[d.version_id] : !!opened[d.version_id])

  // The reader is on screen once the modal reports it (onShow); a document
  // that replaces another while it is up is on screen at once.
  const shownDoc = useRef<string | null>(null)
  const markShown = (d: ConsentDocument) => {
    if (shownDoc.current === d.version_id) return
    shownDoc.current = d.version_id
    setOpened((x) => ({ ...x, [d.version_id]: true }))
    onOpened(d)
  }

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

  if (docs.length === 0)
    return (
      <SafeAreaView style={[s.screen, style]}>
        <StateView s={s} title={labels.emptyTitle} text={labels.emptyMessage} action={{ label: labels.submit, onPress: onEmpty }} />
      </SafeAreaView>
    )

  const close = () => {
    shownDoc.current = null
    setReading(null)
  }

  return (
    <SafeAreaView style={[s.screen, style]}>
      <View style={[s.panel, wide && s.panelWide]}>
        <ScrollView style={s.flex} contentContainerStyle={[s.main, wide && s.mainWide]}>
          <Text style={s.title} accessibilityRole="header">
            {labels.title}
          </Text>
          <Text style={s.intro}>{labels.intro}</Text>
          <View style={s.docs}>
            {docs.map((d) => (
              <DocumentCard
                key={d.version_id}
                doc={d}
                labels={labels}
                s={s}
                read={!!opened[d.version_id]}
                unlocked={unlocked(d)}
                agreed={!!agreed[d.version_id]}
                onRead={() => !busy && setReading(d)}
                onAgree={() => !busy && setAgreed((a) => ({ ...a, [d.version_id]: !a[d.version_id] }))}
              />
            ))}
          </View>
        </ScrollView>
        <View style={[s.footer, wide && s.footerWide]}>
          {saveError ? (
            <View style={[s.banner, wide && s.bannerWide]} accessibilityRole="alert" accessibilityLiveRegion="assertive">
              <Glyph name="alert" color={theme.tokens.error} />
              <Text style={s.bannerText}>{labels.saveError}</Text>
            </View>
          ) : (
            required > 0 && (
              <View style={[s.progress, wide && s.progressWide]} accessibilityLiveRegion="polite">
                <Glyph name={ready ? 'done' : 'pending'} color={theme.tokens.secondaryText} size={16} />
                <Text style={s.progressText}>{ready ? labels.allAccepted(required) : labels.progress(accepted, required)}</Text>
              </View>
            )
          )}
          <Button
            s={s}
            variant={busy || ready ? 'primary' : 'disabled'}
            busy={busy}
            wide={wide}
            label={busy ? labels.submitting : labels.submit}
            onPress={() => void submit()}
          />
        </View>
      </View>
      <Reader
        content={reading ? { kind: 'doc', doc: reading } : null}
        contentKey={reading?.version_id}
        labels={labels}
        theme={theme}
        s={s}
        gate={
          reading
            ? {
                requireScrollToEnd,
                ended: !!ended[reading.version_id],
                onEnd: () => setEnded((x) => ({ ...x, [reading.version_id]: true })),
                onAccept: () => {
                  markShown(reading) // Accept was pressed, so the reader was on screen
                  setAgreed((a) => ({ ...a, [reading.version_id]: true }))
                  close()
                },
              }
            : undefined
        }
        onShow={() => reading && markShown(reading)}
        onClose={close}
      />
    </SafeAreaView>
  )
}

function DocumentCard({
  doc,
  labels,
  s,
  read,
  unlocked,
  agreed,
  onRead,
  onAgree,
}: {
  doc: ConsentDocument
  labels: ConsentLabels
  s: Styles
  read: boolean
  unlocked: boolean
  agreed: boolean
  onRead: () => void
  onAgree: () => void
}) {
  const readRing = useFocusRing()
  const boxRing = useFocusRing()
  const secondary = s.readMark.color as string
  return (
    <View style={s.card} accessibilityLabel={doc.title} accessible={false}>
      <View style={s.cardHead}>
        <View style={s.cardHeadText}>
          <Text style={s.docTitle} accessibilityRole="header">
            {doc.title}
          </Text>
          <Text style={s.meta}>{versionLine(labels, doc.version, doc.accepted_version)}</Text>
        </View>
        {!doc.required && (
          <View style={s.badge}>
            <Text style={s.badgeText}>{upper(labels, labels.optional)}</Text>
          </View>
        )}
      </View>
      <View style={s.readRow}>
        {read ? (
          <Pressable accessibilityRole="button" accessibilityLabel={`${labels.reread}, ${doc.title}`} onPress={onRead} {...readRing.handlers} style={s.rereadButton}>
            <Glyph name="doc" color={s.rereadLabel.color as string} size={16} />
            <Text style={s.rereadLabel}>{labels.reread}</Text>
            {readRing.focused && <View pointerEvents="none" style={s.focusRing} />}
          </Pressable>
        ) : (
          <Pressable
            accessibilityRole="button"
            accessibilityLabel={`${labels.read}, ${doc.title}`}
            onPress={onRead}
            {...readRing.handlers}
            style={({ pressed }) => [s.readButton, pressed && s.readButtonPressed]}
          >
            <Glyph name="doc" color={s.readLabel.color as string} />
            <Text style={s.readLabel}>{labels.read}</Text>
            <Glyph name="chevron" color={secondary} />
            {readRing.focused && <View pointerEvents="none" style={s.focusRing} />}
          </Pressable>
        )}
        {read && (
          <Text style={s.readMark} accessibilityLabel={labels.readDone}>
            ✓ {labels.readDone}
          </Text>
        )}
      </View>
      <View style={s.sep} />
      <Pressable
        accessibilityRole="checkbox"
        accessibilityLabel={labels.agree}
        accessibilityHint={unlocked ? undefined : labels.readFirst}
        accessibilityState={{ checked: agreed, disabled: !unlocked }}
        disabled={!unlocked}
        onPress={onAgree}
        {...boxRing.handlers}
        style={s.agreeRow}
      >
        <View style={[s.box, !unlocked && s.boxLocked, agreed && s.boxOn]}>
          {!unlocked ? <Glyph name="lock" color={secondary} size={13} /> : agreed ? <Text style={s.tick}>✓</Text> : null}
          {boxRing.focused && <View pointerEvents="none" style={[s.focusRing, { top: -5, left: -5, right: -5, bottom: -5 }]} />}
        </View>
        <Text style={[s.agreeLabel, !unlocked && s.agreeLabelLocked]}>{labels.agree}</Text>
      </Pressable>
      {!unlocked && (
        <View style={s.hint} importantForAccessibility="no-hide-descendants">
          <Glyph name="info" color={secondary} size={16} />
          <Text style={s.hintText}>{labels.readFirst}</Text>
        </View>
      )}
    </View>
  )
}

/** True after 150 ms: the loading state appears only for a check that takes a while. */
function useLate(ms = 150): boolean {
  const [late, setLate] = useState(false)
  useEffect(() => {
    const t = setTimeout(() => setLate(true), ms)
    return () => clearTimeout(t)
  }, [ms])
  return late
}

export interface DocumentReaderProps extends ThemeProps {
  /** The client whose `openDocument` shows documents here. */
  client: BrowserClient
  /** The reader uses `close`, `locale`, `version`, `loadingDocument`, `documentErrorTitle`, `errorMessage`, `retry` and the empty texts. */
  labels?: Partial<ConsentLabels>
}

type Opened = { n: number } & (
  | { kind: 'loading'; key: string }
  | { kind: 'error'; key: string; retry: () => void }
  | { kind: 'doc'; doc: ClientDocument; shown: () => void; done: () => void }
)

let seq = 0

/**
 * The reader that `client.openDocument(key)` shows a document in: the gate's
 * reader (full screen on phones, a modal on tablets) with the title, Close
 * and the text, and no accept button. Mount one once, for example next to
 * your navigator; it renders nothing until a document is opened. It shows the
 * loading and a failed load itself, with Try again. The key is added to
 * `client.openedDocuments` once the reader is on screen.
 */
export function DocumentReader(props: DocumentReaderProps) {
  const { client, labels: custom } = props
  const labels = { ...labelsEn, ...custom }
  const [open, setOpen] = useState<Opened | null>(null)
  const { theme, s } = useStyles(props, open?.kind === 'doc' ? open.doc.theme : undefined)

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
          return error === undefined ? null : { n: ++seq, kind: 'error', key, retry }
        })
    }
    return attachDocumentReader(client, host)
  }, [client])

  // A reader that goes away settles the document it was showing.
  const current = useRef<Opened | null>(null)
  current.current = open
  useEffect(
    () => () => {
      const o = current.current
      if (o?.kind === 'doc') o.done()
    },
    [],
  )

  // The modal reports when it is on screen (onShow); a document that replaces
  // a loading state or another document while it is up is on screen at once.
  const visible = useRef(false)
  useEffect(() => {
    if (!open) visible.current = false
    else if (open.kind === 'doc' && visible.current) open.shown()
  }, [open])

  const content: ReaderContent = !open
    ? null
    : open.kind === 'doc'
      ? { kind: 'doc', doc: open.doc }
      : open.kind === 'error'
        ? { kind: 'error', retry: open.retry }
        : { kind: 'loading' }
  return (
    <Reader
      content={content}
      contentKey={open?.n}
      labels={labels}
      theme={theme}
      s={s}
      onShow={() => {
        visible.current = true
        const o = current.current
        if (o?.kind === 'doc') o.shown()
      }}
      onClose={() => {
        visible.current = false
        if (open?.kind === 'doc') open.done()
        setOpen((o) => (o === open ? null : o))
      }}
    />
  )
}
