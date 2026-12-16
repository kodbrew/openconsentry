@file:JvmName("Consent")

package com.kodbrew.openconsentry

import kotlinx.serialization.json.JsonObject

/**
 * An error answer from the server. [code] matches the API error codes, such
 * as `not_found` or `version_mismatch`; it is `http_error` when the answer
 * had no error body.
 *
 * Network failures and timeouts are not wrapped: they surface as
 * [java.io.IOException] ([java.net.SocketTimeoutException] for a timeout).
 */
public class OpenConsentryException(
    public val status: Int,
    public val code: String,
    message: String,
    public val details: JsonObject? = null,
) : Exception(message)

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
 * required, pending contracts and notices. [ClickwrapFooter]-style UIs list
 * these, and [ConsentClient.recordClickwrap] accepts them.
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
 * Thrown by [ConsentClient.recordClickwrap] when the gate also has pending
 * documents that need explicit consent ([documents] are their keys). Nothing
 * was sent. Ask for those with a consent form, then check the gate again.
 */
public class ConsentRequiresExplicitException(
    public val documents: List<String>,
) : IllegalStateException(
    "OpenConsentry: ${documents.joinToString()} need explicit consent and cannot be accepted with a purchase button",
)
