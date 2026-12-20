package com.kodbrew.openconsentry

import kotlinx.serialization.EncodeDefault
import kotlinx.serialization.ExperimentalSerializationApi
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject

// Field names in JSON match the HTTP API and the Node and Go SDKs. Times are
// RFC 3339 strings in UTC, as the server sends them, so the library needs no
// java.time (which old Android versions lack).

/** A document version as shown to a customer. */
@Serializable
public data class ConsentDocument(
    val document: String = "",
    @SerialName("document_id") val documentId: String = "",
    val name: String = "",
    val kind: String = "",
    /**
     * [CONSENT], [CONTRACT] or [NOTICE]: whether the document may be accepted
     * with a purchase button ([ConsentClient.recordClickwrap]). Only contracts
     * and notices may.
     */
    val category: String = CONSENT,
    val required: Boolean = false,
    /** missing, outdated, accepted, declined or withdrawn. */
    val status: String = "",
    @SerialName("version_id") val versionId: String = "",
    val version: Int = 0,
    @SerialName("effective_at") val effectiveAt: String? = null,
    /** When the version was published, by the server clock. */
    @SerialName("published_at") val publishedAt: String? = null,
    /** True when effectiveAt is more than a minute before publishedAt: the text of an earlier system. */
    val backdated: Boolean = false,
    val language: String = "",
    val languages: List<String>? = null,
    val title: String = "",
    /** Sanitized HTML; present on pending documents and single-document reads. */
    @SerialName("body_html") val bodyHtml: String? = null,
    val sha256: String = "",
    /** The version the customer accepted before, when there is one. */
    @SerialName("accepted_version") val acceptedVersion: Int? = null,
    /** The document's public page, or null when its public link is off or the server has neither OC_PUBLIC_URL nor OC_PUBLIC_DOCS_URL. */
    @SerialName("public_url") val publicUrl: String? = null,
    /** The versions in effect, newest first; present on [ConsentClient.getDocument]. */
    val versions: List<DocumentVersion>? = null,
    /** The workspace's appearance for the consent screens; present on [ConsentClient.getDocument]. */
    val theme: ConsentTheme? = null,
) {
    public companion object {
        /** Explicit consent (for example marketing). Never accepted with a purchase button. */
        public const val CONSENT: String = "consent"

        /** A contract, such as terms of use. May be accepted with a purchase button. */
        public const val CONTRACT: String = "contract"

        /** A notice, such as a privacy notice. Acknowledged, and may be shown with a purchase button. */
        public const val NOTICE: String = "notice"


        public const val MISSING: String = "missing"
        public const val OUTDATED: String = "outdated"
        public const val ACCEPTED: String = "accepted"
        public const val DECLINED: String = "declined"
        public const val WITHDRAWN: String = "withdrawn"
    }
}

/** One version of a document that is in effect, and its languages. */
@Serializable
public data class DocumentVersion(
    val version: Int = 0,
    @SerialName("effective_at") val effectiveAt: String? = null,
    val languages: List<String> = emptyList(),
)

/** The server's answer for a gate. Use [isAllowed] to read it. */
@Serializable
public data class GateResult(
    /** [ALLOW] or [CONSENT_REQUIRED]. */
    val decision: String = "",
    val gate: String = "",
    val customer: String = "",
    /** live or test. */
    val mode: String = "",
    val language: String = "",
    val pending: List<ConsentDocument> = emptyList(),
    @SerialName("optional_pending") val optionalPending: List<ConsentDocument> = emptyList(),
    val documents: List<ConsentDocument> = emptyList(),
    @SerialName("checked_at") val checkedAt: String = "",
    /** The workspace's appearance for the consent screens: only the values set in the panel. */
    val theme: ConsentTheme = ConsentTheme(),
    /**
     * The gate's setting: a document's box unlocks only once its text was
     * scrolled to the end, not as soon as it was opened. An app may override
     * it per screen; the server records the rule, it does not enforce it.
     */
    @SerialName("require_scroll_to_end") val requireScrollToEnd: Boolean = false,
) {
    public companion object {
        public const val ALLOW: String = "allow"
        public const val CONSENT_REQUIRED: String = "consent_required"
    }
}

/**
 * A customer's answer to one document version. Copy versionId and sha256 from
 * the document you showed; use [accepting] and [declining].
 */
@Serializable
public data class DecisionInput(
    val document: String,
    @SerialName("version_id") val versionId: String,
    val sha256: String,
    /** [ACCEPT] or [DECLINE]. */
    val action: String,
) {
    public companion object {
        public const val ACCEPT: String = "accept"
        public const val DECLINE: String = "decline"
    }
}

/**
 * How the decisions were asked for. Sent with a recording; absent means an
 * explicit form. The Android consent gate sends [EXPLICIT] with the opened
 * and scrolled documents; [ConsentClient.recordClickwrap] fills it in for a
 * purchase button.
 */
@OptIn(ExperimentalSerializationApi::class)
@Serializable
public data class Presentation @JvmOverloads constructor(
    /** [EXPLICIT] or [CLICKWRAP]. */
    val method: String,
    /** The button's text, for example "Buy". At most 80 characters. */
    @SerialName("action_label") val actionLabel: String? = null,
    /** Where the button is, for example "paywall". At most 40 characters of a-z, 0-9, _ and -. */
    val surface: String? = null,
    /** Keys of the documents the customer opened. */
    @EncodeDefault @SerialName("opened_documents") val openedDocuments: List<String> = emptyList(),
    /**
     * Keys of the opened documents whose text the customer scrolled to the
     * end; each must also be in [openedDocuments]. Null leaves it out, so the
     * events say nothing about scrolling; an empty list means none.
     */
    @SerialName("scrolled_documents") val scrolledDocuments: List<String>? = null,
    /** The rule on the screen: whether the end had to be reached before accepting. Null leaves it out. */
    @SerialName("scroll_required") val scrollRequired: Boolean? = null,
) {
    public companion object {
        public const val EXPLICIT: String = "explicit"
        public const val CLICKWRAP: String = "clickwrap"
    }
}

/** Decisions to record for a customer. */
@Serializable
public data class RecordInput @JvmOverloads constructor(
    val customer: String,
    val decisions: List<DecisionInput>,
    val gate: String? = null,
    val language: String? = null,
    /** Makes retries safe; generated when null. */
    @SerialName("idempotency_key") val idempotencyKey: String? = null,
    val ip: String? = null,
    @SerialName("user_agent") val userAgent: String? = null,
    val metadata: JsonObject? = null,
    /** How the decisions were asked for; null for an explicit form. */
    val presentation: Presentation? = null,
)

/** Withdraws a customer's acceptance of a document. */
@Serializable
public data class WithdrawInput @JvmOverloads constructor(
    val customer: String,
    val document: String,
    /** Makes retries safe; generated when null. */
    @SerialName("idempotency_key") val idempotencyKey: String? = null,
    val ip: String? = null,
    @SerialName("user_agent") val userAgent: String? = null,
    val metadata: JsonObject? = null,
)

/** One recorded decision in the evidence chain. */
@Serializable
public data class ConsentEvent(
    val id: String = "",
    val seq: Long = 0,
    val mode: String = "",
    val customer: String = "",
    val document: String = "",
    @SerialName("document_name") val documentName: String = "",
    @SerialName("version_id") val versionId: String = "",
    val version: Int = 0,
    val language: String = "",
    val sha256: String = "",
    /** accepted, declined or withdrawn. */
    val action: String = "",
    val gate: String = "",
    @SerialName("gate_name") val gateName: String = "",
    /** api, client or import. */
    val source: String = "",
    val ip: String = "",
    @SerialName("user_agent") val userAgent: String = "",
    val metadata: JsonElement? = null,
    @SerialName("occurred_at") val occurredAt: String = "",
    @SerialName("recorded_at") val recordedAt: String = "",
    @SerialName("prev_hash") val prevHash: String = "",
    val hash: String = "",
    val canonical: String = "",
)

/** The result of recording or withdrawing. */
@Serializable
public data class Receipt(
    val events: List<ConsentEvent> = emptyList(),
    /** True when an earlier identical request was returned instead of recording again. */
    val replayed: Boolean = false,
    /** The gate's answer after recording, when a gate was given. */
    val gate: GateResult? = null,
)

/** A person in your application, known by your own id. */
@Serializable
public data class Customer(
    val id: String = "",
    val mode: String = "",
    @SerialName("external_id") val externalId: String = "",
    @SerialName("display_name") val displayName: String = "",
    val email: String = "",
    @SerialName("erased_at") val erasedAt: String? = null,
    @SerialName("created_at") val createdAt: String = "",
    @SerialName("last_seen_at") val lastSeenAt: String = "",
)

/** A customer's latest decision on one document. */
@Serializable
public data class DocumentState(
    @SerialName("document_id") val documentId: String = "",
    @SerialName("document_key") val documentKey: String = "",
    @SerialName("document_name") val documentName: String = "",
    /** accepted, declined, withdrawn, or "" when never decided. */
    val action: String = "",
    @SerialName("version_id") val versionId: String? = null,
    @SerialName("version_number") val versionNumber: Int? = null,
    @SerialName("current_version") val currentVersion: Int? = null,
    /** Accepted the version in effect now. */
    @SerialName("is_current") val isCurrent: Boolean = false,
    @SerialName("decided_at") val decidedAt: String? = null,
)

/** Which version of each document a customer accepted. */
@Serializable
public data class CustomerStatus(
    val customer: Customer = Customer(),
    val documents: List<DocumentState> = emptyList(),
)

/** A short-lived token that lets an app act for one customer only. */
@Serializable
public data class ClientToken(
    val token: String = "",
    @SerialName("expires_at") val expiresAt: String = "",
    val customer: String = "",
    val mode: String = "",
)

/** One decision recorded by a previous system. */
@Serializable
public data class ImportEvent @JvmOverloads constructor(
    /** The decision's id in the source system. */
    val id: String,
    val customer: String,
    val document: String,
    /** Number of the published version whose text the customer saw. */
    val version: Int,
    /** accepted, declined or withdrawn. */
    val action: String,
    /** When it happened, RFC 3339. */
    @SerialName("occurred_at") val occurredAt: String,
    val language: String? = null,
    val gate: String? = null,
    val ip: String? = null,
    @SerialName("user_agent") val userAgent: String? = null,
    val metadata: JsonObject? = null,
)

/** Each imported event's outcome, in request order. */
@Serializable
public data class ImportResult(
    val imported: Int = 0,
    val existing: Int = 0,
    val events: List<ImportedEvent> = emptyList(),
)

/** The outcome of one imported event. */
@Serializable
public data class ImportedEvent(
    val id: String = "",
    /** imported or existing. */
    val status: String = "",
    @SerialName("event_id") val eventId: String = "",
    val seq: Long = 0,
)
