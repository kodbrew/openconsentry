package com.kodbrew.openconsentry.android

import com.kodbrew.openconsentry.ConsentClient
import com.kodbrew.openconsentry.ConsentDocument
import com.kodbrew.openconsentry.ConsentException
import com.kodbrew.openconsentry.DecisionInput
import com.kodbrew.openconsentry.GateResult
import com.kodbrew.openconsentry.Presentation
import com.kodbrew.openconsentry.Receipt
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

private fun doc(key: String, version: String, required: Boolean = true) = ConsentDocument(
    document = key,
    versionId = version,
    title = key,
    required = required,
    language = "en",
    bodyHtml = "<p>text</p>",
    sha256 = "sha-$version",
)

private fun gate(
    decision: String,
    pending: List<ConsentDocument> = emptyList(),
    optional: List<ConsentDocument> = emptyList(),
    key: String = "signup",
) = GateResult(
    decision = decision,
    gate = key,
    customer = "cus_1",
    language = "en",
    pending = pending,
    optionalPending = optional,
)

private val allow = gate(GateResult.ALLOW)

/** What the client throws when the connection fails. */
private fun offline() = ConsentException(0, ConsentException.NETWORK, "offline")

/** Answers checks with [check] and recordings with [record]. */
private class FakeApi(
    var check: suspend (Int) -> GateResult = { allow },
    var record: suspend () -> Receipt = { throw ConsentException(500, "http_error", "HTTP 500") },
) : GateApi {
    var checks = 0
    val checked = mutableListOf<Pair<String, String?>>()
    val recorded = mutableListOf<RecordRequest>()
    val keys = mutableListOf<String>()

    override suspend fun checkGate(gate: String, language: String?): GateResult {
        checks++
        checked += gate to language
        return check(checks)
    }

    override suspend fun record(request: RecordRequest, idempotencyKey: String): Receipt {
        recorded += request
        keys += idempotencyKey
        return record()
    }
}

@OptIn(ExperimentalCoroutinesApi::class)
class ConsentGateModelTest {
    private val terms = doc("terms", "v-terms")
    private val privacy = doc("privacy", "v-privacy")
    private val news = doc("news", "v-news", required = false)

    private val allowed = mutableListOf<Pair<GateResult, Receipt?>>()
    private val errors = mutableListOf<Throwable>()

    private fun TestScope.model(api: FakeApi, offerOptional: Boolean = false, metadata: JsonObject? = null) =
        ConsentGateModel(this).also {
            it.api = api
            it.gate = "signup"
            it.language = "en"
            it.offerOptional = offerOptional
            it.metadata = metadata
            it.onAllow = { res, receipt -> allowed += res to receipt }
            it.onError = { e -> errors += e }
        }

    private val ConsentGateModel.ui get() = state.value

    private fun ConsentGateModel.consent(): GateResult? = (ui.state as? GateState.Consent)?.res

    @Test
    fun startsLoadingThenAllows() = runTest {
        val api = FakeApi()
        val m = model(api)
        assertEquals(GateState.Loading, m.ui.state)
        m.check()
        assertEquals(GateState.Allowed, m.ui.state)
        assertEquals(listOf("signup" to "en"), api.checked)
        assertEquals(1, allowed.size)
        assertNull("no receipt when nothing was recorded", allowed[0].second)
        assertTrue(errors.isEmpty())
    }

    @Test
    fun allowWithOptionalPendingPassesWithoutOfferOptional() = runTest {
        val m = model(FakeApi(check = { gate(GateResult.ALLOW, optional = listOf(news)) }))
        m.check()
        assertEquals(GateState.Allowed, m.ui.state)
    }

    @Test
    fun offerOptionalShowsOptionalDocumentsWhenAllowed() = runTest {
        val api = FakeApi(
            check = { gate(GateResult.ALLOW, optional = listOf(news)) },
            record = { Receipt(gate = allow) },
        )
        val m = model(api, offerOptional = true)
        m.check()
        assertNotNull(m.consent())
        assertTrue(allowed.isEmpty())
        assertTrue("Continue stays enabled: optional documents never block", m.ui.ready)

        m.submit()
        assertEquals(
            listOf(DecisionInput("news", "v-news", "sha-v-news", DecisionInput.DECLINE)),
            api.recorded.single().decisions,
        )
        assertEquals(GateState.Allowed, m.ui.state)
    }

    @Test
    fun offerOptionalWithNothingOptionalAllows() = runTest {
        val m = model(FakeApi(), offerOptional = true)
        m.check()
        assertEquals(GateState.Allowed, m.ui.state)
    }

    @Test
    fun consentRequiredShowsRequiredThenOptional() = runTest {
        val m = model(FakeApi(check = { gate(GateResult.CONSENT_REQUIRED, listOf(terms, privacy), listOf(news)) }))
        m.check()
        assertNotNull(m.consent())
        assertEquals(listOf("terms", "privacy", "news"), m.ui.documents.map { it.document })
        assertFalse(m.ui.ready)
        assertTrue(allowed.isEmpty())
    }

    @Test
    fun boxUnlocksOnceOpenedWhenScrollingIsNotRequired() = runTest {
        val m = model(FakeApi(check = { gate(GateResult.CONSENT_REQUIRED, listOf(terms)) }))
        m.check()
        val d = m.ui.documents.first()
        assertFalse(m.ui.scrollRequired)

        m.toggle(d)
        assertFalse("cannot tick before opening", d.versionId in m.ui.agreed)

        m.open(d)
        assertEquals(d, m.ui.open)
        m.markOpened(d)
        m.close()
        assertNull(m.ui.open)
        m.toggle(d)
        assertTrue(d.versionId in m.ui.agreed)
        assertTrue(m.ui.ready)
        m.toggle(d)
        assertFalse(m.ui.ready)
    }

    @Test
    fun acceptInReaderTicksAndCloses() = runTest {
        val m = model(FakeApi(check = { gate(GateResult.CONSENT_REQUIRED, listOf(terms)) }))
        m.check()
        val d = m.ui.documents.first()
        m.open(d)
        m.acceptInReader(d)
        assertNull(m.ui.open)
        assertTrue(d.versionId in m.ui.opened)
        assertTrue(d.versionId in m.ui.agreed)
        assertTrue(m.ui.ready)
    }

    @Test
    fun theGateSettingRequiresScrollingToTheEnd() = runTest {
        val m = model(FakeApi(check = { gate(GateResult.CONSENT_REQUIRED, listOf(terms)).copy(requireScrollToEnd = true) }))
        m.check()
        val d = m.ui.documents.first()
        assertTrue(m.ui.scrollRequired)
        m.open(d)
        m.markOpened(d)
        assertFalse("opened is not enough", m.ui.unlocked(d))
        m.toggle(d)
        m.acceptInReader(d)
        assertTrue("Accept is ignored before the end", m.ui.agreed.isEmpty())
        assertEquals(d, m.ui.open)
        m.markScrolled(d)
        assertTrue(m.ui.unlocked(d))
        m.acceptInReader(d)
        assertTrue(m.ui.ready)
        assertNull(m.ui.open)
    }

    /** DocumentCard shows "Read again" and "✓ Read" from the same `unlocked` as the box, so a partial read leaves the card on Read, as on every platform. */
    @Test
    fun aPartialReadLeavesTheDocumentLockedSoTheCardStillSaysRead() = runTest {
        val m = model(FakeApi(check = { gate(GateResult.CONSENT_REQUIRED, listOf(terms)).copy(requireScrollToEnd = true) }))
        m.check()
        val d = m.ui.documents.first()
        m.open(d)
        m.markOpened(d)
        m.close()
        assertFalse("a partial read: still Read", m.ui.unlocked(d))
        m.open(d)
        m.markOpened(d)
        m.markScrolled(d)
        m.close()
        assertTrue("read to the end: Read again", m.ui.unlocked(d))
    }

    @Test
    fun theAppOverridesTheGateSettingBothWays() = runTest {
        var required = true
        val m = model(FakeApi(check = { gate(GateResult.CONSENT_REQUIRED, listOf(terms)).copy(requireScrollToEnd = required) }))
        m.setScrollOverride(false)
        m.check()
        val d = m.ui.documents.first()
        assertFalse(m.ui.scrollRequired)
        m.markOpened(d)
        assertTrue(m.ui.unlocked(d))

        required = false
        m.setScrollOverride(true)
        m.check()
        assertTrue(m.ui.scrollRequired)
        assertFalse("the override survives a new check", m.ui.unlocked(d))
        m.setScrollOverride(null)
        assertFalse(m.ui.scrollRequired)
    }

    @Test
    fun theRecordingSendsWhatWasOpenedAndScrolled() = runTest {
        val api = FakeApi(
            check = { gate(GateResult.CONSENT_REQUIRED, listOf(terms, privacy), listOf(news)).copy(requireScrollToEnd = true) },
            record = { Receipt(gate = allow) },
        )
        val m = model(api)
        m.check()
        val (t, p, n) = m.ui.documents
        m.markScrolled(t)
        m.acceptInReader(t)
        m.markScrolled(p)
        m.acceptInReader(p)
        m.markOpened(n) // opened, closed before the end, left unticked
        m.submit()
        assertEquals(
            Presentation(
                method = Presentation.EXPLICIT,
                openedDocuments = listOf("terms", "privacy", "news"),
                scrolledDocuments = listOf("terms", "privacy"),
                scrollRequired = true,
            ),
            api.recorded.single().presentation,
        )
    }

    @Test
    fun withoutScrollingNothingIsListedAsScrolled() = runTest {
        val api = FakeApi(check = { gate(GateResult.CONSENT_REQUIRED, listOf(terms)) }, record = { Receipt(gate = allow) })
        val m = model(api)
        m.check()
        m.acceptInReader(m.ui.documents[0])
        m.submit()
        val p = api.recorded.single().presentation
        assertEquals(listOf("terms"), p.openedDocuments)
        assertEquals(emptyList<String>(), p.scrolledDocuments)
        assertEquals(false, p.scrollRequired)
    }

    @Test
    fun aNetworkFailureWhileSavingKeepsTheFormWithABanner() = runTest {
        var fail = true
        val api = FakeApi(
            check = { gate(GateResult.CONSENT_REQUIRED, listOf(terms)) },
            record = { if (fail) throw offline() else Receipt(gate = allow) },
        )
        val m = model(api)
        m.check()
        m.acceptInReader(m.ui.documents[0])
        m.submit()
        assertTrue(m.ui.saveError)
        assertTrue("the form stays as it was", m.ui.ready)
        assertEquals(1, api.checks)
        assertEquals(ConsentException.NETWORK, (errors.single() as ConsentException).code)
        fail = false
        m.submit()
        assertEquals(GateState.Allowed, m.ui.state)
        assertFalse(m.ui.saveError)
        assertEquals("Continue sends the same request with the same key", 1, api.keys.distinct().size)
        assertEquals(api.recorded[0], api.recorded[1])
    }

    @Test
    fun aChangedRequestTakesANewKey() = runTest {
        val api = FakeApi(
            check = { gate(GateResult.CONSENT_REQUIRED, listOf(terms), optional = listOf(news)) },
            record = { throw offline() },
        )
        val m = model(api)
        m.check()
        m.acceptInReader(terms)
        m.submit()
        m.submit()
        m.open(news)
        m.markOpened(news) // the presentation now lists news as opened
        m.submit()
        m.toggle(news) // and now news is accepted
        m.submit()
        assertEquals(4, api.keys.size)
        assertEquals(api.keys[0], api.keys[1])
        assertEquals(3, api.keys.distinct().size)
        assertEquals(listOf("terms", "news"), api.recorded[2].presentation.openedDocuments)
        assertEquals("only a changed presentation asks the gate first, changed decisions do not", 2, api.checks)
    }

    @Test
    fun changedDecisionsAfterALostSaveAreRecordedWithANewKey() = runTest {
        var n = 0
        val api = FakeApi(
            check = { gate(GateResult.CONSENT_REQUIRED, listOf(terms), optional = listOf(news)) },
            // The first save lands; its answer times out.
            record = { if (++n == 1) throw ConsentException(0, ConsentException.TIMEOUT, "timeout") else Receipt(gate = allow) },
        )
        val m = model(api)
        m.check()
        m.acceptInReader(terms)
        m.acceptInReader(news) // marketing accepted
        m.submit()
        m.toggle(news) // and unticked: a new choice
        m.submit()
        assertEquals(GateState.Allowed, m.ui.state)
        assertEquals("changed decisions are sent without asking first", 1, api.checks)
        assertEquals(2, api.recorded.size)
        assertNotEquals(api.keys[0], api.keys[1])
        assertEquals(DecisionInput.DECLINE, api.recorded[1].decisions.single { it.document == "news" }.action)
    }

    @Test
    fun aLandedSaveIsNeverRecordedAgainEvenWhenTheGateNowAsksForMore() = runTest {
        val api = FakeApi(
            // The save lands; meanwhile a new required document is published.
            check = { n ->
                if (n == 1) gate(GateResult.CONSENT_REQUIRED, listOf(terms), optional = listOf(news))
                else gate(GateResult.CONSENT_REQUIRED, listOf(privacy))
            },
            record = { throw ConsentException(502, "http_error", "HTTP 502") },
        )
        val m = model(api)
        m.check()
        m.acceptInReader(terms)
        m.submit()
        m.open(news)
        m.markOpened(news)
        m.close()
        m.submit()
        assertEquals("no second recording", 1, api.recorded.size)
        assertEquals(listOf("privacy"), m.consent()?.pending?.map { it.document })
        assertTrue(allowed.isEmpty())
    }

    @Test
    fun aChangedRequestAfterALostSaveOpensWhenTheSaveLanded() = runTest {
        val api = FakeApi(
            // The first save reached the server; its answer was lost.
            check = { n -> if (n == 1) gate(GateResult.CONSENT_REQUIRED, listOf(terms), optional = listOf(news)) else allow },
            record = { throw offline() },
        )
        val m = model(api)
        m.check()
        m.acceptInReader(terms)
        m.submit()
        m.open(news)
        m.markOpened(news)
        m.submit()
        assertEquals(GateState.Allowed, m.ui.state)
        assertEquals("nothing is recorded twice", 1, api.recorded.size)
        assertEquals(allow to null, allowed.single())
    }

    @Test
    fun anotherGateOrClientResetsTheKey() = runTest(UnconfinedTestDispatcher()) {
        val api = FakeApi(check = { gate(GateResult.CONSENT_REQUIRED, listOf(terms)) }, record = { throw offline() })
        val m = model(api)
        m.start(listOf("client-a", "signup"))
        m.acceptInReader(terms)
        m.submit()
        m.start(listOf("client-b", "signup"))
        m.acceptInReader(terms)
        m.submit()
        assertEquals("the same body", api.recorded[0], api.recorded[1])
        assertEquals(2, api.keys.distinct().size)
    }

    @Test
    fun aSavedRequestIsNeverSentAgainWithItsKey() = runTest {
        var n = 0
        val api = FakeApi(
            check = { gate(GateResult.CONSENT_REQUIRED, listOf(terms)) },
            record = { if (++n == 1) Receipt() else throw offline() },
        )
        val m = model(api)
        m.check()
        m.acceptInReader(terms)
        m.submit() // saved; the receipt has no gate, so the gate checks again and shows the same form
        m.acceptInReader(terms)
        m.submit()
        assertEquals(api.recorded[0], api.recorded[1])
        assertEquals(2, api.keys.distinct().size)
    }

    @Test
    fun retryableFailures() {
        assertTrue(retryable(offline()))
        assertTrue(retryable(ConsentException(0, ConsentException.TIMEOUT, "x")))
        assertTrue(retryable(ConsentException(503, "unavailable", "x")))
        assertTrue(retryable(ConsentException(429, "rate_limited", "x")))
        assertFalse(retryable(ConsentException(409, "version_mismatch", "x")))
        assertFalse(retryable(ConsentException(400, "invalid", "x")))
        assertFalse(retryable(IllegalStateException("a bug")))
        assertTrue(retryable(ConsentException(0, ConsentException.BAD_RESPONSE, "x")))
        assertTrue(retryable(ConsentException(408, "timeout", "x")))
        assertFalse("the same token fails the same way", retryable(ConsentException(0, ConsentException.INVALID_TOKEN, "x")))
        assertTrue("a glitch in the app's backend may pass", retryable(ConsentException(0, ConsentException.TOKEN_PROVIDER, "x")))
    }

    @Test
    fun unsureOnlyWhenTheRequestMayHaveReachedTheServer() {
        assertTrue(unsure(offline()))
        assertTrue(unsure(ConsentException(0, ConsentException.TIMEOUT, "x")))
        assertTrue(unsure(ConsentException(0, ConsentException.BAD_RESPONSE, "x")))
        assertTrue(unsure(ConsentException(408, "timeout", "x")))
        assertTrue(unsure(ConsentException(502, "bad_gateway", "x")))
        assertFalse("nothing was sent", unsure(ConsentException(0, ConsentException.INVALID_TOKEN, "x")))
        assertFalse("nothing was sent", unsure(ConsentException(0, ConsentException.TOKEN_PROVIDER, "x")))
        assertFalse(unsure(ConsentException(429, "rate_limited", "x")))
        assertFalse(unsure(ConsentException(409, "version_mismatch", "x")))
        assertFalse(unsure(IllegalStateException("a bug")))
    }

    @Test
    fun theServerThemeIsKeptWhileCheckingAgain() = runTest {
        val theme = com.kodbrew.openconsentry.ConsentTheme(cornerRadius = 12.0)
        val m = model(FakeApi(check = { n -> if (n == 1) gate(GateResult.CONSENT_REQUIRED, listOf(terms)).copy(theme = theme) else throw offline() }))
        m.check()
        assertEquals(theme, m.ui.theme)
        m.check()
        assertEquals(GateState.Error, m.ui.state)
        assertEquals(theme, m.ui.theme)
    }

    @Test
    fun submitIsIgnoredUntilReady() = runTest {
        val api = FakeApi(check = { gate(GateResult.CONSENT_REQUIRED, listOf(terms)) })
        val m = model(api)
        m.check()
        m.submit()
        assertTrue("only the check", api.recorded.isEmpty())
        assertEquals(1, api.checks)
    }

    @Test
    fun submitRecordsAcceptsAndDeclinesThenAllows() = runTest {
        val api = FakeApi(
            check = { gate(GateResult.CONSENT_REQUIRED, listOf(terms), listOf(news)) },
            record = { Receipt(gate = allow) },
        )
        val meta = JsonObject(mapOf("screen" to JsonPrimitive("signup")))
        val m = model(api, metadata = meta)
        m.check()
        m.acceptInReader(m.ui.documents[0])
        m.submit()

        val r = api.recorded.single()
        assertEquals("signup", r.gate)
        assertEquals("en", r.language)
        assertEquals(meta, r.metadata)
        assertEquals(
            listOf(
                DecisionInput("terms", "v-terms", "sha-v-terms", DecisionInput.ACCEPT),
                DecisionInput("news", "v-news", "sha-v-news", DecisionInput.DECLINE),
            ),
            r.decisions,
        )
        assertEquals(GateState.Allowed, m.ui.state)
        assertFalse(m.ui.busy)
        assertEquals(1, allowed.size)
        assertNotNull("the receipt is passed on", allowed[0].second)
    }

    @Test
    fun recordUsesTheLanguageTheServerAnswered() = runTest {
        val api = FakeApi(
            check = { gate(GateResult.CONSENT_REQUIRED, listOf(terms)).copy(language = "tr") },
            record = { Receipt(gate = allow) },
        )
        val m = model(api)
        m.check()
        m.acceptInReader(m.ui.documents[0])
        m.submit()
        assertEquals("tr", api.recorded.single().language)
    }

    @Test
    fun busyWhileRecordingAndSecondSubmitIgnored() = runTest(UnconfinedTestDispatcher()) {
        val answer = CompletableDeferred<Receipt>()
        val api = FakeApi(check = { gate(GateResult.CONSENT_REQUIRED, listOf(terms)) }, record = { answer.await() })
        val m = model(api)
        m.check()
        m.acceptInReader(m.ui.documents[0])
        m.submitAsync()
        assertTrue(m.ui.busy)
        m.submitAsync()
        assertEquals(1, api.recorded.size)
        answer.complete(Receipt(gate = allow))
        assertFalse(m.ui.busy)
        assertEquals(GateState.Allowed, m.ui.state)
    }

    @Test
    fun tickedOptionalIsAccepted() = runTest {
        val api = FakeApi(
            check = { gate(GateResult.CONSENT_REQUIRED, listOf(terms), listOf(news)) },
            record = { Receipt(gate = allow) },
        )
        val m = model(api)
        m.check()
        m.acceptInReader(m.ui.documents[0])
        m.markOpened(m.ui.documents[1])
        m.toggle(m.ui.documents[1])
        m.submit()
        assertEquals(listOf("accept", "accept"), api.recorded.single().decisions.map { it.action })
    }

    @Test
    fun newerVersionDuringRecordingIsShown() = runTest {
        val newer = gate(GateResult.CONSENT_REQUIRED, listOf(doc("terms", "v-terms-3")))
        val api = FakeApi(
            check = { gate(GateResult.CONSENT_REQUIRED, listOf(terms)) },
            record = { Receipt(gate = newer) },
        )
        val m = model(api)
        m.check()
        m.acceptInReader(m.ui.documents[0])
        m.submit()
        assertEquals(listOf("v-terms-3"), m.consent()?.pending?.map { it.versionId })
        assertFalse(m.ui.ready)
        assertTrue(allowed.isEmpty())
        assertEquals(1, api.checks)
    }

    @Test
    fun receiptWithoutGateChecksAgain() = runTest {
        val api = FakeApi(
            check = { n -> if (n == 1) gate(GateResult.CONSENT_REQUIRED, listOf(terms)) else allow },
            record = { Receipt() },
        )
        val m = model(api)
        m.check()
        m.acceptInReader(m.ui.documents[0])
        m.submit()
        assertEquals(2, api.checks)
        assertEquals(GateState.Allowed, m.ui.state)
    }

    @Test
    fun recordErrorReportsAndChecksAgain() = runTest {
        val api = FakeApi(
            check = { gate(GateResult.CONSENT_REQUIRED, listOf(terms)) },
            record = { throw ConsentException(409, "version_mismatch", "gone") },
        )
        val m = model(api)
        m.check()
        m.acceptInReader(m.ui.documents[0])
        m.submit()
        assertEquals("version_mismatch", (errors.single() as ConsentException).code)
        assertNotNull("shown again after the new check", m.consent())
        assertTrue("the form starts over", m.ui.agreed.isEmpty())
        assertFalse(m.ui.busy)
        assertEquals(2, api.checks)
    }

    @Test
    fun checkErrorKeepsGateClosedAndRetryWorks() = runTest {
        val api = FakeApi(check = { n -> if (n == 1) throw ConsentException(403, "forbidden", "no") else allow })
        val m = model(api)
        m.check()
        assertEquals(GateState.Error, m.ui.state)
        assertEquals(1, errors.size)
        assertTrue(allowed.isEmpty())

        m.check()
        assertEquals(GateState.Allowed, m.ui.state)
    }

    @Test
    fun networkFailureFailsClosed() = runTest {
        val m = model(FakeApi(check = { throw offline() }))
        m.check()
        assertEquals(GateState.Error, m.ui.state)
        assertEquals(ConsentException.NETWORK, (errors.single() as ConsentException).code)
    }

    @Test
    fun unknownDecisionFailsClosedWithoutOnError() = runTest {
        val m = model(FakeApi(check = { gate("maybe") }))
        m.check()
        assertEquals(GateState.Error, m.ui.state)
        assertTrue(errors.isEmpty())
        assertTrue(allowed.isEmpty())
    }

    @Test
    fun newerCheckDropsTheOlderAnswer() = runTest(UnconfinedTestDispatcher()) {
        val first = CompletableDeferred<GateResult>()
        val api = FakeApi(check = { n -> if (n == 1) first.await() else gate(GateResult.CONSENT_REQUIRED, listOf(terms)) })
        val m = model(api)
        m.start("a")
        assertEquals(GateState.Loading, m.ui.state)
        m.start("a")
        assertEquals("same key: no second check", 1, api.checks)
        m.start("b")
        assertNotNull(m.consent())
        first.complete(allow)
        assertNotNull("the older allow is dropped", m.consent())
        assertTrue(allowed.isEmpty())
    }

    @Test
    fun retryChecksAgain() = runTest(UnconfinedTestDispatcher()) {
        val api = FakeApi(check = { n -> if (n == 1) throw offline() else allow })
        val m = model(api)
        m.start("k")
        assertEquals(GateState.Error, m.ui.state)
        m.retry()
        assertEquals(GateState.Allowed, m.ui.state)
    }

    @Test
    fun gateSwappedMidSubmitIsNotAllowed() = runTest(UnconfinedTestDispatcher()) {
        val answer = CompletableDeferred<Receipt>()
        val api = FakeApi(
            check = { n ->
                if (n == 1) gate(GateResult.CONSENT_REQUIRED, listOf(terms)) else gate(GateResult.CONSENT_REQUIRED, listOf(privacy), key = "checkout")
            },
            record = { answer.await() },
        )
        val m = model(api)
        m.start("signup")
        m.acceptInReader(m.ui.documents[0])
        m.submitAsync()
        assertTrue(m.ui.busy)

        m.gate = "checkout"
        m.start("checkout")
        answer.complete(Receipt(gate = allow))

        assertEquals(listOf("v-privacy"), m.consent()?.pending?.map { it.versionId })
        assertTrue("onAllow is not called for the old gate's receipt", allowed.isEmpty())
        assertFalse(m.ui.busy)
    }

    @Test
    fun staleReceiptIsDroppedEvenWhenTheRecordingIsNotCancelled() = runTest(UnconfinedTestDispatcher()) {
        val answer = CompletableDeferred<Receipt>()
        val api = FakeApi(
            check = { n ->
                if (n == 1) gate(GateResult.CONSENT_REQUIRED, listOf(terms)) else gate(GateResult.CONSENT_REQUIRED, listOf(privacy), key = "checkout")
            },
            record = { answer.await() },
        )
        val m = model(api)
        m.start("signup")
        m.acceptInReader(m.ui.documents[0])
        val submitting = launch { m.submit() } // not the model's own job, so start() cannot cancel it

        m.gate = "checkout"
        m.start("checkout")
        answer.complete(Receipt(gate = allow))
        submitting.join()

        assertNotNull(m.consent())
        assertEquals("checkout", m.consent()?.gate)
        assertTrue(allowed.isEmpty())
        assertEquals(2, api.checks)
    }

    @Test
    fun staleRecordErrorIsDropped() = runTest(UnconfinedTestDispatcher()) {
        val answer = CompletableDeferred<Receipt>()
        val api = FakeApi(check = { gate(GateResult.CONSENT_REQUIRED, listOf(terms)) }, record = { answer.await() })
        val m = model(api)
        m.start("a")
        m.acceptInReader(m.ui.documents[0])
        val submitting = launch { m.submit() }
        m.start("b")
        answer.completeExceptionally(offline())
        submitting.join()
        assertTrue("an error for the old key is not reported", errors.isEmpty())
        assertEquals(2, api.checks)
    }

    @Test
    fun receiptForAnotherGateChecksAgain() = runTest {
        val api = FakeApi(
            check = { gate(GateResult.CONSENT_REQUIRED, listOf(terms)) },
            record = { Receipt(gate = allow.copy(gate = "checkout")) },
        )
        val m = model(api)
        m.check()
        m.acceptInReader(m.ui.documents[0])
        m.submit()
        assertEquals(2, api.checks)
        assertNotNull(m.consent())
        assertTrue(allowed.isEmpty())
    }

    @Test
    fun receiptForAnotherCustomerChecksAgain() = runTest {
        val api = FakeApi(
            check = { gate(GateResult.CONSENT_REQUIRED, listOf(terms)) },
            record = { Receipt(gate = allow.copy(customer = "cus_2")) },
        )
        val m = model(api)
        m.check()
        m.acceptInReader(m.ui.documents[0])
        m.submit()
        assertEquals(2, api.checks)
        assertNotNull(m.consent())
        assertTrue(allowed.isEmpty())
    }

    @Test
    fun disposedModelNeverReportsALateReceipt() = runTest(UnconfinedTestDispatcher()) {
        val answer = CompletableDeferred<Receipt>()
        val api = FakeApi(check = { gate(GateResult.CONSENT_REQUIRED, listOf(terms)) }, record = { answer.await() })
        val old = model(api)
        old.start("signup")
        old.acceptInReader(old.ui.documents[0])
        val submitting = launch { old.submit() } // even a recording dispose() cannot cancel
        old.dispose()
        answer.complete(Receipt(gate = allow))
        submitting.join()
        assertTrue(allowed.isEmpty())
        assertTrue(errors.isEmpty())
    }

    @Test
    fun disposedModelNeverReportsALateCheck() = runTest(UnconfinedTestDispatcher()) {
        val answer = CompletableDeferred<GateResult>()
        val old = model(FakeApi(check = { answer.await() }))
        val checking = launch { old.check() }
        old.dispose()
        answer.complete(allow)
        checking.join()
        assertTrue(allowed.isEmpty())
    }

    @Test
    fun twoCallSitesHaveTheirOwnModels() = runTest(UnconfinedTestDispatcher()) {
        val answer = CompletableDeferred<Receipt>()
        val first = model(FakeApi(check = { gate(GateResult.CONSENT_REQUIRED, listOf(terms)) }, record = { answer.await() }))
        val secondAllowed = mutableListOf<GateResult>()
        val second = ConsentGateModel(this).also {
            it.api = FakeApi(check = { gate(GateResult.CONSENT_REQUIRED, listOf(privacy), key = "checkout") })
            it.gate = "checkout"
            it.onAllow = { res, _ -> secondAllowed += res }
        }
        first.start("signup")
        second.start("checkout")
        first.acceptInReader(first.ui.documents[0])
        first.submitAsync()
        answer.complete(Receipt(gate = allow))
        assertEquals(GateState.Allowed, first.ui.state)
        assertNotNull("the other gate is not opened", second.consent())
        assertTrue(secondAllowed.isEmpty())
    }

    @Test
    fun theEndReachedInThisGateSessionSurvivesAReopenClosedEarly() = runTest {
        val api = FakeApi(
            check = { gate(GateResult.CONSENT_REQUIRED, listOf(terms)).copy(requireScrollToEnd = true) },
            record = { Receipt(gate = allow) },
        )
        val m = model(api)
        m.check()
        val d = m.ui.documents.first()
        m.open(d)
        m.markScrolled(d)
        m.close()
        // Reopened and closed before the end: the earlier end still counts in this session.
        m.open(d)
        m.markOpened(d)
        m.close()
        assertTrue(m.ui.unlocked(d))
        m.toggle(d)
        assertTrue(m.ui.ready)
        m.submit()
        assertEquals(listOf("terms"), api.recorded.single().presentation.scrolledDocuments)
    }

    @Test
    fun aNewGateSessionStartsWithNoScrollEvidence() = runTest {
        val check: suspend (Int) -> GateResult = { gate(GateResult.CONSENT_REQUIRED, listOf(terms, privacy)).copy(requireScrollToEnd = true) }
        // Gate A: the first document read to the end. Process death or leaving the
        // screen drops its ViewModel, so the next gate gets a new model.
        val a = model(FakeApi(check = check))
        a.check()
        a.markScrolled(a.ui.documents[0])
        assertTrue(a.ui.unlocked(a.ui.documents[0]))

        // Gate B, same documents: nothing is unlocked and nothing is scrolled.
        val b = model(FakeApi(check = check))
        b.check()
        assertTrue(b.ui.scrolled.isEmpty())
        assertTrue(b.ui.opened.isEmpty())
        assertTrue(b.ui.documents.none { b.ui.unlocked(it) })
        b.toggle(b.ui.documents[0])
        assertTrue("the box stays locked", b.ui.agreed.isEmpty())
        assertEquals(emptyList<String>(), b.ui.presentation().scrolledDocuments)

        // Gate C accepts by another allowed path (the app turns the rule off): nothing is listed as scrolled.
        val api = FakeApi(check = check, record = { Receipt(gate = allow) })
        val c = model(api)
        c.setScrollOverride(false)
        c.check()
        c.acceptInReader(c.ui.documents[0])
        c.acceptInReader(c.ui.documents[1])
        c.submit()
        assertEquals(emptyList<String>(), api.recorded.single().presentation.scrolledDocuments)
    }

    @Test
    fun aNewCheckInTheSameModelDropsTheScrollEvidence() = runTest {
        val m = model(FakeApi(check = { gate(GateResult.CONSENT_REQUIRED, listOf(terms)).copy(requireScrollToEnd = true) }))
        m.check()
        m.markScrolled(m.ui.documents[0])
        m.check() // retry, or a new client, gate or language
        assertTrue(m.ui.scrolled.isEmpty())
        assertFalse(m.ui.unlocked(m.ui.documents[0]))
    }

    @Test
    fun aNewCheckDropsTheIdempotencyKey() = runTest {
        val api = FakeApi(
            check = { gate(GateResult.CONSENT_REQUIRED, listOf(terms)) },
            record = { throw offline() },
        )
        val m = model(api)
        m.check()
        m.acceptInReader(terms)
        m.submit()
        m.check() // retry, or a new client, gate or language
        m.acceptInReader(terms)
        m.submit()
        assertEquals(api.recorded[0], api.recorded[1])
        assertNotEquals("the form of a new check is a new request", api.keys[0], api.keys[1])
    }

    @Test
    fun aTokenFunctionThatThrowsCancellationShowsTheErrorState() = runBlocking {
        for (provider in listOf<suspend () -> String>({ throw CancellationException("the app's scope") }, { TODO() })) {
            val m = ConsentGateModel(this).also {
                it.api = ClientApi(ConsentClient("https://consent.example.com", tokenProvider = provider))
                it.gate = "signup"
                it.onAllow = { res, receipt -> allowed += res to receipt }
                it.onError = { e -> errors += e }
            }
            m.check()
            assertEquals(GateState.Error, m.state.value.state)
        }
        assertEquals(listOf(ConsentException.TOKEN_PROVIDER, ConsentException.TOKEN_PROVIDER), errors.map { (it as ConsentException).code })
        assertTrue(allowed.isEmpty())
    }

    @Test
    fun aCallSiteKeepsItsModelUntilItLeaves() = runTest {
        val models = ConsentGateModels(this)
        val a = models.get("a")
        assertTrue("a rotation finds the same model", a === models.get("a"))
        assertFalse(a === models.get("b"))
        models.release("a")
        assertFalse("shown again: a new model", a === models.get("a"))
    }

    @Test
    fun aGateThatLeftNeverReportsALateCheck() = runTest(UnconfinedTestDispatcher()) {
        val answer = CompletableDeferred<GateResult>()
        val models = ConsentGateModels(this)
        val m = models.get("a").also {
            it.api = FakeApi(check = { answer.await() })
            it.onAllow = { res, receipt -> allowed += res to receipt }
        }
        m.start("signup")
        models.release("a") // if (show) ConsentGate(…) turned false
        answer.complete(allow)
        assertTrue(allowed.isEmpty())
    }

    @Test
    fun aLateAllowDuringARotationGoesToTheNewScreenOnly() = runTest(UnconfinedTestDispatcher()) {
        val answer = CompletableDeferred<GateResult>()
        val oldScreen = mutableListOf<GateResult>()
        val newScreen = mutableListOf<GateResult>()
        val models = ConsentGateModels(this)
        val m = models.get("a").also { it.api = FakeApi(check = { answer.await() }) }
        m.attach("signup", { res, _ -> oldScreen += res }, null)
        models.detach("a") // the activity is recreated
        answer.complete(allow)
        assertTrue("the old screen's onAllow is never called", oldScreen.isEmpty())
        assertEquals(GateState.Allowed, m.ui.state)

        val again = models.get("a")
        assertTrue("the new screen finds the same model", again === m)
        again.attach("signup", { res, _ -> newScreen += res }, null)
        again.attach("signup", { res, _ -> newScreen += res }, null) // a recomposition
        assertEquals(listOf(allow), newScreen)
        assertTrue(oldScreen.isEmpty())
    }

    @Test
    fun aModelNoScreenTookBackAfterARotationIsDroppedWithTheScreen() = runTest(UnconfinedTestDispatcher()) {
        val answer = CompletableDeferred<GateResult>()
        val oldScreen = mutableListOf<GateResult>()
        val models = ConsentGateModels(this)
        val m = models.get("a").also { it.api = FakeApi(check = { answer.await() }) }
        m.attach("signup", { res, _ -> oldScreen += res }, null)
        models.detach("a") // the activity is recreated, and the new one no longer shows the gate
        models.clear() // the screen's ViewModel is cleared
        answer.complete(allow)
        assertTrue(oldScreen.isEmpty())
        assertTrue("a disposed model reports nothing, not even to a later attach", newCallsAfterAttach(m).isEmpty())
        assertFalse("shown again: a new model", models.get("a") === m)
    }

    private fun newCallsAfterAttach(m: ConsentGateModel): List<GateResult> {
        val got = mutableListOf<GateResult>()
        m.attach("signup", { res, _ -> got += res }, null)
        return got
    }

    @Test
    fun anAllowKeptDuringARotationIsDroppedForANewKey() = runTest(UnconfinedTestDispatcher()) {
        val newScreen = mutableListOf<GateResult>()
        val models = ConsentGateModels(this)
        val m = models.get("a").also { it.api = FakeApi() }
        models.detach("a")
        m.start("signup") // answers allow while detached
        m.attach("other-client", { res, _ -> newScreen += res }, null)
        assertEquals("only the new key's own check", listOf(allow), newScreen)
    }

    @Test
    fun anAllowForTheOldUserIsNotShownForTheNewOne() = runTest(UnconfinedTestDispatcher()) {
        val answer = CompletableDeferred<GateResult>()
        val api = FakeApi(check = { n -> if (n == 1) allow else answer.await() })
        val m = model(api)
        val userA = listOf("client-a", "signup")
        val userB = listOf("client-b", "signup")
        m.start(userA)
        assertEquals(GateState.Allowed, m.ui.shownFor(userA))

        // The composable draws with the new key before start() runs.
        assertEquals(GateState.Loading, m.ui.shownFor(userB))
        m.start(userB)
        assertEquals(GateState.Loading, m.ui.shownFor(userB))
        answer.complete(gate(GateResult.CONSENT_REQUIRED, listOf(terms)))
        assertNotNull(m.ui.shownFor(userB) as? GateState.Consent)
        assertEquals(GateState.Loading, m.ui.shownFor(userA))
    }

    @Test
    fun returningToAnEarlierGateChecksAgain() = runTest(UnconfinedTestDispatcher()) {
        val api = FakeApi(
            check = { n ->
                when (n) {
                    1 -> allow
                    2 -> gate(GateResult.CONSENT_REQUIRED, listOf(privacy), key = "checkout")
                    else -> gate(GateResult.CONSENT_REQUIRED, listOf(doc("terms", "v-terms-2")))
                }
            },
        )
        val m = model(api)
        m.start("signup")
        assertEquals(GateState.Allowed, m.ui.shownFor("signup"))
        m.gate = "checkout"
        m.start("checkout")
        m.gate = "signup"
        m.start("signup")
        assertEquals("a new check, not the old allow", 3, api.checks)
        assertEquals(listOf("v-terms-2"), (m.ui.shownFor("signup") as GateState.Consent).res.pending.map { it.versionId })
        assertEquals(1, allowed.size)
    }

    @Test
    fun labels() {
        assertEquals("Continue", ConsentLabels.En.submit)
        assertEquals("Devam", ConsentLabels.Tr.submit)
        assertEquals("Oku", ConsentLabels.Tr.read)
        assertEquals("Okudum, kabul ediyorum.", ConsentLabels.Tr.agree)
        assertEquals("Kabul etmek için metni açıp okuyun.", ConsentLabels.Tr.readFirst)
        assertEquals("Open and read the text to accept it.", ConsentLabels.En.readFirst)
        assertEquals("1 of 2 required accepted", ConsentLabels.En.progressText(1, 2))
        assertEquals("2 of 2 required accepted", ConsentLabels.En.progressText(2, 2))
        assertEquals("2 zorunlu metinden 2 tanesi kabul edildi", ConsentLabels.Tr.progressText(2, 2))
        assertEquals("Lütfen aşağıdaki metinleri okuyup kabul edin.", ConsentLabels.Tr.intro)
        assertEquals("2 zorunlu metinden 1 tanesi kabul edildi", ConsentLabels.Tr.progressText(1, 2))
        assertEquals("Version 4 · You accepted v3", versionLine(doc("t", "v").copy(version = 4, acceptedVersion = 3), ConsentLabels.En))
        assertEquals("Sürüm 4", versionLine(doc("t", "v").copy(version = 4, acceptedVersion = 4), ConsentLabels.Tr))
        assertEquals("SÜRÜM 4 · V3 KABUL EDİLMİŞTİ", upper(versionLine(doc("t", "v").copy(version = 4, acceptedVersion = 3), ConsentLabels.Tr), "tr"))
        assertEquals("İSTEĞE BAĞLI", upper(ConsentLabels.Tr.optional, "tr"))
        assertEquals("Türkçe", languageName("tr"))
        assertEquals("English", languageName("en"))
        assertEquals("İsteğe bağlı", ConsentLabels.Tr.optional)
        assertEquals("Kabul ediyorum", ConsentLabels.Tr.acceptAndClose)
        val custom = ConsentLabels.En.copy(submit = "Next")
        assertEquals("Next", custom.submit)
        assertEquals("Before you continue", custom.title)
    }

    /** ConsentGate takes the client as built, so allowInsecureHttp passes through it unchanged. */
    @Test
    fun emulatorHostNeedsAllowInsecureHttp() {
        assertThrows(IllegalArgumentException::class.java) { ConsentClient("http://10.0.2.2:8080") { "oc_ct_1" } }
        ConsentClient("http://10.0.2.2:8080", allowInsecureHttp = true) { "oc_ct_1" }
        ConsentClient("http://10.0.2.2:8080", "oc_ct_1", allowInsecureHttp = true)
        ConsentClient("http://localhost:8080") { "oc_ct_1" }
    }
}
