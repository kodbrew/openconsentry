package com.kodbrew.openconsentry

import kotlinx.coroutines.runBlocking
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.Serializable
import java.io.IOException

/**
 * Server-side client for the OpenConsentry consent API, with a secret key
 * (`oc_live_…` or `oc_test_…`). Keep the key on your server; for apps, issue a
 * short-lived token with [createClientToken] and use [ConsentClient].
 *
 * The server decides. Ask a gate before the protected step and continue only
 * on an explicit allow; errors and timeouts count as "not allowed":
 *
 * ```
 * val oc = OpenConsentry("https://consent.example.com", System.getenv("OPENCONSENTRY_KEY"))
 * val res = runCatching { oc.checkGate("signup", user.id) }.getOrNull()
 * if (!isAllowed(res)) { /* show res.pending, then oc.record(...) */ }
 * ```
 *
 * Each attempt times out after [timeoutMillis] (default 5 000). A dropped
 * connection, a timeout or a 502/503/504 is retried once; a 4xx never is.
 * From Java, use [blocking].
 *
 * [baseUrl] must use https; plain http is refused unless the host is
 * localhost, 127.0.0.1 or ::1, or [allowInsecureHttp] is true.
 */
public class OpenConsentry @JvmOverloads public constructor(
    baseUrl: String,
    apiKey: String,
    timeoutMillis: Long = DEFAULT_TIMEOUT_MILLIS,
    allowInsecureHttp: Boolean = false,
) {
    private val http: Transport

    init {
        require(apiKey.isNotEmpty()) { "OpenConsentry: apiKey is required" }
        http = Transport(baseUrl, timeoutMillis, refreshOn401 = false, token = { apiKey }, allowInsecureHttp = allowInsecureHttp)
    }

    /** Asks whether the customer may pass the gate. */
    public suspend fun checkGate(gate: String, customer: String, language: String? = null): GateResult {
        val body = buildJsonObject {
            put("customer", customer)
            if (language != null) put("language", language)
        }
        return call("POST", "/v1/gates/${enc(gate)}/check", body.toString())
    }

    /** Records the customer's decisions as evidence. An idempotency key is generated when null. */
    public suspend fun record(input: RecordInput): Receipt {
        val body = input.copy(idempotencyKey = input.idempotencyKey ?: newKey())
        return call("POST", "/v1/consents", json.encodeToString(RecordInput.serializer(), body))
    }

    /** Records that the customer withdrew their acceptance of a document. */
    public suspend fun withdraw(input: WithdrawInput): Receipt {
        val body = input.copy(idempotencyKey = input.idempotencyKey ?: newKey())
        return call("POST", "/v1/consents/withdraw", json.encodeToString(WithdrawInput.serializer(), body))
    }

    /** Which version of each document the customer accepted, and whether it is current. */
    public suspend fun customer(id: String): CustomerStatus = call("GET", "/v1/customers/${enc(id)}")

    /** Creates the customer if needed and sets display data shown in the panel. Null fields are left as they are. */
    public suspend fun updateCustomer(id: String, displayName: String? = null, email: String? = null): Customer {
        val body = buildJsonObject {
            if (displayName != null) put("display_name", displayName)
            if (email != null) put("email", email)
        }
        return call("PUT", "/v1/customers/${enc(id)}", body.toString())
    }

    /** Removes the customer's personal data; decisions stay as unlinked evidence. Cannot be undone. */
    public suspend fun eraseCustomer(id: String) {
        http.request("DELETE", "/v1/customers/${enc(id)}")
    }

    /** Every decision the customer made, oldest first. */
    public suspend fun customerEvents(id: String): List<ConsentEvent> =
        call<EventList>("GET", "/v1/customers/${enc(id)}/events").events

    /** The customer's evidence bundle with chain verification, for an audit or data request. */
    public suspend fun exportCustomer(id: String): JsonElement =
        json.parseToJsonElement(http.request("GET", "/v1/customers/${enc(id)}/export").ifEmpty { "{}" })

    /** A short-lived token that lets an app act for this customer only. */
    public suspend fun createClientToken(customer: String): ClientToken {
        val body = buildJsonObject { put("customer", customer) }
        return call("POST", "/v1/client-tokens", body.toString())
    }

    /**
     * Imports past decisions (needs a key created for import). At most 1000
     * events per call; re-sending the same ids stores nothing new.
     */
    public suspend fun importEvents(system: String, events: List<ImportEvent>): ImportResult {
        val body = buildJsonObject {
            put("system", system)
            put("events", json.encodeToJsonElement(ListSerializer(ImportEvent.serializer()), events))
        }
        return call("POST", "/v1/import/events", body.toString())
    }

    /** Documents in effect, without their text. */
    public suspend fun documents(language: String? = null): List<ConsentDocument> =
        call<DocumentList>("GET", "/v1/documents${lang(language)}").documents

    /** The version of a document in effect, with its text. */
    public suspend fun document(key: String, language: String? = null): ConsentDocument =
        call("GET", "/v1/documents/${enc(key)}${lang(language)}")

    /** A specific published version, with its text. */
    public suspend fun documentVersion(key: String, version: Int, language: String? = null): ConsentDocument =
        call("GET", "/v1/documents/${enc(key)}/versions/$version${lang(language)}")

    private suspend inline fun <reified T> call(method: String, path: String, body: String? = null): T =
        json.decodeFromString(http.request(method, path, body).ifEmpty { "{}" })

    /** The same calls as plain blocking methods, for Java. Call them off the UI thread. */
    public fun blocking(): Blocking = Blocking()

    /**
     * Blocking versions of the [OpenConsentry] calls. Each method waits for the
     * answer, including the one retry, and throws what the suspend call throws.
     */
    public inner class Blocking internal constructor() {
        /** See [OpenConsentry.checkGate]. */
        @JvmOverloads
        @Throws(OpenConsentryException::class, IOException::class)
        public fun checkGate(gate: String, customer: String, language: String? = null): GateResult =
            runBlocking { this@OpenConsentry.checkGate(gate, customer, language) }

        /** See [OpenConsentry.record]. */
        @Throws(OpenConsentryException::class, IOException::class)
        public fun record(input: RecordInput): Receipt = runBlocking { this@OpenConsentry.record(input) }

        /** See [OpenConsentry.withdraw]. */
        @Throws(OpenConsentryException::class, IOException::class)
        public fun withdraw(input: WithdrawInput): Receipt = runBlocking { this@OpenConsentry.withdraw(input) }

        /** See [OpenConsentry.customer]. */
        @Throws(OpenConsentryException::class, IOException::class)
        public fun customer(id: String): CustomerStatus = runBlocking { this@OpenConsentry.customer(id) }

        /** See [OpenConsentry.updateCustomer]. */
        @JvmOverloads
        @Throws(OpenConsentryException::class, IOException::class)
        public fun updateCustomer(id: String, displayName: String? = null, email: String? = null): Customer =
            runBlocking { this@OpenConsentry.updateCustomer(id, displayName, email) }

        /** See [OpenConsentry.eraseCustomer]. */
        @Throws(OpenConsentryException::class, IOException::class)
        public fun eraseCustomer(id: String): Unit = runBlocking { this@OpenConsentry.eraseCustomer(id) }

        /** See [OpenConsentry.customerEvents]. */
        @Throws(OpenConsentryException::class, IOException::class)
        public fun customerEvents(id: String): List<ConsentEvent> = runBlocking { this@OpenConsentry.customerEvents(id) }

        /** See [OpenConsentry.exportCustomer]. */
        @Throws(OpenConsentryException::class, IOException::class)
        public fun exportCustomer(id: String): JsonElement = runBlocking { this@OpenConsentry.exportCustomer(id) }

        /** See [OpenConsentry.createClientToken]. */
        @Throws(OpenConsentryException::class, IOException::class)
        public fun createClientToken(customer: String): ClientToken =
            runBlocking { this@OpenConsentry.createClientToken(customer) }

        /** See [OpenConsentry.importEvents]. */
        @Throws(OpenConsentryException::class, IOException::class)
        public fun importEvents(system: String, events: List<ImportEvent>): ImportResult =
            runBlocking { this@OpenConsentry.importEvents(system, events) }

        /** See [OpenConsentry.documents]. */
        @JvmOverloads
        @Throws(OpenConsentryException::class, IOException::class)
        public fun documents(language: String? = null): List<ConsentDocument> =
            runBlocking { this@OpenConsentry.documents(language) }

        /** See [OpenConsentry.document]. */
        @JvmOverloads
        @Throws(OpenConsentryException::class, IOException::class)
        public fun document(key: String, language: String? = null): ConsentDocument =
            runBlocking { this@OpenConsentry.document(key, language) }

        /** See [OpenConsentry.documentVersion]. */
        @JvmOverloads
        @Throws(OpenConsentryException::class, IOException::class)
        public fun documentVersion(key: String, version: Int, language: String? = null): ConsentDocument =
            runBlocking { this@OpenConsentry.documentVersion(key, version, language) }
    }
}

@Serializable
internal class EventList(val events: List<ConsentEvent> = emptyList())

@Serializable
internal class DocumentList(val documents: List<ConsentDocument> = emptyList())
