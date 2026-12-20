package com.kodbrew.openconsentry

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.DeserializationStrategy
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import java.io.ByteArrayOutputStream
import java.io.IOException
import java.io.InputStream
import java.net.HttpURLConnection
import java.net.SocketTimeoutException
import java.net.URI
import java.net.URL
import java.util.UUID
import java.util.concurrent.atomic.AtomicBoolean

internal val json: Json = Json {
    ignoreUnknownKeys = true
    explicitNulls = false
    coerceInputValues = true
    encodeDefaults = false
}

internal const val DEFAULT_TIMEOUT_MILLIS: Long = 5_000

/** This library's version, sent in the User-Agent. The build checks that it matches the published version. */
internal const val SDK_VERSION: String = "0.2.0"

internal const val USER_AGENT: String = "openconsentry-kotlin/$SDK_VERSION"

private const val MAX_BODY_BYTES = 16 shl 20

/**
 * Sends requests. Each attempt is bounded by [timeoutMillis] as a whole. A
 * dropped connection, a timeout or an unavailable server (502, 503, 504) is
 * retried once; writes carry an idempotency key in the body, so a retry never
 * records twice. Other answers, a 3xx included, are never retried.
 *
 * [token] returns the bearer token; `rejected` is the token a 401 just
 * refused, so a fresh one is needed. When [refreshOn401] is set, a 401 asks
 * for a fresh token and tries once more. Every failure is a [ConsentException].
 */
internal class Transport(
    baseUrl: String,
    private val timeoutMillis: Long,
    private val refreshOn401: Boolean,
    private val token: suspend (rejected: String?) -> String,
    allowInsecureHttp: Boolean = false,
) {
    private val base = baseUrl.trimEnd('/')

    init {
        require(timeoutMillis > 0) { "timeoutMillis must be positive" }
        checkBaseUrl(base, allowInsecureHttp)
    }

    /** Sends the request and decodes a 2xx answer with [deserializer]. */
    suspend fun <T> call(method: String, path: String, body: String?, deserializer: DeserializationStrategy<T>): T {
        val text = request(method, path, body)
        return try {
            json.decodeFromString(deserializer, text.ifEmpty { "{}" })
        } catch (e: IllegalArgumentException) { // SerializationException is one
            throw ConsentException(0, ConsentException.BAD_RESPONSE, "OpenConsentry: the answer could not be read: ${e.message}", cause = e)
        }
    }

    /** Sends the request and returns the body of a 2xx answer. */
    suspend fun request(method: String, path: String, body: String? = null): String {
        var retried = false
        var rejected: String? = null
        while (true) {
            val bearer = token(rejected)
            val res = try {
                send(base + path, method, bearer, body)
            } catch (e: ConsentException) {
                if (retried || !retryable(e)) throw e
                retried = true
                continue
            }
            if (res.status in 200..299) return res.body
            if (res.status == 401 && refreshOn401 && rejected == null) {
                rejected = bearer
                continue
            }
            val err = toError(res)
            if (retried || !retryable(err)) throw err
            retried = true
        }
    }

    private class Response(val status: Int, val message: String, val body: String, val location: String?)

    /** One attempt, bounded by the timeout as a whole, not only per read. */
    private suspend fun send(url: String, method: String, bearer: String, body: String?): Response =
        withContext(Dispatchers.IO) {
            val conn = URL(url).openConnection() as HttpURLConnection
            val done = AtomicBoolean(false)
            val timedOut = AtomicBoolean(false)
            // Closing the connection is the only way to stop a blocked read, both
            // when the attempt runs out of time and when the caller is cancelled.
            val watchdog = launch {
                try {
                    delay(timeoutMillis)
                    timedOut.set(true)
                } finally {
                    if (!done.get()) conn.disconnect()
                }
            }
            try {
                // A redirect would carry the Authorization header to another
                // URL; a 3xx is returned as an error instead.
                conn.instanceFollowRedirects = false
                conn.requestMethod = method
                conn.connectTimeout = timeoutMillis.toIntClamped()
                conn.readTimeout = timeoutMillis.toIntClamped()
                conn.useCaches = false
                conn.setRequestProperty("Authorization", "Bearer $bearer")
                conn.setRequestProperty("Accept", "application/json")
                conn.setRequestProperty("User-Agent", USER_AGENT)
                if (body != null) {
                    val bytes = body.toByteArray(Charsets.UTF_8)
                    conn.doOutput = true
                    conn.setRequestProperty("Content-Type", "application/json")
                    conn.outputStream.use { it.write(bytes) }
                }
                val status = conn.responseCode
                val stream = conn.errorStream ?: try {
                    conn.inputStream
                } catch (e: IOException) {
                    null
                }
                val text = stream?.use { readLimited(it) } ?: ""
                Response(status, conn.responseMessage ?: "", text, conn.getHeaderField("Location"))
            } catch (e: IOException) {
                ensureActive()
                if (timedOut.get() || e is SocketTimeoutException) {
                    throw ConsentException(0, ConsentException.TIMEOUT, "OpenConsentry: no answer within $timeoutMillis ms", cause = e)
                }
                throw ConsentException(0, ConsentException.NETWORK, "OpenConsentry: network error: $e", cause = e)
            } finally {
                done.set(true)
                watchdog.cancel()
            }
        }

    private fun toError(res: Response): ConsentException {
        if (res.status in 300..399) {
            return ConsentException(
                status = res.status,
                code = ConsentException.REDIRECT,
                message = "OpenConsentry: the server answered ${res.status} (to ${res.location ?: "no location"}); " +
                    "redirects are never followed, so check baseUrl",
            )
        }
        val err = try {
            json.parseToJsonElement(res.body).jsonObject["error"]?.jsonObject
        } catch (e: Exception) {
            null
        }
        val code = err?.get("code")?.primitiveOrNull()
        val message = err?.get("message")?.primitiveOrNull()
        val details = err?.get("details") as? JsonObject
        if (code == ConsentException.CONSENT_REQUIRES_EXPLICIT) {
            val documents = (details?.get("documents") as? JsonArray).orEmpty().mapNotNull { it.primitiveOrNull() }
            return if (message != null) ConsentRequiresExplicitException(documents, message) else ConsentRequiresExplicitException(documents)
        }
        return ConsentException(
            status = res.status,
            code = code ?: "http_error",
            message = message ?: res.message.ifEmpty { "HTTP ${res.status}" },
            details = details,
        )
    }
}

private val LOOPBACK_HOSTS = setOf("localhost", "127.0.0.1", "::1", "[::1]")

/**
 * Accepts https, and plain http only for a loopback host or when the caller
 * opts in, so a key or token never crosses the network in cleartext by mistake.
 */
internal fun checkBaseUrl(baseUrl: String, allowInsecureHttp: Boolean) {
    val uri = try {
        URI(baseUrl)
    } catch (e: Exception) {
        throw IllegalArgumentException("OpenConsentry: invalid baseUrl \"$baseUrl\"", e)
    }
    val scheme = uri.scheme?.lowercase()
    val host = uri.host?.lowercase()
    require((scheme == "https" || scheme == "http") && !host.isNullOrEmpty()) {
        "OpenConsentry: baseUrl must be an http(s) URL with a host, got \"$baseUrl\""
    }
    require(scheme == "https" || allowInsecureHttp || host in LOOPBACK_HOSTS) {
        "OpenConsentry: baseUrl must use https (got \"$baseUrl\"); plain http is allowed only for " +
            "localhost, 127.0.0.1 and ::1, or with allowInsecureHttp = true"
    }
}

/** A dropped connection, a timeout or an unavailable server; never a body that does not decode. */
private fun retryable(e: ConsentException): Boolean =
    e.status in 502..504 || e.code == ConsentException.NETWORK || e.code == ConsentException.TIMEOUT

private fun kotlinx.serialization.json.JsonElement.primitiveOrNull(): String? =
    try {
        jsonPrimitive.contentOrNull
    } catch (e: IllegalArgumentException) {
        null
    }

private fun Long.toIntClamped(): Int = coerceIn(1, Int.MAX_VALUE.toLong()).toInt()

private fun readLimited(input: InputStream): String {
    val out = ByteArrayOutputStream()
    val buf = ByteArray(8192)
    while (true) {
        val n = input.read(buf)
        if (n < 0) break
        if (out.size() + n > MAX_BODY_BYTES) {
            throw ConsentException(0, ConsentException.BAD_RESPONSE, "OpenConsentry: response larger than $MAX_BODY_BYTES bytes")
        }
        out.write(buf, 0, n)
    }
    return out.toString("UTF-8")
}

internal fun newKey(): String = UUID.randomUUID().toString()

/** Like JavaScript's encodeURIComponent, so paths match the other SDKs. */
internal fun enc(s: String): String {
    val sb = StringBuilder()
    for (b in s.toByteArray(Charsets.UTF_8)) {
        val c = b.toInt() and 0xff
        if (c in 'a'.code..'z'.code || c in 'A'.code..'Z'.code || c in '0'.code..'9'.code || c.toChar() in "-_.!~*'()") {
            sb.append(c.toChar())
        } else {
            sb.append('%').append("0123456789ABCDEF"[c shr 4]).append("0123456789ABCDEF"[c and 0xf])
        }
    }
    return sb.toString()
}

internal fun lang(language: String?): String = if (language.isNullOrEmpty()) "" else "?language=${enc(language)}"
