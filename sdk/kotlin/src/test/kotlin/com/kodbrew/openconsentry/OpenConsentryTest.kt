package com.kodbrew.openconsentry

import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNotNull
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import java.io.IOException
import java.net.ServerSocket
import java.util.concurrent.atomic.AtomicInteger

const val DOC = """{"document":"terms","document_id":"d1","name":"Terms","kind":"terms","required":true,
"status":"outdated","version_id":"v2","version":2,"effective_at":"2026-01-01T00:00:00Z","published_at":"2026-01-02T00:00:00Z",
"backdated":false,"language":"en","languages":["en","tr"],"title":"Terms of use","body_html":"<p>Hi</p>","sha256":"abc","accepted_version":1}"""

const val GATE_REQUIRED = """{"decision":"consent_required","gate":"signup","customer":"u1","mode":"test","language":"en",
"pending":[$DOC],"optional_pending":[],"documents":[$DOC],"checked_at":"2026-12-01T10:00:00Z","new_field":1}"""

const val GATE_ALLOW = """{"decision":"allow","pending":[],"optional_pending":[],"documents":[]}"""

const val RECEIPT = """{"events":[{"id":"e1","seq":7,"mode":"test","customer":"u1","document":"terms","document_name":"Terms",
"version_id":"v2","version":2,"language":"en","sha256":"abc","action":"accepted","gate":"signup","gate_name":"Signup",
"source":"api","ip":"203.0.113.9","user_agent":"ua","metadata":{"screen":"signup"},"occurred_at":"2026-12-01T10:00:00Z",
"recorded_at":"2026-12-01T10:00:00Z","prev_hash":"p","hash":"h","canonical":"{}"}],"replayed":false,"gate":$GATE_ALLOW}"""

class OpenConsentryTest {
    private fun body(r: StubServer.Req): JsonObject = Json.parseToJsonElement(r.body).jsonObject

    @Test
    fun `checkGate sends the key and body and decodes the answer`() = runBlocking {
        StubServer { StubServer.Reply(200, GATE_REQUIRED) }.use { srv ->
            val oc = OpenConsentry(srv.url + "/", "oc_test_x")
            val res = oc.checkGate("sign up/ü", "user 1", "tr")
            val req = srv.requests.single()
            assertEquals("POST", req.method)
            assertEquals("/v1/gates/sign%20up%2F%C3%BC/check", req.path)
            assertEquals("Bearer oc_test_x", req.header("Authorization"))
            assertEquals("application/json", req.header("Content-Type"))
            assertEquals("application/json", req.header("Accept"))
            assertEquals(buildJsonObject { put("customer", "user 1"); put("language", "tr") }, body(req))

            assertFalse(isAllowed(res))
            assertEquals(GateResult.CONSENT_REQUIRED, res.decision)
            assertEquals("2026-12-01T10:00:00Z", res.checkedAt)
            val d = res.pending.single()
            assertEquals(
                ConsentDocument(
                    document = "terms", documentId = "d1", name = "Terms", kind = "terms", required = true,
                    status = ConsentDocument.OUTDATED, versionId = "v2", version = 2,
                    effectiveAt = "2026-01-01T00:00:00Z", publishedAt = "2026-01-02T00:00:00Z", backdated = false,
                    language = "en", languages = listOf("en", "tr"), title = "Terms of use", bodyHtml = "<p>Hi</p>",
                    sha256 = "abc", acceptedVersion = 1,
                ),
                d,
            )
            assertEquals(DecisionInput("terms", "v2", "abc", "accept"), accepting(d))
            assertEquals(DecisionInput("terms", "v2", "abc", "decline"), declining(d))
        }
    }

    @Test
    fun `checkGate leaves out a missing language`() = runBlocking {
        StubServer { StubServer.Reply(200, GATE_ALLOW) }.use { srv ->
            val res = OpenConsentry(srv.url, "oc_test_x").checkGate("signup", "u1")
            assertTrue(isAllowed(res))
            assertEquals("""{"customer":"u1"}""", srv.requests.single().body)
        }
    }

    @Test
    fun `record sends snake_case fields, generates an idempotency key and decodes the receipt`() = runBlocking {
        StubServer { StubServer.Reply(201, RECEIPT) }.use { srv ->
            val oc = OpenConsentry(srv.url, "oc_test_x")
            val meta = buildJsonObject { put("screen", "signup") }
            val rec = oc.record(
                RecordInput(
                    customer = "u1",
                    decisions = listOf(DecisionInput("terms", "v2", "abc", DecisionInput.ACCEPT)),
                    gate = "signup",
                    userAgent = "ua",
                    metadata = meta,
                ),
            )
            val req = srv.requests.single()
            assertEquals("/v1/consents", req.path)
            val b = body(req)
            assertEquals(setOf("customer", "decisions", "gate", "idempotency_key", "user_agent", "metadata"), b.keys)
            assertEquals(36, b["idempotency_key"]!!.jsonPrimitive.content.length)
            assertEquals("v2", b["decisions"]!!.jsonArray[0].jsonObject["version_id"]!!.jsonPrimitive.content)
            assertEquals(meta, b["metadata"])

            val e = rec.events.single()
            assertEquals(7L, e.seq)
            assertEquals("Signup", e.gateName)
            assertEquals("203.0.113.9", e.ip)
            assertEquals(meta, e.metadata)
            assertTrue(isAllowed(rec.gate))
            assertFalse(rec.replayed)
        }
    }

    @Test
    fun `record keeps a given idempotency key and withdraw sends its fields`() = runBlocking {
        StubServer { StubServer.Reply(200, """{"events":[],"replayed":true}""") }.use { srv ->
            val oc = OpenConsentry(srv.url, "oc_test_x")
            val rec = oc.record(RecordInput("u1", emptyList(), idempotencyKey = "k1"))
            assertTrue(rec.replayed)
            assertNull(rec.gate)
            assertEquals("k1", body(srv.requests[0])["idempotency_key"]!!.jsonPrimitive.content)

            oc.withdraw(WithdrawInput("u1", "terms", ip = "203.0.113.9"))
            val w = srv.requests[1]
            assertEquals("/v1/consents/withdraw", w.path)
            assertEquals(setOf("customer", "document", "idempotency_key", "ip"), body(w).keys)
        }
    }

    @Test
    fun `customer calls use the right methods and paths`() = runBlocking {
        StubServer { r ->
            when {
                r.method == "DELETE" -> StubServer.Reply(204)
                r.path.endsWith("/events") -> StubServer.Reply(200, """{"events":[{"id":"e1","seq":1}]}""")
                r.path.endsWith("/export") -> StubServer.Reply(200, """{"customer":{"id":"a/b"},"verification":{"ok":true}}""")
                r.method == "PUT" -> StubServer.Reply(200, """{"id":"c1","external_id":"a/b","display_name":"Ada","email":"","erased_at":null}""")
                else -> StubServer.Reply(
                    200,
                    """{"customer":{"id":"c1","mode":"test","external_id":"a/b"},"documents":[{"document_id":"d1",
                    "document_key":"terms","document_name":"Terms","action":"","version_id":null,"version_number":null,
                    "current_version":3,"is_current":false,"decided_at":null}]}""",
                )
            }
        }.use { srv ->
            val oc = OpenConsentry(srv.url, "oc_test_x")
            val st = oc.customer("a/b")
            assertEquals("a/b", st.customer.externalId)
            val ds = st.documents.single()
            assertEquals("terms", ds.documentKey)
            assertNull(ds.versionNumber)
            assertEquals(3, ds.currentVersion)
            assertFalse(ds.isCurrent)

            val c = oc.updateCustomer("a/b", displayName = "Ada")
            assertEquals("Ada", c.displayName)
            assertNull(c.erasedAt)
            assertEquals(1, oc.customerEvents("a/b").size)
            assertEquals(true, oc.exportCustomer("a/b").jsonObject["verification"]!!.jsonObject["ok"]!!.jsonPrimitive.content.toBoolean())
            oc.eraseCustomer("a/b")

            val calls = srv.requests.map { "${it.method} ${it.path}" }
            assertEquals(
                listOf(
                    "GET /v1/customers/a%2Fb",
                    "PUT /v1/customers/a%2Fb",
                    "GET /v1/customers/a%2Fb/events",
                    "GET /v1/customers/a%2Fb/export",
                    "DELETE /v1/customers/a%2Fb",
                ),
                calls,
            )
            assertEquals("""{"display_name":"Ada"}""", srv.requests[1].body)
            assertNull(srv.requests[0].header("Content-Type"))
            assertEquals("", srv.requests[0].body)
        }
    }

    @Test
    fun `documents, tokens and imports`() = runBlocking {
        StubServer { r ->
            when {
                r.path.startsWith("/v1/documents?") -> StubServer.Reply(200, """{"documents":[$DOC]}""")
                r.path.startsWith("/v1/documents/") -> StubServer.Reply(200, DOC)
                r.path == "/v1/client-tokens" -> StubServer.Reply(201, """{"token":"oc_ct_1","expires_at":"2026-12-01T10:15:00Z","customer":"u1","mode":"test"}""")
                else -> StubServer.Reply(201, """{"imported":1,"existing":0,"events":[{"id":"48213","status":"imported","event_id":"e1","seq":812}]}""")
            }
        }.use { srv ->
            val oc = OpenConsentry(srv.url, "oc_test_x")
            assertEquals("terms", oc.documents("en-GB").single().document)
            assertEquals("<p>Hi</p>", oc.document("terms").bodyHtml)
            assertEquals(2, oc.documentVersion("terms", 2, "tr").version)
            val tok = oc.createClientToken("u1")
            assertEquals("oc_ct_1", tok.token)
            assertEquals("2026-12-01T10:15:00Z", tok.expiresAt)
            val imp = oc.importEvents(
                "legacy-crm",
                listOf(ImportEvent("48213", "u1", "terms", 1, "accepted", "2024-03-01T09:30:00Z", language = "tr")),
            )
            assertEquals(1, imp.imported)
            assertEquals(812L, imp.events.single().seq)
            assertEquals("e1", imp.events.single().eventId)

            assertEquals("/v1/documents?language=en-GB", srv.requests[0].path)
            assertEquals("/v1/documents/terms", srv.requests[1].path)
            assertEquals("/v1/documents/terms/versions/2?language=tr", srv.requests[2].path)
            assertEquals("""{"customer":"u1"}""", srv.requests[3].body)
            val ib = body(srv.requests[4])
            assertEquals("legacy-crm", ib["system"]!!.jsonPrimitive.content)
            val ev = ib["events"]!!.jsonArray[0].jsonObject
            assertEquals(setOf("id", "customer", "document", "version", "action", "occurred_at", "language"), ev.keys)
            assertEquals(1, ev["version"]!!.jsonPrimitive.int)
        }
    }

    @Test
    fun `retries once after 503 and reuses the idempotency key`() = runBlocking {
        val calls = AtomicInteger()
        StubServer { r ->
            if (calls.incrementAndGet() % 2 == 1) {
                StubServer.Reply(503, "<html>busy</html>", contentType = "text/html")
            } else {
                StubServer.Reply(200, if (r.path.endsWith("/check")) GATE_ALLOW else """{"events":[],"replayed":false}""")
            }
        }.use { srv ->
            val oc = OpenConsentry(srv.url, "oc_test_x")
            assertTrue(isAllowed(oc.checkGate("signup", "u1")))
            assertEquals(2, srv.requests.size)
            oc.record(RecordInput("u1", emptyList()))
            assertEquals(4, srv.requests.size)
            val k1 = body(srv.requests[2])["idempotency_key"]
            val k2 = body(srv.requests[3])["idempotency_key"]
            assertNotNull(k1)
            assertEquals(k1, k2)
        }
    }

    @Test
    fun `502 is retried only once`() {
        StubServer { StubServer.Reply(502, """{"error":{"code":"bad_gateway","message":"upstream"}}""") }.use { srv ->
            val oc = OpenConsentry(srv.url, "oc_test_x")
            val e = assertThrows(ConsentException::class.java) { runBlocking { oc.checkGate("signup", "u1") } }
            assertEquals(502, e.status)
            assertEquals("bad_gateway", e.code)
            assertEquals(2, srv.requests.size)
        }
    }

    @Test
    fun `4xx is not retried and maps the error body`() {
        StubServer {
            StubServer.Reply(409, """{"error":{"code":"version_mismatch","message":"the shown version is no longer in effect","details":{"document":"terms"}}}""")
        }.use { srv ->
            val oc = OpenConsentry(srv.url, "oc_test_x")
            val e = assertThrows(ConsentException::class.java) {
                runBlocking { oc.record(RecordInput("u1", emptyList())) }
            }
            assertEquals(409, e.status)
            assertEquals("version_mismatch", e.code)
            assertEquals("the shown version is no longer in effect", e.message)
            assertEquals("terms", e.details!!["document"]!!.jsonPrimitive.content)
            assertEquals(1, srv.requests.size)
        }
    }

    @Test
    fun `400 and 500 are not retried and a bodyless error is http_error`() {
        StubServer { r ->
            if (r.path.endsWith("/check")) StubServer.Reply(400, """{"error":{"code":"invalid_request","message":"bad"}}""")
            else StubServer.Reply(500, "<html>oops</html>", contentType = "text/html")
        }.use { srv ->
            val oc = OpenConsentry(srv.url, "oc_test_x")
            val e400 = assertThrows(ConsentException::class.java) { runBlocking { oc.checkGate("signup", "u1") } }
            assertEquals("invalid_request", e400.code)
            assertNull(e400.details)
            val e500 = assertThrows(ConsentException::class.java) { runBlocking { oc.customer("u1") } }
            assertEquals(500, e500.status)
            assertEquals("http_error", e500.code)
            assertTrue(e500.message!!.isNotEmpty())
            assertEquals(2, srv.requests.size)
        }
    }

    @Test
    fun `two timeouts fail closed without a third attempt`() {
        StubServer { StubServer.Reply(200, GATE_ALLOW, delayMillis = 2_000) }.use { srv ->
            val oc = OpenConsentry(srv.url, "oc_test_x", timeoutMillis = 200)
            val started = System.nanoTime()
            val err = runCatching { runBlocking { oc.checkGate("signup", "u1") } }.exceptionOrNull()
            val tookMs = (System.nanoTime() - started) / 1_000_000
            assertTrue(err is ConsentException, "got $err")
            assertEquals(0, (err as ConsentException).status)
            assertEquals(ConsentException.TIMEOUT, err.code)
            assertFalse(isAllowed(null))
            assertEquals(2, srv.requests.size)
            assertTrue(tookMs < 1_500, "took $tookMs ms")
        }
    }

    @Test
    fun `a refused connection is a network error after one retry`() {
        val port = ServerSocket(0).use { it.localPort }
        val oc = OpenConsentry("http://127.0.0.1:$port", "oc_test_x", timeoutMillis = 500)
        val res = runCatching { runBlocking { oc.checkGate("signup", "u1") } }
        val err = res.exceptionOrNull() as ConsentException
        assertEquals(0, err.status)
        assertEquals(ConsentException.NETWORK, err.code)
        assertTrue(err.cause is IOException)
        assertFalse(isAllowed(res.getOrNull()))
    }

    @Test
    fun `a 2xx body that does not decode is bad_response, without a retry`() {
        StubServer { StubServer.Reply(200, "<html>captive portal</html>", contentType = "text/html") }.use { srv ->
            val oc = OpenConsentry(srv.url, "oc_test_x")
            val e = assertThrows(ConsentException::class.java) { runBlocking { oc.checkGate("signup", "u1") } }
            assertEquals(0, e.status)
            assertEquals(ConsentException.BAD_RESPONSE, e.code)
            assertEquals(1, srv.requests.size)
        }
    }

    @Test
    fun `a body over 16 MiB is bad_response, without a retry`() {
        val big = "{\"pad\":\"" + "x".repeat(16 shl 20) + "\"}"
        StubServer { StubServer.Reply(200, big) }.use { srv ->
            val oc = OpenConsentry(srv.url, "oc_test_x", timeoutMillis = 4_000)
            val e = assertThrows(ConsentException::class.java) { runBlocking { oc.checkGate("signup", "u1") } }
            assertEquals(0, e.status)
            assertEquals(ConsentException.BAD_RESPONSE, e.code)
            assertEquals(1, srv.requests.size)
        }
    }

    @Test
    fun `the server's consent_requires_explicit is the typed exception`() {
        StubServer {
            StubServer.Reply(
                422,
                """{"error":{"code":"consent_requires_explicit","message":"marketing needs its own decision","details":{"documents":["marketing"]}}}""",
            )
        }.use { srv ->
            val oc = OpenConsentry(srv.url, "oc_test_x")
            val e = assertThrows(ConsentRequiresExplicitException::class.java) { runBlocking { oc.record(RecordInput("u1", emptyList())) } }
            assertEquals(422, e.status)
            assertEquals(ConsentException.CONSENT_REQUIRES_EXPLICIT, e.code)
            assertEquals(listOf("marketing"), e.documents)
            assertEquals("marketing needs its own decision", e.message)
            assertEquals(1, srv.requests.size)
        }
    }

    @Test
    fun `requests carry the SDK's User-Agent with the published version`() = runBlocking {
        StubServer { StubServer.Reply(200, GATE_ALLOW) }.use { srv ->
            OpenConsentry(srv.url, "oc_test_x").checkGate("signup", "u1")
            ConsentClient(srv.url, "oc_ct_1").checkGate("signup")
            val expected = "openconsentry-kotlin/" + System.getProperty("openconsentry.version")
            assertEquals(listOf(expected, expected), srv.requests.map { it.header("User-Agent") })
        }
    }

    @Test
    fun `an empty key is refused`() {
        assertThrows(IllegalArgumentException::class.java) { OpenConsentry("http://127.0.0.1", "") }
    }

    @Test
    fun `plain http is refused except for loopback or with the opt-in`() {
        val err = assertThrows(IllegalArgumentException::class.java) {
            OpenConsentry("http://consent.example.com", "oc_test_x")
        }
        assertTrue(err.message!!.contains("https"), err.message)
        assertThrows(IllegalArgumentException::class.java) {
            ConsentClient("http://consent.example.com", "oc_ct_1")
        }
        assertThrows(IllegalArgumentException::class.java) {
            ConsentClient("http://consent.example.com") { "oc_ct_1" }
        }
        assertThrows(IllegalArgumentException::class.java) { OpenConsentry("ftp://consent.example.com", "oc_test_x") }
        assertThrows(IllegalArgumentException::class.java) { OpenConsentry("consent.example.com", "oc_test_x") }

        OpenConsentry("https://consent.example.com", "oc_test_x")
        OpenConsentry("http://localhost:8080", "oc_test_x")
        OpenConsentry("http://127.0.0.1:8080/", "oc_test_x")
        OpenConsentry("http://[::1]:8080", "oc_test_x")
        OpenConsentry("http://consent.internal", "oc_test_x", allowInsecureHttp = true)
        ConsentClient("http://consent.internal", "oc_ct_1", allowInsecureHttp = true)
        ConsentClient("http://consent.internal", allowInsecureHttp = true) { "oc_ct_1" }
        ConsentClient.withTokenSupplier("http://consent.internal", { "oc_ct_1" }, allowInsecureHttp = true)
    }

    @Test
    fun `a redirect is not followed, not retried and fails as a redirect error`() {
        StubServer { req ->
            if (req.path.startsWith("/elsewhere")) {
                StubServer.Reply(200, GATE_ALLOW)
            } else {
                StubServer.Reply(302, headers = mapOf("Location" to "/elsewhere"))
            }
        }.use { srv ->
            val oc = OpenConsentry(srv.url, "oc_test_x")
            val err = runCatching { runBlocking { oc.checkGate("signup", "u1") } }.exceptionOrNull()
            assertTrue(err is ConsentException, "got $err")
            assertEquals(302, (err as ConsentException).status)
            assertEquals(ConsentException.REDIRECT, err.code)
            assertEquals(1, srv.requests.size)
            assertTrue(srv.requests.none { it.path.startsWith("/elsewhere") })
        }
    }
}
