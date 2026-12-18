import OpenConsentry
import SwiftUI
import WebKit

#if canImport(UIKit)
import UIKit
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

/// A font family name as a CSS string, or nil when it holds characters that do not belong in one.
private func cssFamily(_ name: String?) -> String? {
    guard let name, !name.isEmpty,
          name.allSatisfy({ $0.isLetter || $0.isNumber || $0 == " " || $0 == "-" || $0 == "_" || $0 == "." })
    else { return nil }
    return "\"\(name)\", "
}

/// The text is sanitized by the server when it is saved; the reader adds the
/// theme's colours and font as CSS variables. The page loads nothing (its
/// content security policy allows only its own styles and https or data
/// images) and its own scripts never run; ``readerScript`` reports the reading
/// progress.
///
/// - Parameter textScale: Dynamic Type's scale of the 16 pt body text.
func readerPage(_ d: ConsentDocument, theme: ResolvedTheme, textScale: CGFloat = 1) -> String {
    let t = theme
    let family = cssFamily(t.fontFamily) ?? ""
    let scale = String(format: "%.3f", max(0.5, min(textScale, 4)))
    return """
    <!doctype html><html lang="\(esc(d.language))"><head><meta charset="utf-8">
    <meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; img-src https: data:">
    <meta name="viewport" content="width=device-width, initial-scale=1">
    <style>
    :root{--oc-text:\(t.tokens.text);--oc-surface:\(t.tokens.surface);--oc-accent-text:\(t.accentText);\
    --oc-divider:\(t.divider);--oc-subtle-fill:\(t.subtleFill);color-scheme:\(t.dark ? "dark" : "light");\
    font-size:calc(16px * \(scale))}
    html,body{background:var(--oc-surface)}
    body{font:400 1rem/1.625 \(family)-apple-system,system-ui,sans-serif;color:var(--oc-text);margin:0;\
    padding:20px 20px 32px;-webkit-text-size-adjust:100%;overflow-wrap:break-word}
    main{max-width:68ch}
    @media (min-width:600px){body{padding:28px 40px 40px}}
    h1,h2,h3,h4{font-weight:600;line-height:1.37}h2{font-size:1.1875rem;margin:1.5em 0 .5em}
    a{color:var(--oc-accent-text);text-decoration:underline;text-underline-offset:3px}
    table{border-collapse:collapse;width:100%}td,th{border:1px solid var(--oc-divider);padding:6px 10px;text-align:left}
    th{background:var(--oc-subtle-fill);font-weight:600}
    img{max-width:100%;height:auto}
    #oc-end{height:1px}
    </style></head><body><main>\(d.bodyHtml ?? "")</main><div id="oc-end" aria-hidden="true"></div>
    </body></html>
    """
}

/// Reports the reading progress (`p:0` to `p:100`) and the end (`end`). It runs in the app's own script
/// world, so it works while the page's scripts are off. The end counts once the bottom of the last
/// element is on screen, which is also where a screen reader's last element scrolls to.
let readerScript = """
(function(){var h=window.webkit.messageHandlers.\(readerMessage),sent=false,last=-1;
function check(){var e=document.scrollingElement||document.documentElement,max=e.scrollHeight-window.innerHeight;
var p=max<=0?1:Math.min(1,Math.max(0,e.scrollTop/max)),m=document.getElementById('oc-end');
if((m&&m.getBoundingClientRect().top<=window.innerHeight+1)||e.scrollTop+window.innerHeight>=e.scrollHeight-24){p=1;
if(!sent){sent=true;h.postMessage('end');}}var q=Math.round(p*100);if(q!==last){last=q;h.postMessage('p:'+q);}}
window.addEventListener('scroll',check,{passive:true});window.addEventListener('resize',check);
window.addEventListener('load',check);document.addEventListener('focusin',check);setTimeout(check,300);
var end=document.getElementById('oc-end');
if(end&&'IntersectionObserver' in window){new IntersectionObserver(function(x){if(x.some(function(i){return i.isIntersecting}))check();})
.observe(end);}})();
"""

@MainActor
final class ReaderCoordinator: NSObject, WKNavigationDelegate, WKUIDelegate, WKScriptMessageHandler {
    var onEnd: () -> Void
    var onProgress: (Double) -> Void
    /// Opens a web, mail or phone link outside the app.
    var openURL: OpenURLAction?
    var html = ""

    init(onEnd: @escaping () -> Void, onProgress: @escaping (Double) -> Void) {
        self.onEnd = onEnd
        self.onProgress = onProgress
    }

    func makeWebView(html: String) -> WKWebView {
        self.html = html
        let config = WKWebViewConfiguration()
        config.websiteDataStore = .nonPersistent()
        config.preferences.javaScriptCanOpenWindowsAutomatically = false
        // The page's own scripts never run; the reader's script runs in the app's world.
        config.defaultWebpagePreferences.allowsContentJavaScript = false
        config.userContentController.addUserScript(WKUserScript(source: readerScript, injectionTime: .atDocumentEnd,
                                                                forMainFrameOnly: true, in: .defaultClient))
        config.userContentController.add(WeakHandler(self), contentWorld: .defaultClient, name: readerMessage)
        let view = WKWebView(frame: .zero, configuration: config)
        view.navigationDelegate = self
        view.uiDelegate = self
        #if canImport(UIKit)
        view.isOpaque = false
        view.backgroundColor = .clear
        view.scrollView.backgroundColor = .clear
        #endif
        view.loadHTMLString(html, baseURL: nil)
        return view
    }

    /// Loads the page again when it changed (another theme or text size).
    func update(_ view: WKWebView, html: String) {
        guard html != self.html else { return }
        self.html = html
        view.loadHTMLString(html, baseURL: nil)
    }

    static func dismantle(_ view: WKWebView) {
        view.configuration.userContentController.removeScriptMessageHandler(forName: readerMessage, contentWorld: .defaultClient)
        view.navigationDelegate = nil
        view.uiDelegate = nil
    }

    func userContentController(_ controller: WKUserContentController, didReceive message: WKScriptMessage) {
        guard let body = message.body as? String else { return }
        if body == "end" {
            onEnd()
        } else if body.hasPrefix("p:"), let v = Double(body.dropFirst(2)) {
            onProgress(min(max(v / 100, 0), 1))
        }
    }

    func webView(_ webView: WKWebView, decidePolicyFor navigationAction: WKNavigationAction) async -> WKNavigationActionPolicy {
        decide(navigationAction) ? .allow : .cancel
    }

    func webView(_ webView: WKWebView, createWebViewWith configuration: WKWebViewConfiguration,
                 for navigationAction: WKNavigationAction, windowFeatures: WKWindowFeatures) -> WKWebView? {
        _ = decide(navigationAction)
        return nil
    }

    private func decide(_ action: WKNavigationAction) -> Bool {
        let url = action.request.url
        switch readerNavigation(url) {
        case .allow:
            return true
        case .openExternally:
            // Only a tap on a link leaves the app, never a navigation the page starts by itself.
            if action.navigationType == .linkActivated, let url { openURL?(url) }
            return false
        case .block:
            return false
        }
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
    var onProgress: (Double) -> Void = { _ in }
    @Environment(\.openURL) private var openURL

    func makeCoordinator() -> ReaderCoordinator { ReaderCoordinator(onEnd: onEnd, onProgress: onProgress) }

    func makeUIView(context: Context) -> WKWebView {
        context.coordinator.openURL = openURL
        return context.coordinator.makeWebView(html: html)
    }

    func updateUIView(_ view: WKWebView, context: Context) {
        context.coordinator.openURL = openURL
        context.coordinator.onEnd = onEnd
        context.coordinator.onProgress = onProgress
        context.coordinator.update(view, html: html)
    }

    static func dismantleUIView(_ view: WKWebView, coordinator: ReaderCoordinator) { ReaderCoordinator.dismantle(view) }
}
#elseif canImport(AppKit)
struct ReaderWebView: NSViewRepresentable {
    let html: String
    let onEnd: () -> Void
    var onProgress: (Double) -> Void = { _ in }
    @Environment(\.openURL) private var openURL

    func makeCoordinator() -> ReaderCoordinator { ReaderCoordinator(onEnd: onEnd, onProgress: onProgress) }

    func makeNSView(context: Context) -> WKWebView {
        context.coordinator.openURL = openURL
        return context.coordinator.makeWebView(html: html)
    }

    func updateNSView(_ view: WKWebView, context: Context) {
        context.coordinator.openURL = openURL
        context.coordinator.onEnd = onEnd
        context.coordinator.onProgress = onProgress
        context.coordinator.update(view, html: html)
    }

    static func dismantleNSView(_ view: WKWebView, coordinator: ReaderCoordinator) { ReaderCoordinator.dismantle(view) }
}
#endif
