package com.kodbrew.openconsentry

import kotlinx.coroutines.runBlocking
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Assumptions.assumeTrue
import org.junit.jupiter.api.Test
import java.util.UUID

/**
 * Runs against a live server: OC_E2E_URL and OC_E2E_KEY (a test key), with a
 * gate OC_E2E_GATE (default "signup") that has at least one required document.
 * Skipped when they are not set.
 */
class E2eTest {
    private val url: String? = System.getenv("OC_E2E_URL")
    private val key: String? = System.getenv("OC_E2E_KEY")
    private val gate: String = System.getenv("OC_E2E_GATE") ?: "signup"

    @Test
    fun `gate blocks until accepted, then allows`() = runBlocking {
        assumeTrue(!url.isNullOrEmpty() && !key.isNullOrEmpty(), "OC_E2E_URL and OC_E2E_KEY are not set")
        val oc = OpenConsentry(url!!, key!!)
        val customer = "kotlin-e2e-${UUID.randomUUID()}"
        val first = oc.checkGate(gate, customer)
        assertFalse(isAllowed(first))
        assertTrue(first.pending.isNotEmpty())
        assertTrue(!first.pending[0].bodyHtml.isNullOrEmpty())

        val rec = oc.record(RecordInput(customer, first.pending.map(::accepting), gate = gate))
        assertEquals(first.pending.size, rec.events.size)
        assertTrue(isAllowed(rec.gate))

        // The app client sees the same customer through a client token.
        val token = oc.createClientToken(customer)
        val client = ConsentClient(url, token.token)
        assertTrue(isAllowed(client.checkGate(gate)))
        assertTrue(client.status().documents.any { it.isCurrent })

        oc.eraseCustomer(customer)
    }

    @Test
    fun `errors fail closed`() = runBlocking {
        assumeTrue(!url.isNullOrEmpty(), "OC_E2E_URL is not set")
        val bad = OpenConsentry(url!!, "oc_test_wrong")
        val res = try {
            bad.checkGate(gate, "x")
        } catch (e: OpenConsentryException) {
            assertEquals(401, e.status)
            null
        }
        assertFalse(isAllowed(res))
    }
}
