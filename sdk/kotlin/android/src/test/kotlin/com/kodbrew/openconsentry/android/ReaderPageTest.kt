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
        val html = readerPage(doc)
        assertTrue(html.contains("<h1>&lt;b&gt;&quot;T&amp;C&quot;&lt;/b&gt;</h1>"))
        assertTrue(html.contains("lang=\"en&quot;&gt;&lt;script&gt;\""))
        assertTrue("the body is the server's sanitized HTML, as is", html.contains("<p>text</p>"))
        assertTrue(html.contains("window.OpenConsentry.postMessage('end')"))
        assertFalse(html.contains("<script>\"") || html.contains("<b>\"T"))
    }

    @Test
    fun pageWithoutBody() {
        val html = readerPage(ConsentDocument(title = "Terms", language = "tr"))
        assertTrue(html.contains("<html lang=\"tr\">"))
        assertTrue(html.contains("<h1>Terms</h1>\n<script>"))
    }
}
