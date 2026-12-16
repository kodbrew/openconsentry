package com.kodbrew.openconsentry

import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

private fun doc(key: String, category: String, required: Boolean = true) =
    """{"document":"$key","document_id":"id-$key","name":"$key","kind":"x","category":"$category","required":$required,
"status":"missing","version_id":"v-$key","version":1,"language":"en","title":"T $key","sha256":"s-$key"}"""

private fun gate(pending: List<String>, optional: List<String> = emptyList()) =
    """{"decision":"consent_required","gate":"paywall","customer":"u1","mode":"test","language":"tr",
"pending":[${pending.joinToString(",")}],"optional_pending":[${optional.joinToString(",")}],"documents":[]}"""

private const val DOCUMENT = """{"document":"terms","document_id":"d1","name":"Terms","kind":"terms","category":"contract",
"required":false,"status":"","version_id":"v3","version":3,"effective_at":"2026-12-01T10:00:00Z","language":"en",
"title":"Terms of use","body_html":"<p>Hi</p>","sha256":"abc","public_url":"https://consent.example.com/doc/d_abc",
"versions":[{"version":3,"effective_at":"2026-12-01T10:00:00Z","languages":["en","tr"]},
{"version":2,"effective_at":"2026-06-01T10:00:00Z","languages":["en"]}]}"""

class ClickwrapTest {
    private fun body(r: StubServer.Req): JsonObject = Json.parseToJsonElement(r.body).jsonObject

    @Test
    fun `getDocument reads the client route with version and language`() = runBlocking {
        StubServer { StubServer.Reply(200, DOCUMENT) }.use { srv ->
            val client = ConsentClient(srv.url, "oc_ct_1")
            val d = client.getDocument("terms")
            assertEquals(ConsentDocument.CONTRACT, d.category)
            assertEquals("https://consent.example.com/doc/d_abc", d.publicUrl)
            assertEquals("<p>Hi</p>", d.bodyHtml)
            assertEquals(listOf(3, 2), d.versions!!.map { it.version })
            assertEquals(listOf("en", "tr"), d.versions!![0].languages)
            assertEquals("2026-06-01T10:00:00Z", d.versions!![1].effectiveAt)

            client.getDocument("terms & co", version = 2, language = "tr")
            client.getDocument("terms", language = "en")
            assertEquals(
                listOf(
                    "GET /v1/client/documents/terms",
                    "GET /v1/client/documents/terms%20%26%20co?version=2&language=tr",
                    "GET /v1/client/documents/terms?language=en",
                ),
                srv.requests.map { "${it.method} ${it.path}" },
            )
            assertEquals("Bearer oc_ct_1", srv.requests[0].header("Authorization"))
        }
    }

    @Test
    fun `documentUrl is the public url or null`() = runBlocking {
        StubServer { r ->
            if (r.path.endsWith("/terms")) StubServer.Reply(200, DOCUMENT) else StubServer.Reply(200, """{"document":"p","public_url":null}""")
        }.use { srv ->
            val client = ConsentClient(srv.url, "oc_ct_1")
            assertEquals("https://consent.example.com/doc/d_abc", client.documentUrl("terms"))
            assertNull(client.documentUrl("p"))
        }
    }

    @Test
    fun `a document without a category counts as consent`() {
        val d = json.decodeFromString(ConsentDocument.serializer(), """{"document":"old"}""")
        assertEquals(ConsentDocument.CONSENT, d.category)
        assertNull(d.publicUrl)
        assertNull(d.versions)
    }

    @Test
    fun `recordClickwrap accepts the pending contracts and notices with the presentation`() = runBlocking {
        StubServer { StubServer.Reply(201, RECEIPT) }.use { srv ->
            val client = ConsentClient(srv.url, "oc_ct_1")
            val res = json.decodeFromString(
                GateResult.serializer(),
                gate(listOf(doc("terms", "contract"), doc("privacy", "notice")), optional = listOf(doc("news", "consent", false))),
            )
            client.clickwrap.markLinksShown(listOf("terms", "privacy"))
            client.clickwrap.markOpened("terms")
            client.clickwrap.markOpened("elsewhere")
            client.recordClickwrap(res, actionLabel = "Satın al", surface = "paywall")

            val req = srv.requests.single()
            assertEquals("POST /v1/client/consents", "${req.method} ${req.path}")
            val b = body(req)
            assertEquals("paywall", b["gate"]!!.jsonPrimitive.content)
            assertEquals("tr", b["language"]!!.jsonPrimitive.content)
            val decisions = b["decisions"]!!.jsonArray.map { it.jsonObject }
            assertEquals(listOf("terms", "privacy"), decisions.map { it["document"]!!.jsonPrimitive.content })
            assertTrue(decisions.all { it["action"]!!.jsonPrimitive.content == "accept" })
            assertEquals("v-terms", decisions[0]["version_id"]!!.jsonPrimitive.content)
            assertEquals(
                Json.parseToJsonElement(
                    """{"method":"clickwrap","action_label":"Satın al","surface":"paywall","links_shown":true,"opened_documents":["terms"]}""",
                ),
                b["presentation"],
            )
        }
    }

    @Test
    fun `links_shown is false unless every document was shown, and is always sent`() = runBlocking {
        StubServer { StubServer.Reply(201, RECEIPT) }.use { srv ->
            val client = ConsentClient(srv.url, "oc_ct_1")
            val res = json.decodeFromString(GateResult.serializer(), gate(listOf(doc("terms", "contract"), doc("privacy", "notice"))))
            client.recordClickwrap(res, "Buy", "paywall")
            client.clickwrap.markLinksShown(listOf("terms"))
            client.recordClickwrap(res, "Buy", "paywall")
            for (r in srv.requests) {
                val p = body(r)["presentation"]!!.jsonObject
                assertEquals("false", p["links_shown"]!!.jsonPrimitive.content)
                assertEquals(0, p["opened_documents"]!!.jsonArray.size)
            }
        }
    }

    @Test
    fun `recordClickwrap refuses a gate with pending consent documents and sends nothing`() {
        StubServer { StubServer.Reply(201, RECEIPT) }.use { srv ->
            val client = ConsentClient(srv.url, "oc_ct_1")
            val res = json.decodeFromString(
                GateResult.serializer(),
                gate(listOf(doc("terms", "contract"), doc("kvkk", "consent"), doc("legacy", ""))),
            )
            val e = assertThrows(ConsentRequiresExplicitException::class.java) {
                runBlocking { client.recordClickwrap(res, "Buy", "paywall") }
            }
            assertEquals(listOf("kvkk", "legacy"), e.documents)
            assertTrue(srv.requests.isEmpty())
        }
    }

    @Test
    fun `with nothing to accept recordClickwrap sends nothing`() = runBlocking {
        StubServer { StubServer.Reply(201, RECEIPT) }.use { srv ->
            val client = ConsentClient(srv.url, "oc_ct_1")
            val res = json.decodeFromString(GateResult.serializer(), GATE_ALLOW)
            assertTrue(client.recordClickwrap(res, "Buy", "paywall").events.isEmpty())
            assertTrue(srv.requests.isEmpty())
        }
    }

    @Test
    fun `plain record sends no presentation, and each client has its own session`() = runBlocking {
        StubServer { StubServer.Reply(201, RECEIPT) }.use { srv ->
            val a = ConsentClient(srv.url, "oc_ct_1")
            val b = ConsentClient(srv.url, "oc_ct_2")
            a.record(listOf(DecisionInput("terms", "v2", "abc", DecisionInput.ACCEPT)))
            assertFalse("presentation" in body(srv.requests.single()))
            a.clickwrap.markOpened("terms")
            assertEquals(setOf("terms"), a.clickwrap.openedDocuments)
            assertTrue(b.clickwrap.openedDocuments.isEmpty())
            a.clickwrap.reset()
            assertTrue(a.clickwrap.openedDocuments.isEmpty())
        }
    }

    @Test
    fun `session links need every key and at least one`() {
        val s = ClickwrapSession()
        assertFalse(s.linksShown(emptyList()))
        s.markLinksShown(listOf("a", "b"))
        assertTrue(s.linksShown(listOf("a")))
        assertTrue(s.linksShown(listOf("a", "b")))
        assertFalse(s.linksShown(listOf("a", "c")))
    }

    @Test
    fun `the server SDK sends a presentation with record`() = runBlocking {
        StubServer { StubServer.Reply(201, RECEIPT) }.use { srv ->
            val oc = OpenConsentry(srv.url, "oc_test_x")
            oc.record(
                RecordInput(
                    customer = "u1",
                    decisions = listOf(DecisionInput("terms", "v2", "abc", DecisionInput.ACCEPT)),
                    presentation = Presentation(Presentation.CLICKWRAP, actionLabel = "Buy", surface = "web_checkout"),
                ),
            )
            assertEquals(
                Json.parseToJsonElement(
                    """{"method":"clickwrap","action_label":"Buy","surface":"web_checkout","links_shown":false,"opened_documents":[]}""",
                ),
                body(srv.requests.single())["presentation"],
            )
        }
    }
}
