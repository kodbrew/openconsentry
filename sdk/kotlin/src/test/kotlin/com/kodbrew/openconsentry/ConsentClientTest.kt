package com.kodbrew.openconsentry

import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import java.util.concurrent.atomic.AtomicInteger

class ConsentClientTest {
    @Test
    fun `checkGate uses the client route and always sends a language`() = runBlocking {
        StubServer { StubServer.Reply(200, GATE_REQUIRED) }.use { srv ->
            val client = ConsentClient(srv.url, "oc_ct_1")
            val res = client.checkGate("signup")
            assertFalse(isAllowed(res))
            assertEquals("terms", res.pending.single().document)
            client.checkGate("signup", "tr")
            val (a, b) = srv.requests
            assertEquals("POST", a.method)
            assertEquals("/v1/client/gates/signup/check", a.path)
            assertEquals("Bearer oc_ct_1", a.header("Authorization"))
            assertEquals("application/json", a.header("Content-Type"))
            assertEquals("""{"language":""}""", a.body)
            assertEquals("""{"language":"tr"}""", b.body)
        }
    }

    @Test
    fun `record and withdraw send the client body with an idempotency key`() = runBlocking {
        StubServer { StubServer.Reply(201, RECEIPT) }.use { srv ->
            val client = ConsentClient(srv.url, "oc_ct_1")
            val meta = buildJsonObject { put("screen", "signup") }
            val rec = client.record(listOf(DecisionInput("terms", "v2", "abc", DecisionInput.ACCEPT)), gate = "signup", metadata = meta)
            assertTrue(isAllowed(rec.gate))
            client.withdraw("terms", idempotencyKey = "k1")

            val r = Json.parseToJsonElement(srv.requests[0].body).jsonObject
            assertEquals("/v1/client/consents", srv.requests[0].path)
            assertEquals(setOf("gate", "decisions", "idempotency_key", "metadata"), r.keys)
            assertEquals(36, r["idempotency_key"]!!.jsonPrimitive.content.length)
            assertEquals("/v1/client/consents/withdraw", srv.requests[1].path)
            assertEquals("""{"document":"terms","idempotency_key":"k1"}""", srv.requests[1].body)
        }
    }

    @Test
    fun `status reads the token's customer`() = runBlocking {
        StubServer {
            StubServer.Reply(200, """{"customer":{"id":"c1","external_id":"u1"},"documents":[{"document_key":"terms","is_current":true}]}""")
        }.use { srv ->
            val st = ConsentClient(srv.url, "oc_ct_1").status()
            assertEquals("u1", st.customer.externalId)
            assertTrue(st.documents.single().isCurrent)
            assertEquals("GET /v1/client/status", srv.requests.single().let { "${it.method} ${it.path}" })
        }
    }

    @Test
    fun `a 401 fetches a fresh token once and retries`() = runBlocking {
        val fetched = AtomicInteger()
        StubServer { r ->
            if (r.header("Authorization") == "Bearer oc_ct_1") {
                StubServer.Reply(401, """{"error":{"code":"unauthorized","message":"client token is invalid or expired"}}""")
            } else {
                StubServer.Reply(200, GATE_ALLOW)
            }
        }.use { srv ->
            val client = ConsentClient(srv.url) { "oc_ct_${fetched.incrementAndGet()}" }
            assertTrue(isAllowed(client.checkGate("signup")))
            assertEquals(2, fetched.get())
            assertEquals(listOf("Bearer oc_ct_1", "Bearer oc_ct_2"), srv.requests.map { it.header("Authorization") })

            // The fresh token is kept for the next call.
            client.checkGate("signup")
            assertEquals(2, fetched.get())
            assertEquals("Bearer oc_ct_2", srv.requests.last().header("Authorization"))
        }
    }

    @Test
    fun `a second 401 is an error, without a third attempt`() {
        val fetched = AtomicInteger()
        StubServer { StubServer.Reply(401, """{"error":{"code":"unauthorized","message":"no"}}""") }.use { srv ->
            val client = ConsentClient(srv.url) { "oc_ct_${fetched.incrementAndGet()}" }
            val e = assertThrows(OpenConsentryException::class.java) { runBlocking { client.checkGate("signup") } }
            assertEquals(401, e.status)
            assertEquals("unauthorized", e.code)
            assertEquals(2, srv.requests.size)
            assertEquals(2, fetched.get())
        }
    }

    @Test
    fun `a fixed token is not refreshed on 401`() {
        StubServer { StubServer.Reply(401, """{"error":{"code":"unauthorized","message":"no"}}""") }.use { srv ->
            val client = ConsentClient(srv.url, "oc_ct_1")
            val e = assertThrows(OpenConsentryException::class.java) { runBlocking { client.status() } }
            assertEquals(401, e.status)
            assertEquals(1, srv.requests.size)
        }
    }

    @Test
    fun `504 is retried once, with the cached token`() = runBlocking {
        val fetched = AtomicInteger()
        val calls = AtomicInteger()
        StubServer {
            if (calls.incrementAndGet() == 1) StubServer.Reply(504) else StubServer.Reply(200, GATE_ALLOW)
        }.use { srv ->
            val client = ConsentClient(srv.url) { "oc_ct_${fetched.incrementAndGet()}" }
            assertTrue(isAllowed(client.checkGate("signup")))
            assertEquals(2, srv.requests.size)
            assertEquals(1, fetched.get())
        }
    }
}
