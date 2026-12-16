import OpenConsentry
import SwiftUI
import WebKit

#if canImport(UIKit)
import UIKit
#elseif canImport(AppKit)
import AppKit
#endif

/// What the reader does with a navigation.
enum ReaderNavigation: Equatable {
    /// The reader's own page (about:blank, or an anchor in it).
    case allow
    /// A web, mail or phone link: opened outside the app.
    case openExternally
    /// Any other scheme (javascript:, data:, file:, app links): blocked.
    case block
}

/// The reader shows one generated page and never navigates. It allows only that
/// page's own load and its in-page anchors. Web, mail and phone links open
/// outside the app; every other scheme is blocked.
func readerNavigation(_ url: URL?) -> ReaderNavigation {
    guard let url else { return .block }
    let s = url.absoluteString
    if s == "about:blank" || s.hasPrefix("about:blank#") { return .allow }
    switch url.scheme?.lowercased() {
    case "http", "https", "mailto", "tel": return .openExternally
    default: return .block
    }
}

private func esc(_ t: String) -> String {
    var out = ""
    for c in t {
        switch c {
        case "&": out += "&amp;"
        case "<": out += "&lt;"
        case ">": out += "&gt;"
        case "\"": out += "&quot;"
        default: out.append(c)
        }
    }
    return out
}

let readerMessage = "openconsentry"

/// The text is sanitized by the server when it is saved; the reader only adds
/// styling and a script that reports when the end has been reached.
func readerPage(_ d: ConsentDocument) -> String {
    """
    <!doctype html><html lang="\(esc(d.language))"><head><meta charset="utf-8">
    <meta name="viewport" content="width=device-width, initial-scale=1">
    <style>
    body{font:16px/1.6 -apple-system,system-ui,sans-serif;color:#1d1d1f;margin:0;padding:16px 20px 40px;-webkit-text-size-adjust:100%}
    h1,h2,h3{line-height:1.3}a{color:#1f4fd1}table{border-collapse:collapse}td,th{border:1px solid #ddd;padding:4px 8px}
    @media (prefers-color-scheme:dark){body{background:#111;color:#eee}a{color:#8fb0ff}td,th{border-color:#444}}
    </style></head><body><h1>\(esc(d.title))</h1>\(d.bodyHtml ?? "")
    <script>(function(){var sent=false;function check(){if(sent)return;var e=document.scrollingElement||document.documentElement;
    if(e.scrollTop+window.innerHeight>=e.scrollHeight-24){sent=true;window.webkit.messageHandlers.\(readerMessage).postMessage('end');}}
    window.addEventListener('scroll',check,{passive:true});window.addEventListener('load',check);setTimeout(check,300);})();</script>
    </body></html>
    """
}

@MainActor
final class ReaderCoordinator: NSObject, WKNavigationDelegate, WKUIDelegate, WKScriptMessageHandler {
    var onEnd: () -> Void

    init(onEnd: @escaping () -> Void) {
        self.onEnd = onEnd
    }

    func makeWebView(html: String) -> WKWebView {
        let config = WKWebViewConfiguration()
        config.preferences.javaScriptCanOpenWindowsAutomatically = false
        config.userContentController.add(WeakHandler(self), name: readerMessage)
        let view = WKWebView(frame: .zero, configuration: config)
        view.navigationDelegate = self
        view.uiDelegate = self
        view.loadHTMLString(html, baseURL: nil)
        return view
    }

    static func dismantle(_ view: WKWebView) {
        view.configuration.userContentController.removeScriptMessageHandler(forName: readerMessage)
        view.navigationDelegate = nil
        view.uiDelegate = nil
    }

    func userContentController(_ controller: WKUserContentController, didReceive message: WKScriptMessage) {
        if message.body as? String == "end" { onEnd() }
    }

    func webView(_ webView: WKWebView, decidePolicyFor navigationAction: WKNavigationAction) async -> WKNavigationActionPolicy {
        decide(navigationAction.request.url) ? .allow : .cancel
    }

    func webView(_ webView: WKWebView, createWebViewWith configuration: WKWebViewConfiguration,
                 for navigationAction: WKNavigationAction, windowFeatures: WKWindowFeatures) -> WKWebView? {
        _ = decide(navigationAction.request.url)
        return nil
    }

    private func decide(_ url: URL?) -> Bool {
        switch readerNavigation(url) {
        case .allow:
            return true
        case .openExternally:
            if let url { openExternally(url) }
            return false
        case .block:
            return false
        }
    }

    private func openExternally(_ url: URL) {
        #if canImport(UIKit)
        UIApplication.shared.open(url)
        #elseif canImport(AppKit)
        NSWorkspace.shared.open(url)
        #endif
    }
}

/// WKUserContentController keeps its handlers; this keeps the coordinator weakly.
private final class WeakHandler: NSObject, WKScriptMessageHandler {
    weak var target: WKScriptMessageHandler?

    init(_ target: WKScriptMessageHandler) {
        self.target = target
    }

    func userContentController(_ controller: WKUserContentController, didReceive message: WKScriptMessage) {
        target?.userContentController(controller, didReceive: message)
    }
}

#if canImport(UIKit)
struct ReaderWebView: UIViewRepresentable {
    let html: String
    let onEnd: () -> Void

    func makeCoordinator() -> ReaderCoordinator { ReaderCoordinator(onEnd: onEnd) }

    func makeUIView(context: Context) -> WKWebView { context.coordinator.makeWebView(html: html) }

    func updateUIView(_ view: WKWebView, context: Context) { context.coordinator.onEnd = onEnd }

    static func dismantleUIView(_ view: WKWebView, coordinator: ReaderCoordinator) { ReaderCoordinator.dismantle(view) }
}
#elseif canImport(AppKit)
struct ReaderWebView: NSViewRepresentable {
    let html: String
    let onEnd: () -> Void

    func makeCoordinator() -> ReaderCoordinator { ReaderCoordinator(onEnd: onEnd) }

    func makeNSView(context: Context) -> WKWebView { context.coordinator.makeWebView(html: html) }

    func updateNSView(_ view: WKWebView, context: Context) { context.coordinator.onEnd = onEnd }

    static func dismantleNSView(_ view: WKWebView, coordinator: ReaderCoordinator) { ReaderCoordinator.dismantle(view) }
}
#endif
