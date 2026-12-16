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

    @Test
    fun pageEscapesTitleAndLanguage() {
        val doc = ConsentDocument(
            document = "terms",
            versionId = "v-terms",
            title = "<b>\"T&C\"</b>",
            language = "en\"><script>",
            bodyHtml = "<p>text</p>",
        )
        val html = readerPage(doc, dark = false)
        assertTrue(html.contains("<h1>&lt;b&gt;&quot;T&amp;C&quot;&lt;/b&gt;</h1>"))
        assertTrue(html.contains("lang=\"en&quot;&gt;&lt;script&gt;\""))
        assertTrue("the body is the server's sanitized HTML, as is", html.contains("<p>text</p>"))
        assertTrue(html.contains("window.OpenConsentry.postMessage('end')"))
        assertFalse(html.contains("<script>\"") || html.contains("<b>\"T"))
    }

    @Test
    fun pageWithoutBody() {
        val html = readerPage(ConsentDocument(title = "Terms", language = "tr"), dark = false)
        assertTrue(html.contains("<html lang=\"tr\">"))
        assertTrue(html.contains("<h1>Terms</h1>\n<script>"))
    }

    private val doc = ConsentDocument(title = "Terms", language = "en", bodyHtml = "<p>x</p>")

    @Test
    fun pageColorsFollowTheDarkFlag() {
        val light = readerPage(doc, dark = false)
        assertTrue(light.contains("background:#ffffff;color:#1d1d1f"))
        assertTrue(light.contains("a{color:#1f4fd1}"))
        assertTrue(light.contains("color-scheme:light"))

        val dark = readerPage(doc, dark = true)
        assertTrue(dark.contains("background:#111111;color:#eeeeee"))
        assertTrue(dark.contains("a{color:#7d9fff}"))
        assertTrue(dark.contains("color-scheme:dark"))
    }

    @Test
    fun pageNeverFollowsTheActivityThemeOrSystem() {
        for (dark in listOf(false, true)) {
            assertFalse(readerPage(doc, dark).contains("prefers-color-scheme"))
        }
    }

    @Test
    fun darkLinkColorMatchesTheAccent() {
        assertEquals("#7d9fff", DarkReader.link)
        assertEquals("#1f4fd1", LightReader.link)
        assertEquals(0xFF111111.toInt(), readerBackground(true))
        assertEquals(0xFFFFFFFF.toInt(), readerBackground(false))
    }

    @Test
    fun headerComesBeforeTheScrollingPage() {
        // The title and Close are native views above the WebView, so they need no scroll; the page itself starts with the h1.
        assertTrue(readerPage(doc, dark = true).contains("<body><h1>Terms</h1>"))
    }
}
