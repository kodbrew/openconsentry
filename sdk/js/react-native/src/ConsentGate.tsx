import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react'
import { ActivityIndicator, Linking, Modal, Pressable, SafeAreaView, ScrollView, StyleSheet, Text, View, type ViewStyle } from 'react-native'
import { WebView } from 'react-native-webview'
import { attachDocumentReader, isAllowed, type BrowserClient, type ConsentDocument, type DecisionInput, type GateResult, type Receipt } from '@openconsentry/react/client'

export interface ConsentLabels {
  title: string
  intro: string
  read: string
  reread: string
  readFirst: string
  agree: string
  optional: string
  acceptAndClose: string
  scrollToEnd: string
  close: string
  submit: string
  submitting: string
  loading: string
  error: string
  retry: string
}

export const labelsEn: ConsentLabels = {
  title: 'Before you continue',
  intro: 'Please read and accept the following.',
  read: 'Read',
  reread: 'Read again',
  readFirst: 'Open and read the text to accept it.',
  agree: 'I have read and accept this.',
  optional: 'Optional',
  acceptAndClose: 'Accept',
  scrollToEnd: 'Scroll to the end to accept',
  close: 'Close',
  submit: 'Continue',
  submitting: 'Saving…',
  loading: 'Loading…',
  error: 'We could not load the documents. Check your connection and try again.',
  retry: 'Try again',
}

export const labelsTr: ConsentLabels = {
  title: 'Devam etmeden önce',
  intro: 'Lütfen aşağıdaki metinleri okuyup onaylayın.',
  read: 'Oku',
  reread: 'Tekrar oku',
  readFirst: 'Onaylamak için metni açıp okuyun.',
  agree: 'Okudum, kabul ediyorum.',
  optional: 'İsteğe bağlı',
  acceptAndClose: 'Kabul ediyorum',
  scrollToEnd: 'Onaylamak için sonuna kadar kaydırın',
  close: 'Kapat',
  submit: 'Devam et',
  submitting: 'Kaydediliyor…',
  loading: 'Yükleniyor…',
  error: 'Metinler yüklenemedi. Bağlantınızı kontrol edip tekrar deneyin.',
  retry: 'Tekrar dene',
}

export interface ConsentGateProps {
  client: BrowserClient
  /** Gate key, e.g. "signup". */
  gate: string
  language?: string
  /** Rendered only after the server answers allow. */
  children: ReactNode
  labels?: Partial<ConsentLabels>
  /** Shown while checking (default: a spinner). */
  loading?: ReactNode
  /** Called once the gate allows, with the receipt when decisions were just recorded. */
  onAllow?: (res: GateResult, receipt?: Receipt) => void
  /** Called when the check or the recording fails. The gate stays closed. */
  onError?: (err: unknown) => void
  /** Also offer optional documents when the gate already allows. They never block. */
  offerOptional?: boolean
  /** Stored with the decisions, e.g. { screen: 'signup' }. */
  metadata?: Record<string, unknown>
  /** Colour of buttons and ticked boxes (default #1f4fd1). */
  accentColor?: string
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

/**
 * Shows the gate's pending documents and renders its children only after the
 * server answers allow. Each document opens in a reader; its box unlocks once
 * the text was scrolled to the end. Optional documents are unticked boxes that
 * never block; an unticked one is recorded as declined. Errors keep the gate
 * closed.
 */
export function ConsentGate({
  client,
  gate,
  language,
  children,
  labels: custom,
  loading,
  onAllow,
  onError,
  offerOptional,
  metadata,
  accentColor = '#1f4fd1',
  style,
}: ConsentGateProps) {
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
  if (state.kind === 'loading')
    return <>{loading ?? <View style={[s.center, style]}><ActivityIndicator accessibilityLabel={labels.loading} /></View>}</>
  if (state.kind === 'error')
    return (
      <View style={[s.center, style]} accessibilityRole="alert">
        <Text style={s.body}>{labels.error}</Text>
        <Button label={labels.retry} color={accentColor} onPress={() => void check()} />
      </View>
    )
  return (
    <ConsentForm
      res={state.res}
      labels={labels}
      color={accentColor}
      style={style}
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
  color,
  style,
  onSubmit,
}: {
  res: GateResult
  labels: ConsentLabels
  color: string
  style?: ViewStyle
  onSubmit: (d: DecisionInput[]) => Promise<void>
}) {
  const docs = [...res.pending, ...res.optional_pending]
  const [read, setRead] = useState<Record<string, boolean>>({})
  const [agreed, setAgreed] = useState<Record<string, boolean>>({})
  const [open, setOpen] = useState<ConsentDocument | null>(null)
  const [busy, setBusy] = useState(false)
  const ready = res.pending.every((d) => agreed[d.version_id])

  const submit = async () => {
    if (!ready || busy) return
    setBusy(true)
    try {
      await onSubmit(
        docs.map((d) => ({ document: d.document, version_id: d.version_id, sha256: d.sha256, action: agreed[d.version_id] ? 'accept' : 'decline' })),
      )
    } finally {
      setBusy(false)
    }
  }

  return (
    <ScrollView style={style} contentContainerStyle={s.form}>
      <Text style={s.title} accessibilityRole="header">
        {labels.title}
      </Text>
      <Text style={s.body}>{labels.intro}</Text>
      {docs.map((d) => {
        const isRead = !!read[d.version_id]
        const isAgreed = !!agreed[d.version_id]
        return (
          <View key={d.version_id} style={s.card}>
            <View style={s.cardHead}>
              <Text style={s.docTitle}>{d.title}</Text>
              {!d.required && <Text style={s.tag}>{labels.optional}</Text>}
            </View>
            <Pressable accessibilityRole="button" onPress={() => setOpen(d)} style={s.link}>
              <Text style={[s.linkText, { color }]}>{isRead ? labels.reread : labels.read}</Text>
            </Pressable>
            <Pressable
              accessibilityRole="checkbox"
              accessibilityState={{ checked: isAgreed, disabled: !isRead }}
              disabled={!isRead}
              onPress={() => setAgreed((a) => ({ ...a, [d.version_id]: !isAgreed }))}
              style={[s.check, !isRead && s.disabled]}
            >
              <View style={[s.box, isAgreed && { backgroundColor: color, borderColor: color }]}>{isAgreed && <Text style={s.tick}>✓</Text>}</View>
              <Text style={s.body}>{isRead ? labels.agree : labels.readFirst}</Text>
            </Pressable>
          </View>
        )
      })}
      <Button label={busy ? labels.submitting : labels.submit} color={color} disabled={!ready || busy} onPress={() => void submit()} />
      <Reader
        doc={open}
        labels={labels}
        color={color}
        onClose={() => setOpen(null)}
        onEnd={(d) => setRead((r) => ({ ...r, [d.version_id]: true }))}
        onAccept={(d) => {
          setRead((r) => ({ ...r, [d.version_id]: true }))
          setAgreed((a) => ({ ...a, [d.version_id]: true }))
          setOpen(null)
        }}
      />
    </ScrollView>
  )
}

export interface DocumentReaderProps {
  /** The client whose `openDocument` shows documents here. */
  client: BrowserClient
  /** Only `close` is used: the close button's text. */
  labels?: Partial<ConsentLabels>
  /** Colour of the close button (default #1f4fd1), as in the gate. */
  accentColor?: string
}

interface Opened {
  doc: ConsentDocument
  shown: () => void
  done: () => void
}

/**
 * The reader that `client.openDocument(key)` shows a document in: the gate's
 * full-screen reader with the title, Close and the text, and no accept
 * button. Mount one once, for example next to your navigator; it renders
 * nothing until a document is opened. The key is added to
 * `client.openedDocuments` once the reader is on screen.
 */
export function DocumentReader({ client, labels: custom, accentColor = '#1f4fd1' }: DocumentReaderProps) {
  const labels = { ...labelsEn, ...custom }
  const [open, setOpen] = useState<Opened | null>(null)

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
  const current = useRef<Opened | null>(null)
  current.current = open
  useEffect(() => () => current.current?.done(), [])

  // The modal reports when it is on screen (onShow); a document that replaces
  // another while it is up is on screen at once.
  const visible = useRef(false)
  useEffect(() => {
    if (open && visible.current) open.shown()
  }, [open])

  return (
    <Reader
      doc={open?.doc ?? null}
      labels={labels}
      color={accentColor}
      onShow={() => {
        visible.current = true
        current.current?.shown()
      }}
      onClose={() => {
        visible.current = false
        open?.done()
        setOpen((o) => (o === open ? null : o))
      }}
    />
  )
}

/**
 * The full-screen reader of the gate and of `openDocument`. With `onAccept`
 * its button accepts once the text was scrolled to the end; without, it is
 * read-only.
 */
function Reader({
  doc,
  labels,
  color,
  onClose,
  onShow,
  onEnd,
  onAccept,
}: {
  doc: ConsentDocument | null
  labels: ConsentLabels
  color: string
  onClose: () => void
  onShow?: () => void
  onEnd?: (d: ConsentDocument) => void
  onAccept?: (d: ConsentDocument) => void
}) {
  const [atEnd, setAtEnd] = useState(false)
  useEffect(() => setAtEnd(false), [doc?.version_id])
  return (
    <Modal visible={!!doc} animationType="slide" presentationStyle="pageSheet" onRequestClose={onClose} onShow={onShow}>
      {doc && (
        <SafeAreaView style={s.reader}>
          <View style={s.readerHead}>
            <Text style={[s.docTitle, s.flex]} numberOfLines={2}>
              {doc.title}
            </Text>
            <Pressable accessibilityRole="button" onPress={onClose} hitSlop={12}>
              <Text style={[s.linkText, { color }]}>{labels.close}</Text>
            </Pressable>
          </View>
          <WebView
            style={s.flex}
            originWhitelist={['*']}
            source={{ html: page(doc) }}
            onMessage={(e) => {
              if (e.nativeEvent.data === 'end' && !atEnd) {
                setAtEnd(true)
                onEnd?.(doc)
              }
            }}
            onShouldStartLoadWithRequest={(req) => readerNavigation(req.url)}
            onOpenWindow={(e) => {
              readerNavigation(e.nativeEvent.targetUrl)
            }}
            javaScriptCanOpenWindowsAutomatically={false}
            allowFileAccess={false}
          />
          {onAccept && (
            <View style={s.readerFoot}>
              <Button label={atEnd ? labels.acceptAndClose : labels.scrollToEnd} color={color} disabled={!atEnd} onPress={() => onAccept(doc)} />
            </View>
          )}
        </SafeAreaView>
      )}
    </Modal>
  )
}

function Button({ label, color, disabled, onPress }: { label: string; color: string; disabled?: boolean; onPress: () => void }) {
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityState={{ disabled: !!disabled }}
      disabled={disabled}
      onPress={onPress}
      style={({ pressed }) => [s.button, { backgroundColor: color }, (disabled || pressed) && s.disabled]}
    >
      <Text style={s.buttonText}>{label}</Text>
    </Pressable>
  )
}

/**
 * The reader shows one generated page and never navigates. It allows only that
 * page's own load (about:blank, plus in-page anchors on iOS; Android does not
 * ask for the first load). Web, mail and phone links open outside the app;
 * every other scheme (javascript:, data:, file:, intent:, app links) is
 * blocked. Returns whether the WebView may load the URL.
 */
function readerNavigation(url: string): boolean {
  if (url === 'about:blank' || url.startsWith('about:blank#')) return true
  if (/^(https?|mailto|tel):/i.test(url)) void Linking.openURL(url)
  return false
}

const esc = (t: string) => t.replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' })[c]!)

// The text is sanitized by the server when it is saved; the reader only adds
// styling and a script that reports when the end has been reached.
function page(d: ConsentDocument): string {
  return `<!doctype html><html lang="${esc(d.language)}"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<style>
body{font:16px/1.6 -apple-system,system-ui,Roboto,sans-serif;color:#1d1d1f;margin:0;padding:16px 20px 40px;-webkit-text-size-adjust:100%}
h1,h2,h3{line-height:1.3}a{color:#1f4fd1}table{border-collapse:collapse}td,th{border:1px solid #ddd;padding:4px 8px}
@media (prefers-color-scheme:dark){body{background:#111;color:#eee}a{color:#8fb0ff}td,th{border-color:#444}}
</style></head><body><h1>${esc(d.title)}</h1>${d.body_html ?? ''}
<script>(function(){var sent=false;function check(){if(sent)return;var e=document.scrollingElement||document.documentElement;
if(e.scrollTop+window.innerHeight>=e.scrollHeight-24){sent=true;window.ReactNativeWebView.postMessage('end');}}
window.addEventListener('scroll',check,{passive:true});window.addEventListener('load',check);setTimeout(check,300);})();</script>
</body></html>`
}

const s = StyleSheet.create({
  flex: { flex: 1 },
  center: { padding: 24, alignItems: 'center', justifyContent: 'center', gap: 12 },
  form: { padding: 20, gap: 12 },
  title: { fontSize: 22, fontWeight: '600' },
  body: { fontSize: 15, lineHeight: 21, flexShrink: 1 },
  card: { borderWidth: StyleSheet.hairlineWidth, borderColor: '#c7c7cc', borderRadius: 10, padding: 14, gap: 8 },
  cardHead: { flexDirection: 'row', alignItems: 'center', gap: 8 },
  docTitle: { fontSize: 17, fontWeight: '600', flexShrink: 1 },
  tag: { fontSize: 12, color: '#6e6e73', borderWidth: StyleSheet.hairlineWidth, borderColor: '#c7c7cc', borderRadius: 4, paddingHorizontal: 6, paddingVertical: 1 },
  link: { alignSelf: 'flex-start', paddingVertical: 4 },
  linkText: { fontSize: 15, fontWeight: '600' },
  check: { flexDirection: 'row', alignItems: 'center', gap: 10, paddingVertical: 4 },
  box: { width: 22, height: 22, borderRadius: 5, borderWidth: 1.5, borderColor: '#8e8e93', alignItems: 'center', justifyContent: 'center' },
  tick: { color: '#fff', fontSize: 14, fontWeight: '700' },
  disabled: { opacity: 0.5 },
  button: { borderRadius: 10, paddingVertical: 14, paddingHorizontal: 20, alignItems: 'center', marginTop: 8 },
  buttonText: { color: '#fff', fontSize: 16, fontWeight: '600' },
  reader: { flex: 1 },
  readerHead: { flexDirection: 'row', alignItems: 'center', gap: 12, paddingHorizontal: 20, paddingVertical: 14 },
  readerFoot: { paddingHorizontal: 20, paddingBottom: 12 },
})
