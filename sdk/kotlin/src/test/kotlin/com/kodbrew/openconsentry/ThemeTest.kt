package com.kodbrew.openconsentry

import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class ThemeTest {
    private fun gate(extra: String) =
        json.decodeFromString(GateResult.serializer(), """{"decision":"consent_required","pending":[]$extra}""")

    @Test
    fun `the gate check carries the workspace theme and the scroll setting`() {
        val res = gate(
            ""","theme":{"light":{"accent":"#2563EB","accent_foreground":"#FFFFFF","background":"#F5F6F8","surface":"#FFFFFF",
"text":"#18203A","secondary_text":"#596178","border":"#7A8297","error":"#B4233C"},"dark":{"surface":"#10162A"},
"corner_radius":12,"font_family":"Inter"},"require_scroll_to_end":true""",
        )
        assertEquals(
            ThemeColors("#2563EB", "#FFFFFF", "#F5F6F8", "#FFFFFF", "#18203A", "#596178", "#7A8297", "#B4233C"),
            res.theme.light,
        )
        assertEquals(ThemeColors(surface = "#10162A"), res.theme.dark)
        assertEquals(12.0, res.theme.cornerRadius)
        assertEquals("Inter", res.theme.fontFamily)
        assertTrue(res.requireScrollToEnd)
    }

    @Test
    fun `camelCase colour keys are not read`() {
        val res = gate(""","theme":{"light":{"accentForeground":"#FFFFFF","secondaryText":"#596178","accent":"#2563EB"},"cornerRadius":4,"fontFamily":"Inter"}""")
        assertEquals(ThemeColors(accent = "#2563EB"), res.theme.light)
        assertNull(res.theme.cornerRadius)
        assertNull(res.theme.fontFamily)
    }

    @Test
    fun `an empty or missing theme is the empty theme, and scrolling is off`() {
        for (extra in listOf("", ""","theme":{}""", ""","theme":null""")) {
            val res = gate(extra)
            assertTrue(res.theme.isEmpty, extra)
            assertFalse(res.requireScrollToEnd)
        }
    }

    @Test
    fun `malformed values are left out and never fail the check`() {
        val res = gate(
            ""","theme":{"light":{"accent":"blue","text":"#18203a","border":7,"surface":"#FFF"},"dark":"x",
"corner_radius":"12","font_family":"${"a".repeat(101)}","unknown":{}}""",
        )
        assertEquals(ThemeColors(text = "#18203A"), res.theme.light)
        assertTrue(res.theme.dark.isEmpty)
        assertNull(res.theme.cornerRadius)
        assertNull(res.theme.fontFamily)
        assertNull(gate(""","theme":{"corner_radius":30}""").theme.cornerRadius)
        assertTrue(gate(""","theme":[1,2]""").theme.isEmpty)
    }

    @Test
    fun `getDocument carries the theme`() = runBlocking {
        val body = """{"document":"terms","title":"Terms","theme":{"light":{"accent":"#F59E0B"},"corner_radius":4.5}}"""
        StubServer { StubServer.Reply(200, body) }.use { srv ->
            val doc = ConsentClient(srv.url, "oc_ct_1").getDocument("terms")
            assertEquals("#F59E0B", doc.theme?.light?.accent)
            assertEquals(4.5, doc.theme?.cornerRadius)
        }
    }

    @Test
    fun `a theme writes back only the keys that are set`() {
        val t = ConsentTheme(light = ThemeColors(accent = "#2563EB", accentForeground = "#FFFFFF"), cornerRadius = 12.0)
        assertEquals(
            Json.parseToJsonElement("""{"light":{"accent":"#2563EB","accent_foreground":"#FFFFFF"},"corner_radius":12.0}"""),
            json.encodeToJsonElement(ConsentTheme.serializer(), t),
        )
        assertEquals(t, json.decodeFromString(ConsentTheme.serializer(), json.encodeToString(ConsentTheme.serializer(), t)))
    }

    @Test
    fun `a presentation sends scrolled_documents and scroll_required only when set`() = runBlocking {
        StubServer { StubServer.Reply(201, RECEIPT) }.use { srv ->
            val client = ConsentClient(srv.url, "oc_ct_1")
            val d = listOf(DecisionInput("terms", "v2", "abc", DecisionInput.ACCEPT))
            client.record(
                d,
                presentation = Presentation(
                    Presentation.EXPLICIT,
                    openedDocuments = listOf("terms"),
                    scrolledDocuments = listOf("terms"),
                    scrollRequired = true,
                ),
            )
            client.record(d, presentation = Presentation(Presentation.EXPLICIT, scrolledDocuments = emptyList(), scrollRequired = false))
            client.record(d, presentation = Presentation(Presentation.EXPLICIT))
            val p = srv.requests.map { Json.parseToJsonElement(it.body).jsonObject["presentation"] }
            assertEquals(
                Json.parseToJsonElement(
                    """{"method":"explicit","opened_documents":["terms"],"scrolled_documents":["terms"],"scroll_required":true}""",
                ),
                p[0],
            )
            assertEquals(
                Json.parseToJsonElement(
                    """{"method":"explicit","opened_documents":[],"scrolled_documents":[],"scroll_required":false}""",
                ),
                p[1],
            )
            assertEquals(Json.parseToJsonElement("""{"method":"explicit","opened_documents":[]}"""), p[2])
        }
    }
}
