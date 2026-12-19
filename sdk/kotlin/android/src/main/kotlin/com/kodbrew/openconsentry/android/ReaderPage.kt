package com.kodbrew.openconsentry.android

import com.kodbrew.openconsentry.ConsentDocument
import java.util.UUID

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

/** What the page looks like: the theme's colours as CSS variables, the font and the layout. */
internal class PageStyle(
    val dark: Boolean,
    val text: String,
    val surface: String,
    val accentText: String,
    val divider: String,
    val subtleFill: String,
    /** A CSS family name of the theme's font, or null for the system font. */
    val font: String? = null,
    /** An @font-face rule that embeds [font], or null. */
    val fontFace: String? = null,
    /** From 600 dp: the dialog's wider padding. */
    val wide: Boolean = false,
    /** A screen reader is on: reaching the last element counts as the end. */
    val screenReader: Boolean = false,
)

internal fun pageStyle(colors: ResolvedColors, dark: Boolean, font: WebFont?, wide: Boolean, screenReader: Boolean) = PageStyle(
    dark = dark,
    text = Rgb.hex(colors.tokens.text),
    surface = Rgb.hex(colors.tokens.surface),
    accentText = Rgb.hex(colors.derived.accentText),
    divider = Rgb.hex(colors.derived.divider),
    subtleFill = Rgb.hex(colors.derived.subtleFill),
    font = font?.family,
    fontFace = font?.fontFace,
    wide = wide,
    screenReader = screenReader,
)

private const val SYSTEM_FONT = "system-ui,Roboto,sans-serif"

/**
 * The text is sanitized by the server when it is saved; the reader only adds
 * styling and a script that reports the reading progress and the end. The
 * colours are the resolved theme's, as CSS variables; the page has no
 * `prefers-color-scheme` rule, so neither the Activity theme nor the system
 * can change them. The title is in the reader's header, not in the page.
 *
 * The end is reached when the page is scrolled to within 24 px of its bottom
 * (or fits without scrolling); with a screen reader on, also as soon as the
 * last element comes into view, which is where its last swipe takes it.
 *
 * A Content-Security-Policy allows only the page's own styles, an embedded
 * font or image (data:) and the reader's script, by its [nonce]: no other
 * script, not even an inline handler in the text, and no network. A form
 * in the text cannot submit anywhere, and a <base> tag cannot move its links
 * (form-action and base-uri, which default-src does not cover).
 */
internal fun readerPage(d: ConsentDocument, style: PageStyle, nonce: String = newNonce()): String {
    val scheme = if (style.dark) "dark" else "light"
    val font = style.font?.let { "\"${cssString(it)}\",$SYSTEM_FONT" } ?: SYSTEM_FONT
    val pad = if (style.wide) "28px 40px" else "20px 20px 32px"
    return """<!doctype html><html lang="${esc(d.language)}"><head><meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; font-src data:; img-src data:; script-src 'nonce-$nonce'; form-action 'none'; base-uri 'none'">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="$scheme">
<style>${style.fontFace ?: ""}
:root{color-scheme:$scheme;--oc-text:${style.text};--oc-surface:${style.surface};--oc-accent-text:${style.accentText};--oc-divider:${style.divider};--oc-subtle:${style.subtleFill};--oc-font:$font}
html,body{background:var(--oc-surface)}
body{font:16px/26px var(--oc-font);color:var(--oc-text);margin:0;padding:$pad;-webkit-text-size-adjust:100%;overflow-wrap:break-word}
main{max-width:68ch}
h1,h2,h3,h4{font-weight:600;margin:24px 0 6px}h1{font-size:21px;line-height:28px}h2{font-size:19px;line-height:26px}h3,h4{font-size:17px;line-height:24px}
main>:first-child{margin-top:0}p{margin:0 0 12px}ul,ol{margin:0 0 12px;padding-left:22px}li{margin-bottom:4px}
a{color:var(--oc-accent-text);text-decoration:underline;text-underline-offset:2px}
table{border-collapse:collapse;width:100%;font-size:15px;line-height:22px;margin:4px 0 12px}
th,td{border:1px solid var(--oc-divider);padding:6px 10px;text-align:left;vertical-align:top}th{background:var(--oc-subtle);font-weight:600}
</style></head><body><main id="oc-text">${d.bodyHtml ?: ""}</main>
<script nonce="$nonce">(function(){var B=window.$READER_BRIDGE,sent=false,last=-1;
function end(){if(sent)return;sent=true;B.postMessage('end');}
function check(){var e=document.scrollingElement||document.documentElement,h=window.innerHeight,max=e.scrollHeight-h;
var p=max<=24?1:Math.min(1,Math.max(0,e.scrollTop/max));p=Math.round(p*100)/100;if(p!==last){last=p;B.postMessage('p:'+p);}
if(e.scrollTop+h>=e.scrollHeight-24)end();}
window.addEventListener('scroll',check,{passive:true});window.addEventListener('resize',check);window.addEventListener('load',check);setTimeout(check,300);
if(${style.screenReader}&&'IntersectionObserver' in window){var n=document.getElementById('oc-text');while(n&&n.lastElementChild)n=n.lastElementChild;
if(n&&n.id!=='oc-text')new IntersectionObserver(function(es){es.forEach(function(x){if(x.isIntersecting)end();});}).observe(n);}
})();</script>
</body></html>"""
}

/** A fresh value for the page's script-src nonce. */
private fun newNonce(): String = UUID.randomUUID().toString().replace("-", "")
