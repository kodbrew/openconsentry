import 'dart:math';

import 'package:flutter/material.dart';
import 'package:url_launcher/url_launcher.dart';
import 'package:webview_flutter/webview_flutter.dart';
import 'package:webview_flutter_android/webview_flutter_android.dart';

import 'models.dart';
import 'theme.dart';

/// What the reader does with a navigation.
enum ReaderNavigation {
  /// The reader's own page (about:blank, or an anchor in it).
  allow,

  /// A web, mail or phone link: opened outside the app.
  openExternally,

  /// Any other scheme (javascript:, data:, file:, intent:, app links): blocked.
  block,
}

/// The reader shows one generated page and never navigates. It allows only
/// that page's own load and its in-page anchors. Web, mail and phone links
/// open outside the app; every other scheme is blocked.
ReaderNavigation readerNavigation(String url) {
  if (url == 'about:blank' || url.startsWith('about:blank#')) {
    return ReaderNavigation.allow;
  }
  if (RegExp(r'^(https?|mailto|tel):', caseSensitive: false).hasMatch(url)) {
    return ReaderNavigation.openExternally;
  }
  return ReaderNavigation.block;
}

/// The name of the JavaScript channel the page reports the end through.
const readerChannel = 'OpenConsentry';

String _esc(String t) => t.replaceAllMapped(
  RegExp('[&<>"]'),
  (m) => const {'&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;'}[m[0]]!,
);

String? _cssFamily(String? name) {
  if (name == null ||
      name.isEmpty ||
      !RegExp(r'^[\p{L}\p{N} ._-]+$', unicode: true).hasMatch(name)) {
    return null;
  }
  return '"$name", ';
}

/// The reader's page: the document's HTML (sanitized by the server when it
/// was saved) in the theme's colours and font, and a script that reports the
/// reading progress (`p:0` to `p:100`) and the end (`end`). The end counts
/// once the last element is on screen, so a screen reader moving through the
/// text reaches it too.
///
/// A Content-Security-Policy allows only the page's own styles, https or
/// data images and the reader's script, by its [nonce] (one random value per
/// run of the app, so a rebuild does not reload the page): no other script,
/// not even an inline handler in the text.
///
/// [textScale] follows the app's text scaler.
String readerPage(
  ConsentDocument d, {
  ResolvedTheme? theme,
  double textScale = 1,
  String? nonce,
}) {
  final n = nonce ?? _nonce;
  final t = theme ?? defaultResolvedTheme;
  final family = _cssFamily(t.fontFamily) ?? '';
  final scale = textScale.clamp(0.5, 4).toStringAsFixed(3);
  return '''<!doctype html><html lang="${_esc(d.language)}"><head><meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; img-src https: data:; script-src 'nonce-$n'">
<meta name="viewport" content="width=device-width, initial-scale=1">
<style>
:root{--oc-text:${t.tokens.text};--oc-surface:${t.tokens.surface};--oc-accent-text:${t.accentTextRgb};--oc-divider:${t.dividerRgb};--oc-subtle-fill:${t.subtleFillRgb};color-scheme:${t.dark ? 'dark' : 'light'};font-size:calc(16px * $scale)}
html,body{background:var(--oc-surface)}
body{font:400 1rem/1.625 $family-apple-system,system-ui,Roboto,sans-serif;color:var(--oc-text);margin:0;padding:20px 20px 32px;-webkit-text-size-adjust:100%;overflow-wrap:break-word}
main{max-width:68ch}
@media (min-width:600px){body{padding:28px 40px 40px}}
h1,h2,h3,h4{font-weight:600;line-height:1.37}h2{font-size:1.1875rem;margin:1.5em 0 .5em}
a{color:var(--oc-accent-text);text-decoration:underline;text-underline-offset:3px}
table{border-collapse:collapse;width:100%}td,th{border:1px solid var(--oc-divider);padding:6px 10px;text-align:left}
th{background:var(--oc-subtle-fill);font-weight:600}
img{max-width:100%;height:auto}
#oc-end{height:1px}
</style></head><body><main>${d.bodyHtml ?? ''}</main><div id="oc-end" aria-hidden="true"></div>
<script nonce="$n">(function(){var h=window.$readerChannel,sent=false,last=-1;
function check(){var e=document.scrollingElement||document.documentElement,max=e.scrollHeight-window.innerHeight;
var p=max<=0?1:Math.min(1,Math.max(0,e.scrollTop/max)),m=document.getElementById('oc-end');
if((m&&m.getBoundingClientRect().top<=window.innerHeight+1)||e.scrollTop+window.innerHeight>=e.scrollHeight-24){p=1;
if(!sent){sent=true;h.postMessage('end');}}var q=Math.round(p*100);if(q!==last){last=q;h.postMessage('p:'+q);}}
window.addEventListener('scroll',check,{passive:true});window.addEventListener('resize',check);
window.addEventListener('load',check);document.addEventListener('focusin',check);setTimeout(check,300);
if('IntersectionObserver' in window){new IntersectionObserver(function(x){if(x.some(function(i){return i.isIntersecting}))check();})
.observe(document.getElementById('oc-end'));}})();</script>
</body></html>''';
}

/// Builds the view that shows [html], calls [onEnd] once the text was
/// scrolled to the end and [onProgress] with the reading progress (0 to 1).
typedef ReaderViewBuilder =
    Widget Function(
      BuildContext context,
      String html,
      VoidCallback onEnd,
      ValueChanged<double> onProgress,
    );

/// The reader's text view in a web view.
Widget webReaderView(
  BuildContext context,
  String html,
  VoidCallback onEnd,
  ValueChanged<double> onProgress,
) => ReaderWebView(html: html, onEnd: onEnd, onProgress: onProgress);

/// The reader's text view. Tests swap it, since a web view needs a device,
/// and set it back to [webReaderView] afterwards.
ReaderViewBuilder readerViewBuilder = webReaderView;

/// Reads a message of the page's script: `end`, or `p:NN`.
@visibleForTesting
void handleReaderMessage(
  String message,
  VoidCallback onEnd,
  ValueChanged<double>? onProgress,
) {
  if (message == 'end') {
    onEnd();
  } else if (message.startsWith('p:')) {
    final v = double.tryParse(message.substring(2));
    if (v != null) onProgress?.call((v / 100).clamp(0, 1).toDouble());
  }
}

/// The document text in a web view.
class ReaderWebView extends StatefulWidget {
  const ReaderWebView({
    super.key,
    required this.html,
    required this.onEnd,
    this.onProgress,
  });

  final String html;
  final VoidCallback onEnd;
  final ValueChanged<double>? onProgress;

  @override
  State<ReaderWebView> createState() => _ReaderWebViewState();
}

class _ReaderWebViewState extends State<ReaderWebView> {
  late final WebViewController _controller;

  @override
  void initState() {
    super.initState();
    _controller = WebViewController();
    final platform = _controller.platform;
    if (platform is AndroidWebViewController) {
      platform.setAllowFileAccess(false);
    }
    // Transparent until the page paints, so dark mode never flashes white.
    _controller
        .setBackgroundColor(const Color(0x00000000))
        .catchError((Object _) {});
    _controller
      ..setJavaScriptMode(JavaScriptMode.unrestricted)
      ..addJavaScriptChannel(
        readerChannel,
        onMessageReceived: (m) =>
            handleReaderMessage(m.message, widget.onEnd, widget.onProgress),
      )
      ..setNavigationDelegate(
        NavigationDelegate(onNavigationRequest: (req) => _decide(req.url)),
      )
      ..loadHtmlString(widget.html);
  }

  @override
  void didUpdateWidget(ReaderWebView old) {
    super.didUpdateWidget(old);
    // The page changes with the app's brightness, theme and text size.
    if (old.html != widget.html) _controller.loadHtmlString(widget.html);
  }

  NavigationDecision _decide(String url) {
    switch (readerNavigation(url)) {
      case ReaderNavigation.allow:
        return NavigationDecision.navigate;
      case ReaderNavigation.openExternally:
        // Every http(s), mailto and tel navigation opens outside the app,
        // not only a tap: webview_flutter's NavigationRequest does not say
        // whether a link was tapped (Swift checks .linkActivated instead).
        // That is safe only because nothing on the page navigates by itself:
        // the server's HTML sanitizer (internal/htmlsafe) keeps only text
        // elements and links, so no <meta> refresh, <form> or <iframe>, and
        // the page's Content-Security-Policy runs no script but the reader's
        // own. Loosen either and a document could open URLs unasked.
        final uri = Uri.tryParse(url);
        if (uri != null) {
          launchUrl(
            uri,
            mode: LaunchMode.externalApplication,
          ).catchError((Object _) => false);
        }
        return NavigationDecision.prevent;
      case ReaderNavigation.block:
        return NavigationDecision.prevent;
    }
  }

  @override
  Widget build(BuildContext context) => WebViewWidget(controller: _controller);
}

/// The reader pages' script-src nonce.
final _nonce = () {
  final random = Random.secure();
  return [
    for (var i = 0; i < 16; i++)
      random.nextInt(256).toRadixString(16).padLeft(2, '0'),
  ].join();
}();
