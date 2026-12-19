package com.kodbrew.openconsentry.android

import com.kodbrew.openconsentry.ConsentDocument
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class ReaderPageTest {
    @Test
    fun navigation() {
        assertEquals(ReaderNavigation.Allow, readerNavigation("about:blank"))
        assertEquals(ReaderNavigation.Allow, readerNavigation("about:blank#section-2"))
        assertEquals(ReaderNavigation.OpenExternally, readerNavigation("https://example.com"))
        assertEquals(ReaderNavigation.OpenExternally, readerNavigation("HTTP://example.com"))
        assertEquals(ReaderNavigation.OpenExternally, readerNavigation("mailto:dpo@example.com"))
        assertEquals(ReaderNavigation.OpenExternally, readerNavigation("tel:+905550000000"))
        assertEquals(ReaderNavigation.Block, readerNavigation("javascript:alert(1)"))
        assertEquals(ReaderNavigation.Block, readerNavigation("data:text/html,hi"))
        assertEquals(ReaderNavigation.Block, readerNavigation("file:///etc/passwd"))
        assertEquals(ReaderNavigation.Block, readerNavigation("content://com.example/x"))
        assertEquals(ReaderNavigation.Block, readerNavigation("intent://scan/#Intent;scheme=zxing;end"))
        assertEquals(ReaderNavigation.Block, readerNavigation("myapp://open"))
        assertEquals(ReaderNavigation.Block, readerNavigation("about:srcdoc"))
        assertEquals(ReaderNavigation.Block, readerNavigation(" https://example.com"))
        assertEquals(ReaderNavigation.Block, readerNavigation(null))
    }

    @Test
    fun escaping() {
        assertEquals("&lt;b&gt;&quot;T&amp;C&quot;&lt;/b&gt; it's", esc("<b>\"T&C\"</b> it's"))
    }

    private fun style(dark: Boolean = false, screenReader: Boolean = false, font: WebFont? = null) =
        pageStyle(resolveColors(dark, emptyList()), dark, font, wide = false, screenReader = screenReader)

    @Test
    fun pageEscapesTheLanguageAndKeepsTheBody() {
        val doc = ConsentDocument(
            document = "terms",
            versionId = "v-terms",
            title = "<b>\"T&C\"</b>",
            language = "en\"><script>",
            bodyHtml = "<p>text</p>",
        )
        val html = readerPage(doc, style())
        assertTrue(html.contains("lang=\"en&quot;&gt;&lt;script&gt;\""))
        assertTrue("the body is the server's sanitized HTML, as is", html.contains("<main id=\"oc-text\"><p>text</p></main>"))
        assertFalse("the title is in the native header, not in the page", html.contains("T&amp;C") || html.contains("<b>\"T"))
        assertTrue(html.contains("B.postMessage('end')"))
        assertTrue(html.contains("B.postMessage('p:'+p)"))
    }

    @Test
    fun pageWithoutBody() {
        val html = readerPage(ConsentDocument(title = "Terms", language = "tr"), style())
        assertTrue(html.contains("<html lang=\"tr\">"))
        assertTrue(html.contains("<main id=\"oc-text\"></main>"))
    }

    private val doc = ConsentDocument(title = "Terms", language = "en", bodyHtml = "<p>x</p>")

    @Test
    fun pageColorsAreTheResolvedTheme() {
        val light = readerPage(doc, style())
        assertTrue(light.contains("--oc-text:#18203A;--oc-surface:#FFFFFF;--oc-accent-text:#0E7A6D;--oc-divider:#CACDD5;--oc-subtle:#F3F4F5"))
        assertTrue(light.contains("color-scheme:light"))

        val dark = readerPage(doc, style(dark = true))
        assertTrue(dark.contains("--oc-text:#E8EBF3;--oc-surface:#151A2E;--oc-accent-text:#3FB9A7;--oc-divider:#353C54;--oc-subtle:#202438"))
        assertTrue(dark.contains("color-scheme:dark"))

        // A bright accent: links use the darker accentText, not the accent itself.
        val amber = pageStyle(resolveColors(false, listOf(TokenInput(accent = 0xF59E0B))), false, null, false, false)
        assertEquals("#875F23", amber.accentText)
    }

    @Test
    fun pageNeverFollowsTheActivityThemeOrSystem() {
        for (dark in listOf(false, true)) {
            assertFalse(readerPage(doc, style(dark)).contains("prefers-color-scheme"))
        }
    }

    @Test
    fun theFontNameIsQuotedAndFallsBackToTheSystemFont() {
        assertTrue(readerPage(doc, style()).contains("--oc-font:system-ui,Roboto,sans-serif}"))
        val html = readerPage(doc, style(font = WebFont("IBM Plex \"Sans\"</style>", "@font-face{x}")))
        assertTrue(html.contains("--oc-font:\"IBM Plex \\\"Sans\\\"\\3C /style>\",system-ui,Roboto,sans-serif}"))
        assertTrue(html.contains("<style>@font-face{x}"))
        assertFalse(html.contains("</style>\""))
    }

    @Test
    fun theLastElementCountsAsTheEndOnlyWithAScreenReader() {
        assertTrue(readerPage(doc, style(screenReader = true)).contains("if(true&&'IntersectionObserver' in window)"))
        assertTrue(readerPage(doc, style(screenReader = false)).contains("if(false&&'IntersectionObserver' in window)"))
    }

    @Test
    fun aContentSecurityPolicyAllowsOnlyTheReadersOwnScript() {
        val html = readerPage(doc, style(), nonce = "n0nce")
        assertTrue(
            html.contains(
                "<meta http-equiv=\"Content-Security-Policy\" content=\"default-src 'none'; style-src 'unsafe-inline'; " +
                    "font-src data:; img-src data:; script-src 'nonce-n0nce'; form-action 'none'; base-uri 'none'\">",
            ),
        )
        assertTrue(html.contains("<script nonce=\"n0nce\">"))
        assertFalse("each page has its own nonce", readerPage(doc, style()).contains("n0nce"))
    }
}
