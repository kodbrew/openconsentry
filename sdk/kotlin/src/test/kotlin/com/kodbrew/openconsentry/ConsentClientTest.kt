package com.kodbrew.openconsentry

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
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
import java.io.IOException
import java.util.concurrent.CountDownLatch
import java.util.concurrent.atomic.AtomicInteger

class ConsentClientTest {
    @Test
    fun `checkGate uses the client route and sends the language when given`() = runBlocking {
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
            assertEquals("{}", a.body)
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
            val e = assertThrows(ConsentException::class.java) { runBlocking { client.checkGate("signup") } }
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
            val e = assertThrows(ConsentException::class.java) { runBlocking { client.status() } }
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

    @Test
    fun `calls that need a token at the same time share one call of the token function`() = runBlocking {
        val fetched = AtomicInteger()
        StubServer { StubServer.Reply(200, GATE_ALLOW) }.use { srv ->
            val client = ConsentClient(srv.url) {
                delay(200)
                "oc_ct_${fetched.incrementAndGet()}"
            }
            coroutineScope { repeat(5) { launch(Dispatchers.Default) { client.checkGate("signup") } } }
            assertEquals(1, fetched.get())
            assertEquals(5, srv.requests.size)
            assertTrue(srv.requests.all { it.header("Authorization") == "Bearer oc_ct_1" })
        }
    }

    @Test
    fun `concurrent 401s refresh the token once`() = runBlocking {
        val fetched = AtomicInteger()
        StubServer { r ->
            if (r.header("Authorization") == "Bearer oc_ct_1") {
                StubServer.Reply(401, """{"error":{"code":"unauthorized","message":"expired"}}""")
            } else {
                StubServer.Reply(200, GATE_ALLOW)
            }
        }.use { srv ->
            val client = ConsentClient(srv.url) {
                delay(100)
                "oc_ct_${fetched.incrementAndGet()}"
            }
            coroutineScope { repeat(4) { launch(Dispatchers.Default) { assertTrue(isAllowed(client.checkGate("signup"))) } } }
            assertEquals(8, srv.requests.size, "each call: one 401, one retry")
            assertEquals(2, fetched.get(), "one first token for all, one refresh for all")
        }
    }

    @Test
    fun `a token function that never answers times out on its own`() {
        StubServer { StubServer.Reply(200, GATE_ALLOW) }.use { srv ->
            val client = ConsentClient(srv.url, timeoutMillis = 200) { awaitCancellation() }
            val started = System.nanoTime()
            val e = assertThrows(ConsentException::class.java) { runBlocking { client.checkGate("signup") } }
            val tookMs = (System.nanoTime() - started) / 1_000_000
            assertEquals(0, e.status)
            assertEquals(ConsentException.TIMEOUT, e.code)
            assertTrue(tookMs < 1_000, "took $tookMs ms")
            assertTrue(srv.requests.isEmpty())
        }
    }

    @Test
    fun `a blocking Java supplier that hangs times out too`() {
        StubServer { StubServer.Reply(200, GATE_ALLOW) }.use { srv ->
            val client = ConsentClient.withTokenSupplier(srv.url, { Thread.sleep(5_000); "oc_ct_1" }, timeoutMillis = 200)
            val started = System.nanoTime()
            val e = assertThrows(ConsentException::class.java) { client.blocking().checkGate("signup") }
            assertEquals(ConsentException.TIMEOUT, e.code)
            assertTrue((System.nanoTime() - started) / 1_000_000 < 1_000)
        }
    }

    @Test
    fun `a failing token function is a token_provider error with its cause`() {
        StubServer { StubServer.Reply(200, GATE_ALLOW) }.use { srv ->
            val client = ConsentClient(srv.url) { throw IOException("backend answered 503") }
            val e = assertThrows(ConsentException::class.java) { runBlocking { client.checkGate("signup") } }
            assertEquals(0, e.status)
            assertEquals(ConsentException.TOKEN_PROVIDER, e.code)
            assertTrue(e.cause is IOException)
            assertTrue(srv.requests.isEmpty())
        }
    }

    @Test
    fun `a token function that throws CancellationException is a token_provider error`() {
        StubServer { StubServer.Reply(200, GATE_ALLOW) }.use { srv ->
            val client = ConsentClient(srv.url) { throw CancellationException("the app's own scope was cancelled") }
            val e = assertThrows(ConsentException::class.java) { runBlocking { client.checkGate("signup") } }
            assertEquals(0, e.status)
            assertEquals(ConsentException.TOKEN_PROVIDER, e.code)
            assertTrue(srv.requests.isEmpty())
        }
    }

    @Test
    fun `a token function that throws an Error such as TODO() is a token_provider error`() {
        StubServer { StubServer.Reply(200, GATE_ALLOW) }.use { srv ->
            val client = ConsentClient(srv.url) { TODO("fetch the token") }
            val e = assertThrows(ConsentException::class.java) { runBlocking { client.checkGate("signup") } }
            assertEquals(ConsentException.TOKEN_PROVIDER, e.code)
            assertTrue(e.cause is NotImplementedError)
        }
    }

    @Test
    fun `the caller's own cancellation is not turned into an error`() = runBlocking {
        StubServer { StubServer.Reply(200, GATE_ALLOW) }.use { srv ->
            val client = ConsentClient(srv.url, timeoutMillis = 5_000) { awaitCancellation() }
            var thrown: Throwable? = null
            val job = launch {
                try {
                    client.checkGate("signup")
                } catch (e: Throwable) {
                    thrown = e
                }
            }
            delay(100)
            job.cancelAndJoin()
            assertTrue(thrown is CancellationException && thrown !is ConsentException, "got $thrown")
        }
    }

    @Test
    fun `a stuck token function is given up on, and the next call asks it again`() {
        val calls = AtomicInteger()
        val release = CountDownLatch(1)
        StubServer { StubServer.Reply(200, GATE_ALLOW) }.use { srv ->
            val client = ConsentClient(srv.url, timeoutMillis = 200) {
                if (calls.incrementAndGet() == 1) {
                    release.await() // blocks and ignores cancellation
                    "oc_ct_stale"
                } else {
                    "oc_ct_2"
                }
            }
            try {
                val e = assertThrows(ConsentException::class.java) { runBlocking { client.checkGate("signup") } }
                assertEquals(ConsentException.TIMEOUT, e.code)
                runBlocking { client.checkGate("signup") }
                assertEquals(2, calls.get())
                assertEquals("Bearer oc_ct_2", srv.requests.single().header("Authorization"))
            } finally {
                release.countDown()
            }
            Thread.sleep(100)
            runBlocking { client.checkGate("signup") }
            assertEquals("Bearer oc_ct_2", srv.requests.last().header("Authorization"), "the given-up call never replaces the token")
        }
    }

    @Test
    fun `a token that is not a client token is refused before anything is sent`() {
        StubServer { StubServer.Reply(200, GATE_ALLOW) }.use { srv ->
            for (client in listOf(ConsentClient(srv.url, "oc_live_secret"), ConsentClient(srv.url) { "oc_test_secret" }, ConsentClient(srv.url, ""))) {
                val e = assertThrows(ConsentException::class.java) { runBlocking { client.checkGate("signup") } }
                assertEquals(0, e.status)
                assertEquals(ConsentException.INVALID_TOKEN, e.code)
                assertFalse(e.message!!.contains("secret_"), "the token is never in the message")
            }
            assertTrue(srv.requests.isEmpty())
        }
    }
}
