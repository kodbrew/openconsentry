package com.kodbrew.openconsentry.android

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
class DocumentReaderTest {
    private fun doc(key: String) = ConsentDocument(document = key, title = "T $key", bodyHtml = "<p>$key</p>")

    @Test
    fun aDocumentCountsAsOpenedOnlyOncePresented() = runTest {
        val opened = mutableListOf<String>()
        val gate = CompletableDeferred<Unit>()
        val asked = mutableListOf<String>()
        val reader = DocumentReader(this, { key, version, lang ->
            asked += "$key/$version/$lang"
            gate.await()
            doc(key)
        }, { opened += it })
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
        assertTrue(opened.isEmpty())
        reader.presented(reader.document!!)
        assertEquals(listOf("terms"), opened)
        reader.close()
        assertNull(reader.document)
    }

    @Test
    fun aFailedFetchShowsNothingAndReportsTheError() = runTest {
        val opened = mutableListOf<String>()
        val errors = mutableListOf<Throwable>()
        val reader = DocumentReader(this, { _, _, _ -> throw IOException("offline") }, { opened += it })
        reader.onError = { errors += it }
        reader.openDocument("terms", version = 2, language = "en")
        advanceUntilIdle()
        assertNull(reader.document)
        assertFalse(reader.isLoading)
        assertEquals("offline", errors.single().message)
        assertTrue(opened.isEmpty())
    }

    @Test
    fun aNewerOpenReplacesAPendingOne() = runTest {
        val opened = mutableListOf<String>()
        val slow = CompletableDeferred<Unit>()
        val reader = DocumentReader(this, { key, _, _ ->
            if (key == "slow") slow.await()
            doc(key)
        }, { opened += it })
        reader.openDocument("slow")
        reader.openDocument("fast")
        advanceUntilIdle()
        slow.complete(Unit)
        advanceUntilIdle()
        assertEquals("fast", reader.document!!.document)
    }
}
