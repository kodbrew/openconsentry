import 'package:flutter/widgets.dart';
import 'package:url_launcher/url_launcher.dart';
import 'package:webview_flutter/webview_flutter.dart';
import 'package:webview_flutter_android/webview_flutter_android.dart';

import 'models.dart';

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

const _lightCss =
    ':root{color-scheme:light}body{background:#fff;color:#1d1d1f}a{color:#1f4fd1}td,th{border-color:#ddd}';
const _darkCss =
    ':root{color-scheme:dark}body{background:#111;color:#eee}a{color:#8fb0ff}td,th{border-color:#444}';

/// The text is sanitized by the server when it is saved; the reader only adds
/// styling and a script that reports when the end has been reached.
///
/// [dark] picks the colours. The reader passes the app `Theme`'s brightness,
/// like the gate, not the platform's colour scheme.
String readerPage(ConsentDocument d, {bool dark = false}) =>
    '''<!doctype html><html lang="${_esc(d.language)}"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="${dark ? 'dark' : 'light'}">
<style>
body{font:16px/1.6 -apple-system,system-ui,Roboto,sans-serif;margin:0;padding:16px 20px 40px;-webkit-text-size-adjust:100%}
h1,h2,h3{line-height:1.3}table{border-collapse:collapse}td,th{border:1px solid;padding:4px 8px}
${dark ? _darkCss : _lightCss}
</style></head><body><h1>${_esc(d.title)}</h1>${d.bodyHtml ?? ''}
<script>(function(){var sent=false;function check(){if(sent)return;var e=document.scrollingElement||document.documentElement;
if(e.scrollTop+window.innerHeight>=e.scrollHeight-24){sent=true;window.$readerChannel.postMessage('end');}}
window.addEventListener('scroll',check,{passive:true});window.addEventListener('load',check);setTimeout(check,300);})();</script>
</body></html>''';

/// Builds the view that shows [html] and calls [onEnd] once the text was
/// scrolled to the end.
typedef ReaderViewBuilder = Widget Function(
  BuildContext context,
  String html,
  VoidCallback onEnd,
);

/// The reader's text view. Tests replace it, since a web view needs a device.
ReaderViewBuilder readerViewBuilder = (context, html, onEnd) =>
    ReaderWebView(html: html, onEnd: onEnd);

/// The document text in a web view.
class ReaderWebView extends StatefulWidget {
  const ReaderWebView({super.key, required this.html, required this.onEnd});

  final String html;
  final VoidCallback onEnd;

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
    _controller
      ..setJavaScriptMode(JavaScriptMode.unrestricted)
      ..addJavaScriptChannel(
        readerChannel,
        onMessageReceived: (m) {
          if (m.message == 'end') widget.onEnd();
        },
      )
      ..setNavigationDelegate(
        NavigationDelegate(onNavigationRequest: (req) => _decide(req.url)),
      )
      ..loadHtmlString(widget.html);
  }

  @override
  void didUpdateWidget(ReaderWebView old) {
    super.didUpdateWidget(old);
    // The page changes with the app's brightness.
    if (old.html != widget.html) _controller.loadHtmlString(widget.html);
  }

  NavigationDecision _decide(String url) {
    switch (readerNavigation(url)) {
      case ReaderNavigation.allow:
        return NavigationDecision.navigate;
      case ReaderNavigation.openExternally:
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
