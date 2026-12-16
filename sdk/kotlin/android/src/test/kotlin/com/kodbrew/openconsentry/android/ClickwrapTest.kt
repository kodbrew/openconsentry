package com.kodbrew.openconsentry.android

import com.kodbrew.openconsentry.ClickwrapSession
import com.kodbrew.openconsentry.ConsentDocument
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.IOException

@OptIn(ExperimentalCoroutinesApi::class)
class ClickwrapTest {
    private fun sentence(parts: List<ClickwrapPart>): String =
        parts.joinToString("") { p -> if (p is ClickwrapPart.Link) "[${p.text}]" else (p as ClickwrapPart.Text).text }

    @Test
    fun englishJoinsNamesNaturally() {
        val en = ClickwrapLabels.En
        assertEquals("By tapping Buy you agree to [Terms].", sentence(clickwrapParts(en.text, "Buy", listOf("Terms"), en.and)))
        assertEquals(
            "By tapping Buy you agree to [Terms] and [Privacy].",
            sentence(clickwrapParts(en.text, "Buy", listOf("Terms", "Privacy"), en.and)),
        )
        assertEquals(
            "By tapping Buy you agree to [A], [B] and [C].",
            sentence(clickwrapParts(en.text, "Buy", listOf("A", "B", "C"), en.and)),
        )
    }

    @Test
    fun turkishJoinsNamesNaturally() {
        val tr = ClickwrapLabels.Tr
        assertEquals(
            "Satın al düğmesine dokunarak [A], [B] ve [C] metinlerini kabul etmiş olursunuz.",
            sentence(clickwrapParts(tr.text, "Satın al", listOf("A", "B", "C"), tr.and)),
        )
    }

    @Test
    fun linksCarryTheirIndexAndCustomTemplatesWork() {
        val parts = clickwrapParts("{docs} apply to {action}", "Pay", listOf("A", "B"), " & ")
        assertEquals(
            listOf(ClickwrapPart.Link(0, "A"), ClickwrapPart.Text(" & "), ClickwrapPart.Link(1, "B"), ClickwrapPart.Text(" apply to Pay")),
            parts,
        )
    }

    private fun doc(key: String) = ConsentDocument(document = key, title = "T $key", bodyHtml = "<p>$key</p>")

    @Test
    fun aDocumentCountsAsOpenedOnlyOncePresented() = runTest {
        val session = ClickwrapSession()
        val gate = CompletableDeferred<Unit>()
        val asked = mutableListOf<String>()
        val reader = DocumentReader(this, { key, version, lang ->
            asked += "$key/$version/$lang"
            gate.await()
            doc(key)
        }, session)
        reader.language = "tr"
        reader.openDocument("terms")
        advanceUntilIdle()
        assertTrue(reader.isLoading)
        assertNull(reader.document)
        gate.complete(Unit)
        advanceUntilIdle()
        assertFalse(reader.isLoading)
        assertEquals("terms", reader.document!!.document)
        assertEquals(listOf("terms/null/tr"), asked)
        assertTrue(session.openedDocuments.isEmpty())
        reader.presented(reader.document!!)
        assertEquals(setOf("terms"), session.openedDocuments)
        reader.close()
        assertNull(reader.document)
    }

    @Test
    fun aFailedFetchShowsNothingAndReportsTheError() = runTest {
        val session = ClickwrapSession()
        val errors = mutableListOf<Throwable>()
        val reader = DocumentReader(this, { _, _, _ -> throw IOException("offline") }, session)
        reader.onError = { errors += it }
        reader.openDocument("terms", version = 2, language = "en")
        advanceUntilIdle()
        assertNull(reader.document)
        assertFalse(reader.isLoading)
        assertEquals("offline", errors.single().message)
        assertTrue(session.openedDocuments.isEmpty())
    }

    @Test
    fun aNewerOpenReplacesAPendingOne() = runTest {
        val session = ClickwrapSession()
        val slow = CompletableDeferred<Unit>()
        val reader = DocumentReader(this, { key, _, _ ->
            if (key == "slow") slow.await()
            doc(key)
        }, session)
        reader.openDocument("slow")
        reader.openDocument("fast")
        advanceUntilIdle()
        slow.complete(Unit)
        advanceUntilIdle()
        assertEquals("fast", reader.document!!.document)
    }
}
