import { useEffect, useMemo, useRef, type ReactNode } from 'react'
import { ActivityIndicator, Platform, Pressable, SafeAreaView, ScrollView, Text, View, useWindowDimensions, type ViewStyle } from 'react-native'
import type { BrowserClient, ConsentDocument, DecisionInput, GateResult, Presentation, Receipt } from '@openconsentry/react/client'
import { useConsentForm, useConsentGate, useDocumentReaderHost, useLate } from '@openconsentry/react/headless'
import { labelsEn, labelsFor, labelsTr, upper, versionLine, type ConsentLabels } from '@openconsentry/react/labels'
import { Reader, type ReaderContent } from './Reader.js'
import { makeStyles, useResolvedTheme, type Styles, type ThemeProps } from './theme.js'
import { Button, Glyph, StateView, useFocusRing } from './ui.js'

export { labelsEn, labelsTr }
export type { ConsentLabels }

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
  const labels = { ...labelsFor(language), ...custom }
  const { state, check, submit } = useConsentGate({ client, gate, language, offerOptional, metadata, onAllow, onError })
  const { theme, s } = useStyles(props, state.kind === 'consent' ? state.res.theme : undefined)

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
      onOpened={(d) => client.markDocumentOpened(d.document)}
      onEmpty={() => void check()}
      onSubmit={submit}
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
  const form = useConsentForm({ res, requireScrollToEnd, onSubmit, onOpened })
  const { docs, required, accepted, ready, busy, saveError, reading } = form
  const wide = useWindowDimensions().width >= 600

  if (docs.length === 0)
    return (
      <SafeAreaView style={[s.screen, style]}>
        <StateView s={s} title={labels.emptyTitle} text={labels.emptyMessage} action={{ label: labels.submit, onPress: onEmpty }} />
      </SafeAreaView>
    )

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
                unlocked={form.unlocked(d)}
                agreed={form.agreed(d)}
                onRead={() => form.read(d)}
                onAgree={() => form.agree(d, !form.agreed(d))}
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
            onPress={() => void form.submit()}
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
                onEnd: () => form.ended(reading),
                onAccept: () => {
                  form.shown(reading) // Accept was pressed, so the reader was on screen
                  form.acceptReading()
                },
              }
            : undefined
        }
        // The modal reports when it is on screen; a document that replaces another while it is up is on screen at once.
        onShow={() => reading && form.shown(reading)}
        onClose={form.closeReader}
      />
    </SafeAreaView>
  )
}

function DocumentCard({
  doc,
  labels,
  s,
  unlocked,
  agreed,
  onRead,
  onAgree,
}: {
  doc: ConsentDocument
  labels: ConsentLabels
  s: Styles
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
        {unlocked ? (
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
        {unlocked && (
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

export interface DocumentReaderProps extends ThemeProps {
  /** The client whose `openDocument` shows documents here. */
  client: BrowserClient
  /** The reader uses `close`, `locale`, `version`, `loadingDocument`, `documentErrorTitle`, `errorMessage`, `retry` and the empty texts. */
  labels?: Partial<ConsentLabels>
}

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
  const { open, shown, close } = useDocumentReaderHost(client)
  const { theme, s } = useStyles(props, open?.kind === 'doc' ? open.doc.theme : undefined)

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
        shown()
      }}
      onClose={() => {
        visible.current = false
        close()
      }}
    />
  )
}
