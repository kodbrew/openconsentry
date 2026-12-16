package com.kodbrew.openconsentry.android

import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.graphics.Color
import com.kodbrew.openconsentry.ClickwrapSession
import com.kodbrew.openconsentry.ConsentClient
import com.kodbrew.openconsentry.ConsentDocument
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch

/**
 * Opens single documents in the SDK's reader, the same one the consent gate
 * uses, without an Accept button. Get one with [rememberDocumentReader], put
 * [DocumentReaderSheet] once on the screen, and call [openDocument]:
 *
 * ```
 * val reader = rememberDocumentReader(client)
 * DocumentReaderSheet(reader)
 * TextButton(onClick = { reader.openDocument("terms") }) { Text("Terms of use") }
 * ```
 *
 * A document shown in the reader counts as opened for
 * [ConsentClient.recordClickwrap] (in [ConsentClient.clickwrap]).
 */
@Stable
public class DocumentReader internal constructor(
    private val scope: CoroutineScope,
    private val fetch: suspend (key: String, version: Int?, language: String?) -> ConsentDocument,
    private val session: ClickwrapSession,
) {
    internal var language: String? = null
    internal var onError: ((Throwable) -> Unit)? = null
    private var job: Job? = null

    /** The document in the reader, or null. */
    public var document: ConsentDocument? by mutableStateOf(null)
        private set

    /** True while a document is being fetched. */
    public var isLoading: Boolean by mutableStateOf(false)
        private set

    /**
     * Fetches the document [key] and shows it in the reader. Without
     * [language], the reader's language (the footer passes the gate's). A
     * failure goes to the reader's onError and shows nothing.
     */
    public fun openDocument(key: String, version: Int? = null, language: String? = null) {
        job?.cancel()
        isLoading = true
        val lang = language ?: this.language
        // Started after it is stored, so an older fetch can tell it was replaced.
        val self = scope.launch(start = CoroutineStart.LAZY) {
            val me = coroutineContext[Job]
            try {
                val doc = fetch(key, version, lang)
                if (job === me) document = doc
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                if (job === me) onError?.invoke(e)
            } finally {
                if (job === me) isLoading = false
            }
        }
        job = self
        self.start()
    }

    /** Closes the reader. */
    public fun close() {
        job?.cancel()
        job = null
        isLoading = false
        document = null
    }

    /** Called once the reader is on screen with [doc]: only then it counts as opened. */
    internal fun presented(doc: ConsentDocument) {
        session.markOpened(doc.document)
    }
}

/**
 * A [DocumentReader] for [client], kept for as long as the call site lives.
 *
 * @param language Language of the texts (default: the workspace's).
 * @param onError Called when a document cannot be fetched; nothing is shown.
 */
@Composable
public fun rememberDocumentReader(
    client: ConsentClient,
    language: String? = null,
    onError: ((Throwable) -> Unit)? = null,
): DocumentReader {
    val scope = rememberCoroutineScope()
    val reader = remember(client, scope) {
        DocumentReader(scope, { key, version, lang -> client.getDocument(key, version, lang) }, client.clickwrap)
    }
    val latestOnError by rememberUpdatedState(onError)
    reader.language = language
    reader.onError = { latestOnError?.invoke(it) }
    return reader
}

/**
 * Shows [reader]'s document, when there is one, in a full-screen sheet: the
 * consent gate's reader with only a close button. Put it once on the screen.
 *
 * @param accentColor Colour of the close button and links; the same default and dark-theme rule as [ConsentGate].
 */
@Composable
public fun DocumentReaderSheet(
    reader: DocumentReader,
    labels: ClickwrapLabels = ClickwrapLabels.En,
    accentColor: Color = Color.Unspecified,
) {
    val doc = reader.document ?: return
    val dark = MaterialTheme.colorScheme.surface.isDark()
    Reader(
        doc = doc,
        closeLabel = labels.close,
        style = accentStyle(accentColor, dark),
        dark = dark,
        onClose = reader::close,
    )
    LaunchedEffect(doc) { reader.presented(doc) }
}
