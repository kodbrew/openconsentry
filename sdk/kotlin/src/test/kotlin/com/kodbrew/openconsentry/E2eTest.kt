package com.kodbrew.openconsentry

import kotlinx.coroutines.runBlocking
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Assumptions.assumeTrue
import org.junit.jupiter.api.Test
import java.util.UUID

/**
 * Runs against a live server: OC_E2E_URL and OC_E2E_KEY (a test key), with a
 * gate OC_E2E_GATE (default "signup") that has at least one required document.
 * Skipped when they are not set. The clickwrap test also needs
 * OC_E2E_CLICKWRAP_GATE: a gate whose required documents are all contracts or
 * notices, with the first one's public link on.
 */
class E2eTest {
    private val url: String? = System.getenv("OC_E2E_URL")
    private val key: String? = System.getenv("OC_E2E_KEY")
    private val gate: String = System.getenv("OC_E2E_GATE") ?: "signup"
    private val clickwrapGate: String? = System.getenv("OC_E2E_CLICKWRAP_GATE")

    @Test
    fun `a purchase button accepts contracts and notices, and documents can be read`() = runBlocking {
        assumeTrue(!url.isNullOrEmpty() && !key.isNullOrEmpty() && !clickwrapGate.isNullOrEmpty(), "OC_E2E_CLICKWRAP_GATE is not set")
        val oc = OpenConsentry(url!!, key!!)
        val customer = "kotlin-e2e-${UUID.randomUUID()}"
        val client = ConsentClient(url, oc.createClientToken(customer).token)
        val first = client.checkGate(clickwrapGate!!)
        val docs = clickwrapDocuments(first)
        assertTrue(docs.isNotEmpty())
        assertTrue(explicitDocuments(first).isEmpty())

        val read = client.getDocument(docs[0].document)
        assertTrue(!read.bodyHtml.isNullOrEmpty())
        assertTrue(read.versions!!.any { it.version == read.version })
        assertTrue(client.documentUrl(docs[0].document)!!.contains("/doc/d_"))
        client.clickwrap.markOpened(docs[0].document)
        client.clickwrap.markLinksShown(docs.map { it.document })

        val rec = client.recordClickwrap(first, actionLabel = "Buy", surface = "paywall")
        assertEquals(docs.size, rec.events.size)
        assertTrue(isAllowed(rec.gate))

        // A consent gate is refused before anything is sent.
        val consentGate = client.checkGate(gate)
        if (explicitDocuments(consentGate).isNotEmpty()) {
            assertThrows(ConsentRequiresExplicitException::class.java) {
                runBlocking { client.recordClickwrap(consentGate, "Buy", "paywall") }
            }
        }
        oc.eraseCustomer(customer)
    }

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
