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
