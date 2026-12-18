// The reader: full screen on phones, a 760-wide modal on tablets (600 and
// wider). From the gate it has a reading-progress bar and the Accept footer;
// from openDocument only Close.
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { AccessibilityInfo, ActivityIndicator, Linking, Modal, SafeAreaView, Text, View, useWindowDimensions } from 'react-native'
import { WebView } from 'react-native-webview'
import type { ConsentDocument } from '@openconsentry/react/client'
import { readerLine, type ConsentLabels } from '@openconsentry/react/labels'
import type { ResolvedTheme } from '@openconsentry/react/theme'
import { Button, StateView } from './ui.js'
import { readerCss, type Styles } from './theme.js'

export type ReaderContent = null | { kind: 'loading' } | { kind: 'error'; retry: () => void } | { kind: 'doc'; doc: ConsentDocument }

/** The gate's part: the end rule and the Accept button. */
export interface ReaderGate {
  requireScrollToEnd: boolean
  onEnd: () => void
  onAccept: () => void
}

export function Reader({
  content,
  contentKey,
  labels,
  theme,
  s,
  gate,
  onShow,
  onClose,
}: {
  content: ReaderContent
  /** Changes when another document (or another opening of the same one) is shown. */
  contentKey?: string | number
  labels: ConsentLabels
  theme: ResolvedTheme
  s: Styles
  gate?: ReaderGate
  onShow?: () => void
  onClose: () => void
}) {
  const { width, height } = useWindowDimensions()
  const wide = width >= 600
  const doc = content?.kind === 'doc' ? content.doc : null
  const bodyKey = `${contentKey ?? ''}:${doc ? doc.version_id : (content?.kind ?? '')}`
  const inner = content && <ReaderBody key={bodyKey} content={content} labels={labels} theme={theme} s={s} gate={gate} wide={wide} onClose={onClose} />
  return (
    <Modal
      visible={!!content}
      transparent={wide}
      animationType={wide ? 'fade' : 'slide'}
      presentationStyle={wide ? 'overFullScreen' : 'fullScreen'}
      supportedOrientations={['portrait', 'landscape']}
      statusBarTranslucent={wide}
      onRequestClose={onClose}
      onShow={onShow}
    >
      {wide ? (
        <View style={s.scrim}>
          <View style={[s.readerCard, { width: Math.min(760, width - 48), height: Math.min(720, height - 48) }]} accessibilityViewIsModal>
            {inner}
          </View>
        </View>
      ) : (
        <SafeAreaView style={s.reader}>{inner}</SafeAreaView>
      )}
    </Modal>
  )
}

function ReaderBody({
  content,
  labels,
  theme,
  s,
  gate,
  wide,
  onClose,
}: {
  content: NonNullable<ReaderContent>
  labels: ConsentLabels
  theme: ResolvedTheme
  s: Styles
  gate?: ReaderGate
  wide: boolean
  onClose: () => void
}) {
  const doc = content.kind === 'doc' ? content.doc : null
  const empty = !!doc && !(doc.body_html ?? '').trim()
  // Made once per document and theme: a new page (and nonce) would reload the web view.
  const html = useMemo(() => (doc && !empty ? page(doc, theme) : ''), [doc, empty, theme])
  // Every open starts at the top with no progress and Accept locked: reaching
  // the end is evidence for this open only, even when an earlier one got there.
  const [progress, setProgress] = useState(0)
  const [ended, setEnded] = useState(false)
  const endedRef = useRef(false)
  const gateRef = useRef(gate)
  gateRef.current = gate

  const accept = labels.acceptAndClose
  const reach = useCallback(() => {
    setProgress(1)
    if (endedRef.current) return
    endedRef.current = true
    setEnded(true)
    gateRef.current?.onEnd()
    // Tell a screen reader that Accept is available now.
    if (gateRef.current?.requireScrollToEnd) AccessibilityInfo.announceForAccessibility?.(accept)
  }, [accept])

  // A document without text counts as read to its end.
  useEffect(() => {
    if (empty) reach()
  }, [empty, reach])

  let main
  if (content.kind === 'loading') {
    main = (
      <View style={s.readerLoading} accessibilityState={{ busy: true }}>
        <View style={s.progress} accessibilityRole="progressbar">
          <ActivityIndicator size="small" color={theme.tokens.secondaryText} />
          <Text style={s.progressText}>{labels.loadingDocument}</Text>
        </View>
        {[96, 88, 92, 60, 40, 94, 90, 70].map((w, i) => (
          <View key={i} style={[s.skeleton, { height: 14, width: `${w}%` }]} />
        ))}
      </View>
    )
  } else if (content.kind === 'error') {
    main = <StateView s={s} error title={labels.documentErrorTitle} text={labels.errorMessage} action={{ label: labels.retry, glyph: 'reload', onPress: content.retry }} />
  } else if (empty) {
    main = <StateView s={s} title={labels.documentEmptyTitle} text={labels.documentEmptyMessage} />
  } else {
    main = (
      <WebView
        style={s.flex}
        originWhitelist={['*']}
        source={{ html }}
        onMessage={(e) => {
          const m = e.nativeEvent.data
          if (m === 'end') reach()
          else if (m.startsWith('p:') && !endedRef.current) setProgress((p) => Math.max(p, Math.min(1, Number(m.slice(2)) || 0)))
        }}
        onShouldStartLoadWithRequest={(req) => readerNavigation(req.url)}
        onOpenWindow={(e) => {
          readerNavigation(e.nativeEvent.targetUrl)
        }}
        javaScriptCanOpenWindowsAutomatically={false}
        allowFileAccess={false}
      />
    )
  }

  const locked = !!gate && gate.requireScrollToEnd && !ended
  return (
    <>
      <View style={s.readerHead}>
        <View style={s.readerHeading}>
          <Text style={s.readerTitle} numberOfLines={1} accessibilityRole="header">
            {doc ? doc.title : content.kind === 'loading' ? labels.loadingDocument : labels.documentErrorTitle}
          </Text>
          {doc && <Text style={s.readerMeta}>{readerLine(labels, doc.version, doc.language)}</Text>}
        </View>
        <Button s={s} variant="plain" label={labels.close} glyph="close" onPress={onClose} />
        {gate && doc && <View style={[s.readerProgress, { width: `${Math.round(progress * 100)}%` }]} importantForAccessibility="no" />}
      </View>
      <View style={s.flex}>{main}</View>
      {gate && doc && (
        <View style={[s.readerFoot, wide && s.readerFootWide]}>
          {locked ? (
            <Button s={s} variant="disabled" wide={wide} label={labels.scrollToEnd} onPress={() => {}} />
          ) : (
            <Button s={s} variant="primary" wide={wide} glyph="tick" label={labels.acceptAndClose} onPress={() => gate.onAccept()} />
          )}
        </View>
      )}
    </>
  )
}

/**
 * The reader shows one generated page and never navigates. It allows only that
 * page's own load (about:blank, plus in-page anchors on iOS; Android does not
 * ask for the first load). Web, mail and phone links open outside the app;
 * every other scheme (javascript:, data:, file:, intent:, app links) is
 * blocked. Returns whether the WebView may load the URL.
 */
export function readerNavigation(url: string): boolean {
  if (url === 'about:blank' || url.startsWith('about:blank#')) return true
  if (/^(https?|mailto|tel):/i.test(url)) void Linking.openURL(url)
  return false
}

const esc = (t: string) => t.replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' })[c]!)

// The text is sanitized by the server when it is saved; the reader only adds
// the theme's styling and a script that reports the reading progress and the
// end. The end is the last element in view, found by an IntersectionObserver:
// a screen reader that moves to it scrolls it into view, so that counts too.
// The page's Content Security Policy is a second line behind the sanitizer:
// only the reader's own script runs (by its nonce), nothing is fetched but
// images, and no form posts anywhere.
export function page(d: ConsentDocument, theme: ResolvedTheme): string {
  const nonce = Array.from({ length: 4 }, () => Math.floor(Math.random() * 0x100000000).toString(36)).join('')
  const csp = `default-src 'none'; script-src 'nonce-${nonce}'; style-src 'unsafe-inline'; img-src https: data:; form-action 'none'; base-uri 'none'`
  return `<!doctype html><html lang="${esc(d.language)}"><head><meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="${csp}">
<meta name="viewport" content="width=device-width, initial-scale=1">
<style>${readerCss(theme)}</style></head><body><main>${d.body_html ?? ''}</main><div id="oc-end" aria-hidden="true"></div>
<script nonce="${nonce}">(function(){var sent=false,last=-1;function post(m){window.ReactNativeWebView&&window.ReactNativeWebView.postMessage(m)}
function end(){if(sent)return;sent=true;post('end')}
function check(){var e=document.scrollingElement||document.documentElement;var max=e.scrollHeight-window.innerHeight;
if(max<=2||e.scrollTop>=max-2){end();return}var p=Math.round(e.scrollTop/max*100)/100;if(p!==last){last=p;post('p:'+p)}}
window.addEventListener('scroll',check,{passive:true});window.addEventListener('load',check);window.addEventListener('resize',check);setTimeout(check,300);
if('IntersectionObserver' in window){new IntersectionObserver(function(es){es.forEach(function(x){if(x.isIntersecting)end()})}).observe(document.getElementById('oc-end'))}})();</script>
</body></html>`
}
