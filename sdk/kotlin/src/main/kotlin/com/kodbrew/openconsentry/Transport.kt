package com.kodbrew.openconsentry

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.Json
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

private const val MAX_BODY_BYTES = 16 shl 20

/**
 * Sends requests with one retry for a dropped connection, a timeout or an
 * unavailable server (502, 503, 504). Writes carry an idempotency key in the
 * body, so a retry never records twice. 4xx answers are never retried.
 *
 * [token] returns the bearer token; `fresh` asks for a new one. When
 * [refreshOn401] is set, a 401 fetches a fresh token and tries once more,
 * like the browser client.
 */
internal class Transport(
    baseUrl: String,
    private val timeoutMillis: Long,
    private val refreshOn401: Boolean,
    private val token: suspend (fresh: Boolean) -> String,
    allowInsecureHttp: Boolean = false,
) {
    private val base = baseUrl.trimEnd('/')

    init {
        require(timeoutMillis > 0) { "timeoutMillis must be positive" }
        checkBaseUrl(base, allowInsecureHttp)
    }

    suspend fun request(method: String, path: String, body: String? = null): String =
        try {
            once(method, path, body, false)
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            if (!retryable(e)) throw e
            once(method, path, body, false)
        }

    private suspend fun once(method: String, path: String, body: String?, retried: Boolean): String {
        val res = send(base + path, method, token(retried), body)
        if (res.status == 401 && !retried && refreshOn401) {
            return once(method, path, body, true)
        }
        if (res.status !in 200..299) throw toError(res)
        return res.body
    }

    private class Response(val status: Int, val message: String, val body: String)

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
                Response(status, conn.responseMessage ?: "", text)
            } catch (e: IOException) {
                ensureActive()
                if (timedOut.get()) throw SocketTimeoutException("OpenConsentry: no answer within $timeoutMillis ms")
                throw e
            } finally {
                done.set(true)
                watchdog.cancel()
            }
        }

    private fun toError(res: Response): OpenConsentryException {
        val err = try {
            json.parseToJsonElement(res.body).jsonObject["error"]?.jsonObject
        } catch (e: Exception) {
            null
        }
        val code = err?.get("code")?.primitiveOrNull()
        val message = err?.get("message")?.primitiveOrNull()
        val details = err?.get("details") as? JsonObject
        return OpenConsentryException(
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

private fun retryable(e: Exception): Boolean = when (e) {
    is OpenConsentryException -> e.status == 502 || e.status == 503 || e.status == 504
    is IOException -> true // network error or timeout
    else -> false // for example a body that does not decode
}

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
        if (out.size() + n > MAX_BODY_BYTES) throw IOException("OpenConsentry: response larger than $MAX_BODY_BYTES bytes")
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
