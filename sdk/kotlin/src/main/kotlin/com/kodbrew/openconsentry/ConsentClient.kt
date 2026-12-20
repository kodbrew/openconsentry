package com.kodbrew.openconsentry

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Deferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.TimeoutCancellationException
import kotlinx.coroutines.async
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.runInterruptible
import kotlinx.coroutines.withTimeout
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.serializer

/**
 * Client for apps (Android, desktop) with a short-lived client token
 * (`oc_ct_…`) that your server issues with [OpenConsentry.createClientToken].
 * It acts for that one customer only. Never put a secret key in an app: a
 * token that does not start with `oc_ct_` is refused before anything is sent.
 *
 * Give the token as a fixed string, or as a function that fetches a fresh one
 * from your server. With a function, an expired token (401) is replaced once
 * and the call retried; calls that need a token at the same time share one
 * call of the function.
 *
 * ```
 * val client = ConsentClient("https://consent.example.com") { api.consentToken() }
 * val res = runCatching { client.checkGate("signup", language = "en") }.getOrNull()
 * if (!isAllowed(res)) { /* show res?.pending, then client.record(...) */ }
 * ```
 *
 * Each HTTP attempt times out after `timeoutMillis` (default 5 000), and so
 * does each call of the token function, separately. A dropped connection, a
 * timeout or a 502/503/504 is retried once. A 4xx is not retried, with one
 * exception: with a token function, a 401 is retried once with a fresh token.
 * Every failure is a [ConsentException]. From Java, use [blocking] and
 * [withTokenSupplier].
 *
 * The base URL must use https; plain http is refused unless the host is
 * localhost, 127.0.0.1 or ::1, or `allowInsecureHttp` is true.
 */
public class ConsentClient private constructor(
    baseUrl: String,
    fixedToken: String?,
    private val provider: (suspend () -> String)?,
    private val timeoutMillis: Long,
    allowInsecureHttp: Boolean,
) {
    /** A client with a fixed token. */
    @JvmOverloads
    public constructor(
        baseUrl: String,
        token: String,
        timeoutMillis: Long = DEFAULT_TIMEOUT_MILLIS,
        allowInsecureHttp: Boolean = false,
    ) : this(baseUrl, token, null, timeoutMillis, allowInsecureHttp)

    /**
     * A client that asks [tokenProvider] for a token, and again for a fresh one
     * after a 401. The function runs on a background thread (Dispatchers.IO)
     * and may block; a call that runs longer than `timeoutMillis` is given up
     * on and cancelled, and the next call that needs a token asks it again.
     * Make it throw when your backend answers an error.
     */
    public constructor(
        baseUrl: String,
        timeoutMillis: Long = DEFAULT_TIMEOUT_MILLIS,
        allowInsecureHttp: Boolean = false,
        tokenProvider: suspend () -> String,
    ) : this(baseUrl, null, tokenProvider, timeoutMillis, allowInsecureHttp)

    private val lock = Any()
    private var cached: String? = fixedToken
    private var pending: Deferred<String>? = null
    // The token function may block (a plain HTTP call in a suspend lambda), so it runs on the IO threads.
    private val tokenScope = CoroutineScope(SupervisorJob() + Dispatchers.IO)

    private val http: Transport = Transport(
        baseUrl,
        timeoutMillis,
        refreshOn401 = provider != null,
        token = ::token,
        allowInsecureHttp = allowInsecureHttp,
    )

    /**
     * The cached token, unless a 401 just [rejected] it; else one shared call
     * of the token function. The wait is bounded even when the function
     * ignores cancellation: a caller that gives up cancels the shared call and
     * stops sharing it, so the next call asks the function again. Every other
     * caller waiting on that call then fails with `timeout` too, so one that
     * joined later can get `timeout` before its own timeout has run out.
     */
    private suspend fun token(rejected: String?): String {
        val fetch = synchronized(lock) {
            val current = cached
            if (current != null && current != rejected) return checkToken(current)
            pending ?: tokenScope.async { fetchToken() }.also { pending = it }
        }
        val token = try {
            withTimeoutOrNull(timeoutMillis) { fetch.await() }
        } catch (e: CancellationException) {
            // The caller's own cancellation goes on as it is. Any other one came
            // out of the shared call: another caller gave up on it (a timeout),
            // or the token function threw it.
            currentCoroutineContext().ensureActive()
            throw if (fetch.isCancelled) tokenTimeout(e) else tokenFailed(e)
        }
        if (token == null) {
            synchronized(lock) { if (pending === fetch) pending = null }
            fetch.cancel()
            throw tokenTimeout(null)
        }
        return token
    }

    private suspend fun fetchToken(): String = try {
        val token = try {
            withTimeout(timeoutMillis) { provider!!() }
        } catch (e: TimeoutCancellationException) {
            throw tokenTimeout(e)
        } catch (e: CancellationException) {
            // This call was cancelled (every caller gave up): stop. Otherwise the
            // token function threw it itself, which is a failure like any other.
            currentCoroutineContext().ensureActive()
            throw tokenFailed(e)
        } catch (e: ConsentException) {
            throw e
        } catch (e: Throwable) { // an Error too, such as TODO()'s NotImplementedError
            throw tokenFailed(e)
        }
        // A call that was given up on never replaces the cached token.
        currentCoroutineContext().ensureActive()
        checkToken(token).also { synchronized(lock) { cached = it } }
    } finally {
        val me = currentCoroutineContext()[Job]
        synchronized(lock) { if (pending === me) pending = null }
    }

    private fun tokenFailed(cause: Throwable) =
        ConsentException(0, ConsentException.TOKEN_PROVIDER, "OpenConsentry: the token function failed: $cause", cause = cause)

    private fun tokenTimeout(cause: Throwable?) =
        ConsentException(0, ConsentException.TIMEOUT, "OpenConsentry: no token from the token function within $timeoutMillis ms", cause = cause)

    /** Asks whether the token's customer may pass the gate. */
    public suspend fun checkGate(gate: String, language: String? = null): GateResult {
        val body = buildJsonObject { if (language != null) put("language", language) }
        return call("POST", "/v1/client/gates/${enc(gate)}/check", body.toString())
    }

    /**
     * Records the customer's decisions. An idempotency key is generated when
     * null; pass the same key to retry the same request, so it is never
     * recorded twice.
     */
    public suspend fun record(
        decisions: List<DecisionInput>,
        gate: String? = null,
        language: String? = null,
        idempotencyKey: String? = null,
        metadata: JsonObject? = null,
        presentation: Presentation? = null,
    ): Receipt {
        val body = buildJsonObject {
            if (gate != null) put("gate", gate)
            if (language != null) put("language", language)
            put("decisions", json.encodeToJsonElement(ListSerializer(DecisionInput.serializer()), decisions))
            put("idempotency_key", idempotencyKey ?: newKey())
            if (metadata != null) put("metadata", metadata)
            if (presentation != null) put("presentation", json.encodeToJsonElement(Presentation.serializer(), presentation))
        }
        return call("POST", "/v1/client/consents", body.toString())
    }

    private val opened = LinkedHashSet<String>()

    /**
     * Keys of the documents the customer opened in this session, in the order
     * first opened. The Android reader (`openDocument`) adds to it once a
     * document is on screen; [recordClickwrap] sends the ones it records as
     * `opened_documents`. It belongs to this client object only.
     */
    public val openedDocuments: Set<String>
        get() = synchronized(opened) { LinkedHashSet(opened) }

    /** Notes that the customer opened [document] (a key), for a reader you built yourself. */
    public fun markDocumentOpened(document: String) {
        synchronized(opened) { opened.add(document) }
    }

    /** Forgets the opened documents, for example when another customer signs in on the same client. */
    public fun resetOpenedDocuments() {
        synchronized(opened) { opened.clear() }
    }

    /**
     * Records acceptance of the gate's pending contracts and notices by a tap
     * on a purchase button ("clickwrap"). Call it when the customer taps the
     * button, with the gate result the footer showed.
     *
     * It sends a `presentation` with the button's label, the surface and, as
     * `opened_documents`, those of these documents that are in
     * [openedDocuments]. With nothing to accept it sends nothing and returns
     * an empty receipt.
     *
     * @param gate The gate check whose documents were shown next to the button.
     * @param actionLabel The button's text, for example "Buy". At most 80 characters.
     * @param surface Where the button is, for example "paywall". At most 40 characters of a-z, 0-9, _ and -.
     * @param language Language of the texts shown; default the gate check's.
     * @throws ConsentRequiresExplicitException when the gate also has pending
     *   documents that need explicit consent. Nothing is sent; show those with
     *   a consent form first.
     */
    public suspend fun recordClickwrap(
        gate: GateResult,
        actionLabel: String,
        surface: String,
        language: String? = null,
        idempotencyKey: String? = null,
        metadata: JsonObject? = null,
    ): Receipt {
        val explicit = explicitDocuments(gate)
        if (explicit.isNotEmpty()) throw ConsentRequiresExplicitException(explicit.map { it.document })
        val docs = clickwrapDocuments(gate)
        if (docs.isEmpty()) return Receipt()
        return record(
            decisions = docs.map(::accepting),
            gate = gate.gate.ifEmpty { null },
            language = language ?: gate.language.ifEmpty { null },
            idempotencyKey = idempotencyKey,
            metadata = metadata,
            presentation = Presentation(
                method = Presentation.CLICKWRAP,
                actionLabel = actionLabel,
                surface = surface,
                // The server accepts only keys among the recorded documents.
                openedDocuments = docs.map { it.document }.filter { it in openedDocuments },
            ),
        )
    }

    /**
     * One document of the workspace with its text, as the customer would read
     * it, and the versions in effect. Without [version], the current one.
     *
     * @param key The document's key, for example `"terms"`.
     * @param version A version number in effect; others answer 404 `not_found`.
     * @param language Language of the text (default: the workspace's).
     */
    public suspend fun getDocument(key: String, version: Int? = null, language: String? = null): ConsentDocument {
        val query = listOfNotNull(
            version?.let { "version=$it" },
            language?.takeIf { it.isNotEmpty() }?.let { "language=${enc(it)}" },
        ).joinToString("&")
        return call("GET", "/v1/client/documents/${enc(key)}" + if (query.isEmpty()) "" else "?$query")
    }

    /** The document's public web page, or null when its public link is off or the server has neither OC_PUBLIC_URL nor OC_PUBLIC_DOCS_URL. */
    public suspend fun documentUrl(key: String): String? = getDocument(key).publicUrl

    /** Withdraws the customer's acceptance of a document. An idempotency key is generated when null. */
    public suspend fun withdraw(document: String, idempotencyKey: String? = null, metadata: JsonObject? = null): Receipt {
        val body = buildJsonObject {
            put("document", document)
            put("idempotency_key", idempotencyKey ?: newKey())
            if (metadata != null) put("metadata", metadata)
        }
        return call("POST", "/v1/client/consents/withdraw", body.toString())
    }

    /** Which version of each document the customer accepted, and whether it is current. */
    public suspend fun status(): CustomerStatus = call("GET", "/v1/client/status")

    private suspend inline fun <reified T> call(method: String, path: String, body: String? = null): T =
        http.call(method, path, body, serializer<T>())

    /**
     * The same calls as plain blocking methods, for Java. Each one blocks its
     * thread until the answer, with the token fetch and the retries: several
     * times `timeoutMillis` in the worst case. Never call them on Android's
     * main thread, which would freeze the app (ANR); use a worker thread, or
     * the suspend calls from a coroutine.
     */
    public fun blocking(): Blocking = Blocking()

    /** Blocking versions of the [ConsentClient] calls. */
    public inner class Blocking internal constructor() {
        /** See [ConsentClient.checkGate]. */
        @JvmOverloads
        @Throws(ConsentException::class)
        public fun checkGate(gate: String, language: String? = null): GateResult =
            runBlocking { this@ConsentClient.checkGate(gate, language) }

        /** See [ConsentClient.record]. */
        @JvmOverloads
        @Throws(ConsentException::class)
        public fun record(
            decisions: List<DecisionInput>,
            gate: String? = null,
            language: String? = null,
            idempotencyKey: String? = null,
            metadata: JsonObject? = null,
            presentation: Presentation? = null,
        ): Receipt = runBlocking { this@ConsentClient.record(decisions, gate, language, idempotencyKey, metadata, presentation) }

        /** See [ConsentClient.recordClickwrap]. */
        @JvmOverloads
        @Throws(ConsentException::class)
        public fun recordClickwrap(
            gate: GateResult,
            actionLabel: String,
            surface: String,
            language: String? = null,
            idempotencyKey: String? = null,
            metadata: JsonObject? = null,
        ): Receipt = runBlocking {
            this@ConsentClient.recordClickwrap(gate, actionLabel, surface, language, idempotencyKey, metadata)
        }

        /** See [ConsentClient.getDocument]. */
        @JvmOverloads
        @Throws(ConsentException::class)
        public fun getDocument(key: String, version: Int? = null, language: String? = null): ConsentDocument =
            runBlocking { this@ConsentClient.getDocument(key, version, language) }

        /** See [ConsentClient.documentUrl]. */
        @Throws(ConsentException::class)
        public fun documentUrl(key: String): String? = runBlocking { this@ConsentClient.documentUrl(key) }

        /** See [ConsentClient.withdraw]. */
        @JvmOverloads
        @Throws(ConsentException::class)
        public fun withdraw(document: String, idempotencyKey: String? = null, metadata: JsonObject? = null): Receipt =
            runBlocking { this@ConsentClient.withdraw(document, idempotencyKey, metadata) }

        /** See [ConsentClient.status]. */
        @Throws(ConsentException::class)
        public fun status(): CustomerStatus = runBlocking { this@ConsentClient.status() }
    }

    /** Fetches a client token from your server, blocking. For Java; see [withTokenSupplier]. */
    public fun interface TokenSupplier {
        @Throws(Exception::class)
        public fun get(): String
    }

    public companion object {
        /**
         * A client that calls [supplier] for a token, and again for a fresh one
         * after a 401. The supplier runs on a background thread and may block;
         * it is interrupted when it runs out of time. Make it throw when your
         * backend answers an error.
         */
        @JvmStatic
        @JvmOverloads
        public fun withTokenSupplier(
            baseUrl: String,
            supplier: TokenSupplier,
            timeoutMillis: Long = DEFAULT_TIMEOUT_MILLIS,
            allowInsecureHttp: Boolean = false,
        ): ConsentClient = ConsentClient(baseUrl, timeoutMillis, allowInsecureHttp) { runInterruptible(Dispatchers.IO) { supplier.get() } }
    }
}

/** Refuses anything but a client token, so a secret key never leaves an app. The token itself is never in the message. */
private fun checkToken(token: String): String {
    if (!token.startsWith("oc_ct_")) {
        throw ConsentException(
            0,
            ConsentException.INVALID_TOKEN,
            "OpenConsentry: ConsentClient takes a client token (oc_ct_…) from your backend, and this token does not start " +
                "with oc_ct_. Never put a secret key in an app.",
        )
    }
    return token
}
