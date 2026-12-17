package com.kodbrew.openconsentry.android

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
import com.kodbrew.openconsentry.ConsentClient
import com.kodbrew.openconsentry.ConsentDocument
import com.kodbrew.openconsentry.ConsentTheme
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
 * A document shown in the reader counts as opened: it is added to
 * [ConsentClient.openedDocuments], which [ConsentClient.recordClickwrap]
 * sends.
 */
@Stable
public class DocumentReader internal constructor(
    private val scope: CoroutineScope,
    private val fetch: suspend (key: String, version: Int?, language: String?) -> ConsentDocument,
    private val markOpened: (key: String) -> Unit,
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

    /** The last fetch's failure, shown in the reader with Try again; null otherwise. */
    public var error: Throwable? by mutableStateOf(null)
        private set

    private var lastRequest: Triple<String, Int?, String?>? = null

    /**
     * Fetches the document [key] and shows it in the reader, which opens at
     * once with a loading state. Without [language], the reader's. A failure
     * goes to the reader's onError and shows an error with Try again.
     */
    public fun openDocument(key: String, version: Int? = null, language: String? = null) {
        job?.cancel()
        isLoading = true
        error = null
        lastRequest = Triple(key, version, language)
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
                if (job === me) {
                    error = e
                    onError?.invoke(e)
                }
            } finally {
                if (job === me) isLoading = false
            }
        }
        job = self
        self.start()
    }

    /** Fetches the last document again, after an error. */
    public fun retry() {
        lastRequest?.let { (key, version, language) -> openDocument(key, version, language) }
    }

    /** Closes the reader. */
    public fun close() {
        job?.cancel()
        job = null
        isLoading = false
        error = null
        document = null
    }

    /** Whether the reader is on screen: a document, its loading or its error. */
    internal val isShown: Boolean
        get() = document != null || isLoading || error != null

    /** The theme of the last document shown, for the loading and error states of the next one. */
    internal var lastTheme: ConsentTheme? = null
        private set

    /** Called once the reader is on screen with [doc]: only then it counts as opened. */
    internal fun presented(doc: ConsentDocument) {
        lastTheme = doc.theme
        markOpened(doc.document)
    }
}

/**
 * A [DocumentReader] for [client], kept for as long as the call site lives.
 *
 * @param language Language of the texts (default: the workspace's).
 * @param onError Called when a document cannot be fetched; the reader shows an error with Try again.
 */
@Composable
public fun rememberDocumentReader(
    client: ConsentClient,
    language: String? = null,
    onError: ((Throwable) -> Unit)? = null,
): DocumentReader {
    val scope = rememberCoroutineScope()
    val reader = remember(client, scope) {
        DocumentReader(scope, { key, version, lang -> client.getDocument(key, version, lang) }, client::markDocumentOpened)
    }
    val latestOnError by rememberUpdatedState(onError)
    reader.language = language
    reader.onError = { latestOnError?.invoke(it) }
    return reader
}

/**
 * Shows [reader]'s document in the consent gate's reader, with only Close:
 * full screen under 600 dp, a dialog from 600 dp. It opens as soon as
 * [DocumentReader.openDocument] is called, with a loading state, and shows an
 * error with Try again when the fetch fails. Put it once on the screen.
 *
 * @param theme Colours, corner radius and font; per value over the workspace's Appearance and the defaults.
 */
@Composable
public fun DocumentReaderSheet(
    reader: DocumentReader,
    labels: ConsentLabels = ConsentLabels.En,
    theme: OpenConsentryTheme = LocalOpenConsentryTheme.current,
) {
    if (!reader.isShown) return
    val doc = reader.document
    ProvideOcTheme(theme, doc?.theme ?: reader.lastTheme) {
        ReaderDialog(onClose = reader::close) { wide ->
            val content = when {
                doc != null -> ReaderContent.Text(doc)
                reader.error != null -> ReaderContent.Failed(reader::retry)
                else -> ReaderContent.Loading
            }
            ReaderBody(content, labels, reader::close, accept = null, wide = wide)
        }
    }
    if (doc != null) LaunchedEffect(doc) { reader.presented(doc) }
}

/** The earlier signature: [accentColor] sets the accent in both modes. */
@Deprecated("Use theme = OpenConsentryTheme(light = OpenConsentryColors(accent = …), dark = OpenConsentryColors(accent = …)).")
@Composable
public fun DocumentReaderSheet(reader: DocumentReader, labels: ConsentLabels = ConsentLabels.En, accentColor: Color) {
    DocumentReaderSheet(reader, labels, LocalOpenConsentryTheme.current.withAccent(accentColor))
}
