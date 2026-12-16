package com.kodbrew.openconsentry

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import java.io.IOException

/**
 * Client for apps (Android, desktop) with a short-lived client token
 * (`oc_ct_…`) that your server issues with [OpenConsentry.createClientToken].
 * It acts for that one customer only. Never put a secret key in an app.
 *
 * Give the token as a fixed string, or as a function that fetches a fresh one
 * from your server. With a function, an expired token (401) is replaced once
 * and the call retried.
 *
 * ```
 * val client = ConsentClient("https://consent.example.com") { api.consentToken() }
 * val res = runCatching { client.checkGate("signup", language = "en") }.getOrNull()
 * if (!isAllowed(res)) { /* show res.pending, then client.record(...) */ }
 * ```
 *
 * Each attempt times out after `timeoutMillis` (default 5 000). A dropped
 * connection, a timeout or a 502/503/504 is retried once; a 4xx never is.
 * From Java, use [blocking] and [withTokenSupplier].
 *
 * The base URL must use https; plain http is refused unless the host is
 * localhost, 127.0.0.1 or ::1, or `allowInsecureHttp` is true.
 */
public class ConsentClient private constructor(
    baseUrl: String,
    fixedToken: String?,
    provider: (suspend () -> String)?,
    timeoutMillis: Long,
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

    /** A client that asks [tokenProvider] for a token, and again for a fresh one after a 401. */
    public constructor(
        baseUrl: String,
        timeoutMillis: Long = DEFAULT_TIMEOUT_MILLIS,
        allowInsecureHttp: Boolean = false,
        tokenProvider: suspend () -> String,
    ) : this(baseUrl, null, tokenProvider, timeoutMillis, allowInsecureHttp)

    private val lock = Mutex()
    private var cached: String? = fixedToken

    private val http: Transport = Transport(
        baseUrl,
        timeoutMillis,
        refreshOn401 = provider != null,
        token = { fresh ->
            if (provider == null) {
                fixedToken!!
            } else {
                lock.withLock {
                    val current = cached
                    if (current == null || fresh) provider().also { cached = it } else current
                }
            }
        },
        allowInsecureHttp = allowInsecureHttp,
    )

    /** Asks whether the token's customer may pass the gate. */
    public suspend fun checkGate(gate: String, language: String? = null): GateResult {
        val body = buildJsonObject { put("language", language ?: "") }
        return call("POST", "/v1/client/gates/${enc(gate)}/check", body.toString())
    }

    /** Records the customer's decisions. An idempotency key is generated when null. */
    public suspend fun record(
        decisions: List<DecisionInput>,
        gate: String? = null,
        language: String? = null,
        idempotencyKey: String? = null,
        metadata: JsonObject? = null,
    ): Receipt {
        val body = buildJsonObject {
            if (gate != null) put("gate", gate)
            if (language != null) put("language", language)
            put("decisions", json.encodeToJsonElement(ListSerializer(DecisionInput.serializer()), decisions))
            put("idempotency_key", idempotencyKey ?: newKey())
            if (metadata != null) put("metadata", metadata)
        }
        return call("POST", "/v1/client/consents", body.toString())
    }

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
        json.decodeFromString(http.request(method, path, body).ifEmpty { "{}" })

    /** The same calls as plain blocking methods, for Java. Call them off the UI thread. */
    public fun blocking(): Blocking = Blocking()

    /** Blocking versions of the [ConsentClient] calls. */
    public inner class Blocking internal constructor() {
        /** See [ConsentClient.checkGate]. */
        @JvmOverloads
        @Throws(OpenConsentryException::class, IOException::class)
        public fun checkGate(gate: String, language: String? = null): GateResult =
            runBlocking { this@ConsentClient.checkGate(gate, language) }

        /** See [ConsentClient.record]. */
        @JvmOverloads
        @Throws(OpenConsentryException::class, IOException::class)
        public fun record(
            decisions: List<DecisionInput>,
            gate: String? = null,
            language: String? = null,
            idempotencyKey: String? = null,
            metadata: JsonObject? = null,
        ): Receipt = runBlocking { this@ConsentClient.record(decisions, gate, language, idempotencyKey, metadata) }

        /** See [ConsentClient.withdraw]. */
        @JvmOverloads
        @Throws(OpenConsentryException::class, IOException::class)
        public fun withdraw(document: String, idempotencyKey: String? = null, metadata: JsonObject? = null): Receipt =
            runBlocking { this@ConsentClient.withdraw(document, idempotencyKey, metadata) }

        /** See [ConsentClient.status]. */
        @Throws(OpenConsentryException::class, IOException::class)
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
         * after a 401. The supplier runs on a background thread and may block.
         */
        @JvmStatic
        @JvmOverloads
        public fun withTokenSupplier(
            baseUrl: String,
            supplier: TokenSupplier,
            timeoutMillis: Long = DEFAULT_TIMEOUT_MILLIS,
            allowInsecureHttp: Boolean = false,
        ): ConsentClient = ConsentClient(baseUrl, timeoutMillis, allowInsecureHttp) { withContext(Dispatchers.IO) { supplier.get() } }
    }
}
