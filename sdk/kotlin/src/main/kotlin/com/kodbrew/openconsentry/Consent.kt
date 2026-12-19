@file:JvmName("Consent")

package com.kodbrew.openconsentry

import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.add
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.putJsonArray

/**
 * Every failure of an OpenConsentry call. Catch this one type and treat the
 * gate as closed.
 *
 * - An error answer from the server: [status] is the HTTP status and [code]
 *   the API error code, such as `not_found` or `version_mismatch`
 *   (`http_error` when the answer had no error body). A 3xx is never
 *   followed: it is [REDIRECT] with the 3xx status.
 * - No usable answer: [status] is 0 and [code] is [NETWORK] (the connection
 *   failed or dropped), [TIMEOUT], [BAD_RESPONSE] (a body that does not
 *   decode or is larger than 16 MiB), [INVALID_TOKEN] (an app client token
 *   that does not start with `oc_ct_`) or [TOKEN_PROVIDER] (your token
 *   function failed; see [cause]).
 *
 * [ConsentRequiresExplicitException] is the one subclass.
 */
public open class ConsentException @JvmOverloads constructor(
    public val status: Int,
    public val code: String,
    message: String,
    public val details: JsonObject? = null,
    cause: Throwable? = null,
) : Exception(message, cause) {
    public companion object {
        /** The connection failed or dropped before an answer came. Status 0. */
        public const val NETWORK: String = "network"

        /** No answer within the timeout. Status 0. */
        public const val TIMEOUT: String = "timeout"

        /** An answer that does not decode, or is larger than 16 MiB. Status 0. */
        public const val BAD_RESPONSE: String = "bad_response"

        /** The server answered a redirect, which is never followed; status is the 3xx code. */
        public const val REDIRECT: String = "redirect"

        /** An app client token that does not start with `oc_ct_`, such as a secret key. Nothing was sent. Status 0. */
        public const val INVALID_TOKEN: String = "invalid_token"

        /** The app's token function threw; the cause is its exception. Status 0. */
        public const val TOKEN_PROVIDER: String = "token_provider"

        /** See [ConsentRequiresExplicitException]. Status 422. */
        public const val CONSENT_REQUIRES_EXPLICIT: String = "consent_requires_explicit"
    }
}

/**
 * True only for a successful check that answered allow. Pass null when the
 * check failed, so errors and timeouts count as not allowed:
 *
 * ```
 * val res = runCatching { oc.checkGate("signup", user.id) }.getOrNull()
 * if (!isAllowed(res)) { /* show res.pending, then record */ }
 * ```
 */
public fun isAllowed(res: GateResult?): Boolean = res != null && res.decision == GateResult.ALLOW

/** An accept decision for a document you showed. */
public fun accepting(d: ConsentDocument): DecisionInput =
    DecisionInput(document = d.document, versionId = d.versionId, sha256 = d.sha256, action = DecisionInput.ACCEPT)

/** A decline decision for a document you showed. */
public fun declining(d: ConsentDocument): DecisionInput =
    DecisionInput(document = d.document, versionId = d.versionId, sha256 = d.sha256, action = DecisionInput.DECLINE)

/**
 * The gate's pending documents that a purchase button may accept: its
 * required, pending contracts and notices. Name these next to the button, and
 * [ConsentClient.recordClickwrap] accepts them.
 */
public fun clickwrapDocuments(res: GateResult?): List<ConsentDocument> =
    res?.pending.orEmpty().filter { it.category == ConsentDocument.CONTRACT || it.category == ConsentDocument.NOTICE }

/**
 * The gate's required, pending documents that need explicit consent and so can
 * never be accepted with a purchase button. Show them with a consent form
 * first, for example the Android `ConsentGate`.
 */
public fun explicitDocuments(res: GateResult?): List<ConsentDocument> =
    res?.pending.orEmpty().filter { it.category != ConsentDocument.CONTRACT && it.category != ConsentDocument.NOTICE }

/**
 * Pending documents need explicit consent and cannot be accepted with a
 * purchase button ([documents] are their keys). [ConsentClient.recordClickwrap]
 * throws it before sending anything; the server's 422
 * `consent_requires_explicit` answer throws it too. Ask for those documents
 * with a consent form, then check the gate again.
 */
public class ConsentRequiresExplicitException @JvmOverloads constructor(
    public val documents: List<String>,
    message: String = "OpenConsentry: ${documents.joinToString()} need explicit consent and cannot be accepted with a purchase button",
) : ConsentException(
    status = 422,
    code = ConsentException.CONSENT_REQUIRES_EXPLICIT,
    message = message,
    details = buildJsonObject { putJsonArray("documents") { documents.forEach { add(it) } } },
)
