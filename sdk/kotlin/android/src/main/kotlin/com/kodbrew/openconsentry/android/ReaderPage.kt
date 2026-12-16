package com.kodbrew.openconsentry.android

import com.kodbrew.openconsentry.ConsentDocument

/** What the reader does with a navigation. */
internal enum class ReaderNavigation {
    /** The reader's own page (about:blank, or an anchor in it). */
    Allow,

    /** A web, mail or phone link: opened outside the app. */
    OpenExternally,

    /**
     * Any other scheme (data:, file:, content:, intent:, app links): blocked.
     * WebView runs `javascript:` links itself without asking
     * shouldOverrideUrlLoading, so those are stopped by the server, which
     * removes them when it sanitizes the text.
     */
    Block,
}

private val externalScheme = Regex("^(https?|mailto|tel):", RegexOption.IGNORE_CASE)

/**
 * The reader shows one generated page and never navigates. It allows only that
 * page's own load (about:blank) and its in-page anchors. Web, mail and phone
 * links open outside the app; every other scheme is blocked.
 */
internal fun readerNavigation(url: String?): ReaderNavigation = when {
    url == null -> ReaderNavigation.Block
    url == "about:blank" || url.startsWith("about:blank#") -> ReaderNavigation.Allow
    externalScheme.containsMatchIn(url) -> ReaderNavigation.OpenExternally
    else -> ReaderNavigation.Block
}

internal fun esc(t: String): String {
    val out = StringBuilder(t.length)
    for (c in t) {
        when (c) {
            '&' -> out.append("&amp;")
            '<' -> out.append("&lt;")
            '>' -> out.append("&gt;")
            '"' -> out.append("&quot;")
            else -> out.append(c)
        }
    }
    return out.toString()
}

/** Name of the JavaScript bridge the page calls when the end was reached. */
internal const val READER_BRIDGE: String = "OpenConsentry"

/**
 * The text is sanitized by the server when it is saved; the reader only adds
 * styling and a script that reports when the end has been reached.
 */
internal fun readerPage(d: ConsentDocument): String =
    """<!doctype html><html lang="${esc(d.language)}"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<style>
body{font:16px/1.6 -apple-system,system-ui,Roboto,sans-serif;color:#1d1d1f;margin:0;padding:16px 20px 40px;-webkit-text-size-adjust:100%}
h1,h2,h3{line-height:1.3}a{color:#1f4fd1}table{border-collapse:collapse}td,th{border:1px solid #ddd;padding:4px 8px}
@media (prefers-color-scheme:dark){body{background:#111;color:#eee}a{color:#8fb0ff}td,th{border-color:#444}}
</style></head><body><h1>${esc(d.title)}</h1>${d.bodyHtml ?: ""}
<script>(function(){var sent=false;function check(){if(sent)return;var e=document.scrollingElement||document.documentElement;
if(e.scrollTop+window.innerHeight>=e.scrollHeight-24){sent=true;window.$READER_BRIDGE.postMessage('end');}}
window.addEventListener('scroll',check,{passive:true});window.addEventListener('load',check);setTimeout(check,300);})();</script>
</body></html>"""
