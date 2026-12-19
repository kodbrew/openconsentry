package com.kodbrew.openconsentry.android

import com.kodbrew.openconsentry.ConsentClient
import com.kodbrew.openconsentry.ConsentDocument
import com.kodbrew.openconsentry.ConsentException
import com.kodbrew.openconsentry.ConsentTheme
import com.kodbrew.openconsentry.DecisionInput
import com.kodbrew.openconsentry.GateResult
import com.kodbrew.openconsentry.Presentation
import com.kodbrew.openconsentry.Receipt
import com.kodbrew.openconsentry.isAllowed
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonObject
import java.util.UUID

/** Everything a recording sends but its idempotency key: two equal requests have the same body. */
internal data class RecordRequest(
    val decisions: List<DecisionInput>,
    val gate: String,
    val language: String?,
    val metadata: JsonObject?,
    val presentation: Presentation,
)

/** The two calls the gate makes; [ConsentClient] in the app, a fake in tests. */
internal interface GateApi {
    suspend fun checkGate(gate: String, language: String?): GateResult

    suspend fun record(request: RecordRequest, idempotencyKey: String): Receipt
}

internal class ClientApi(val client: ConsentClient) : GateApi {
    override suspend fun checkGate(gate: String, language: String?): GateResult = client.checkGate(gate, language)

    override suspend fun record(request: RecordRequest, idempotencyKey: String): Receipt = client.record(
        request.decisions,
        gate = request.gate,
        language = request.language,
        idempotencyKey = idempotencyKey,
        metadata = request.metadata,
        presentation = request.presentation,
    )
}

/** What the gate shows. */
internal sealed interface GateState {
    data object Loading : GateState

    data object Allowed : GateState

    data object Error : GateState

    data class Consent(val res: GateResult) : GateState
}

/** The gate's state and, while the form is shown, its opened, scrolled and ticked boxes. */
internal data class GateUi(
    val state: GateState = GateState.Loading,
    /** Version ids whose text was shown in the reader. */
    val opened: Set<String> = emptySet(),
    /** Version ids whose text was scrolled to the end in the reader. */
    val scrolled: Set<String> = emptySet(),
    /** Version ids whose box is ticked. */
    val agreed: Set<String> = emptySet(),
    /** The document open in the reader. */
    val open: ConsentDocument? = null,
    val busy: Boolean = false,
    /** The last recording failed for a reason a retry may fix; the form stays as it was. */
    val saveError: Boolean = false,
    /** The app's requireScrollToEnd, which overrides the gate's setting; null follows the gate. */
    val scrollOverride: Boolean? = null,
    /** The workspace's theme from the latest answer, kept while loading again. */
    val theme: ConsentTheme? = null,
    /** The start key (client, gate, language, offerOptional) this state was produced for. */
    val key: Any? = null,
) {
    /**
     * What to show for [current]: a state produced for another key (another
     * user's client, another gate) shows as loading until the new check
     * answers, so the content never appears for the wrong one, not even for
     * one frame.
     */
    fun shownFor(current: Any?): GateState = if (key == current) state else GateState.Loading

    /** Required documents first, then optional ones. */
    val documents: List<ConsentDocument>
        get() = (state as? GateState.Consent)?.res?.let { it.pending + it.optionalPending } ?: emptyList()

    /** True once every required box is ticked. */
    val ready: Boolean
        get() = (state as? GateState.Consent)?.res?.pending?.all { it.versionId in agreed } ?: false

    /** Whether a box unlocks only at the end of its text: the app's choice, else the gate's setting. */
    val scrollRequired: Boolean
        get() = scrollOverride ?: (state as? GateState.Consent)?.res?.requireScrollToEnd ?: false

    /** Whether [doc]'s box can be ticked: its text was opened, or scrolled to the end when that is required. */
    fun unlocked(doc: ConsentDocument): Boolean =
        doc.versionId in (if (scrollRequired) scrolled else opened)

    /** Required documents with a ticked box, and required documents. */
    val progress: Pair<Int, Int>
        get() {
            val pending = (state as? GateState.Consent)?.res?.pending ?: emptyList()
            return pending.count { it.versionId in agreed } to pending.size
        }

    /**
     * What the customer saw, for the recording: the keys of the shown
     * documents that were opened and scrolled to the end, and the rule.
     */
    fun presentation(): Presentation {
        val docs = documents
        val opened = docs.filter { it.versionId in opened }.map { it.document }
        return Presentation(
            method = Presentation.EXPLICIT,
            openedDocuments = opened,
            // Scrolled implies opened; the filter keeps the server's subset rule whatever happens.
            scrolledDocuments = docs.filter { it.versionId in scrolled && it.document in opened }.map { it.document },
            scrollRequired = scrollRequired,
        )
    }
}

/**
 * The state machine behind [ConsentGate]: loading, allowed, error, or the
 * consent form with its read and ticked boxes. Plain Kotlin, so it is tested
 * on the JVM. Calls run in [scope]; in the app that is the ViewModel's scope,
 * so a rotation keeps the form as it was.
 */
internal class ConsentGateModel(private val scope: CoroutineScope) {
    private val ui = MutableStateFlow(GateUi())
    val state: StateFlow<GateUi> = ui.asStateFlow()

    // Set by the composable before every action, like the props of the React
    // Native component.
    var api: GateApi? = null
    var gate: String = ""
    var language: String? = null
    var offerOptional: Boolean = false
    var metadata: JsonObject? = null
    var onAllow: ((GateResult, Receipt?) -> Unit)? = null
    var onError: ((Throwable) -> Unit)? = null

    /** The app's requireScrollToEnd: null follows the gate's setting. */
    fun setScrollOverride(value: Boolean?) {
        if (ui.value.scrollOverride != value) ui.update { it.copy(scrollOverride = value) }
    }

    // Every check, and every change of key, starts a new generation. An answer
    // that comes back for an older generation is dropped, so a slow check or
    // recording for the old client or gate can never open the gate for the new.
    private var generation = 0
    private var startedFor: Any? = null
    private var checkJob: Job? = null
    private var submitJob: Job? = null

    // The idempotency key of a recording that failed without a refusal, and
    // the request it was for. Continue sends the same request with the same
    // key, so a save that reached the server is never recorded twice. A
    // changed request takes a new key, as the server refuses one key with two
    // bodies. When the failure left it unsure whether the save landed and
    // only the presentation or metadata changed, Continue first checks the
    // gate: if none of the asked versions is pending any more, that save was
    // the recording. Changed decisions are a new choice and are always sent.
    private var recordKey: RecordKey? = null

    private class RecordKey(val request: RecordRequest, val key: String, var unsure: Boolean = false)

    /**
     * The gate's answer when the unsure save of the same decisions landed
     * after all (none of its versions is pending any more); null when
     * [request] must be recorded.
     */
    private suspend fun landedSave(api: GateApi, request: RecordRequest): GateResult? {
        val last = recordKey ?: return null
        if (!last.unsure || last.request == request || last.request.decisions != request.decisions) return null
        val now = api.checkGate(request.gate, language)
        val asked = request.decisions.map { it.versionId }.toSet()
        return now.takeIf { (it.pending + it.optionalPending).none { d -> d.versionId in asked } }
    }

    private fun keyFor(request: RecordRequest): String {
        val last = recordKey
        if (last != null && last.request == request) return last.key
        return RecordKey(request, UUID.randomUUID().toString()).also { recordKey = it }.key
    }

    /** Shows a gate answer: allowed, the form, or an error. */
    private fun settle(res: GateResult) {
        if (isAllowed(res) && !(offerOptional && res.optionalPending.isNotEmpty())) {
            setState(GateState.Allowed, res.theme)
            reportAllow(res, null)
        } else if (res.decision == GateResult.ALLOW || res.decision == GateResult.CONSENT_REQUIRED) {
            setState(GateState.Consent(res))
        } else {
            setState(GateState.Error)
        }
    }

    /**
     * Checks once per [key] (client, gate, language, offerOptional).
     * Recomposition and rotation do not check again; a new key cancels what is
     * still running for the old one.
     */
    fun start(key: Any) {
        if (key == startedFor) return
        startedFor = key
        generation++
        recordKey = null
        pendingAllow = null // an allow kept for the old key is not one for the new
        submitJob?.cancel()
        retry()
    }

    // Between a rotation's dispose and the new composition the callbacks are
    // the old screen's, so they are dropped. An allow that comes in meanwhile
    // is kept here and handed to the new screen's onAllow by [attach].
    private var detached = false
    private var pendingAllow: Pair<GateResult, Receipt?>? = null

    /** Whether the call site left with a rotation and has not come back yet. */
    val isDetached: Boolean get() = detached

    /**
     * The screen is recreated (a rotation): its callbacks are dropped, and
     * what still runs goes on. An allow that comes before [attach] is kept
     * for the new screen; the old onAllow is never called.
     */
    fun detach() {
        detached = true
        onAllow = null
        onError = null
    }

    /**
     * The composition hands its callbacks and [key] (see [start]). After a
     * rotation, an allow that came in meanwhile for the same key is delivered
     * to the new [onAllow], once.
     */
    fun attach(key: Any, onAllow: ((GateResult, Receipt?) -> Unit)?, onError: ((Throwable) -> Unit)?) {
        this.onAllow = onAllow
        this.onError = onError
        detached = false
        start(key)
        val kept = pendingAllow ?: return
        pendingAllow = null
        onAllow?.invoke(kept.first, kept.second)
    }

    private fun reportAllow(res: GateResult, receipt: Receipt?) {
        if (detached) pendingAllow = res to receipt else onAllow?.invoke(res, receipt)
    }

    /**
     * The call site is gone: nothing running may report any more. Drops the
     * callbacks, cancels the check and the recording, and drops their answers.
     */
    fun dispose() {
        generation++
        onAllow = null
        onError = null
        detached = false
        pendingAllow = null
        checkJob?.cancel()
        submitJob?.cancel()
    }

    /** Checks again, dropping the answer of an older check. */
    fun retry() {
        checkJob?.cancel()
        checkJob = scope.launch { check() }
    }

    fun submitAsync() {
        if (submitJob?.isActive == true) return
        submitJob = scope.launch { submit() }
    }

    /** Asks the server and moves to allowed, consent or error. A newer check drops the answer of an older one. */
    suspend fun check() {
        val mine = ++generation
        recordKey = null // a new gate check drops the key: what it shows is a new request
        setState(GateState.Loading)
        val api = api ?: return
        try {
            val res = api.checkGate(gate, language)
            if (mine != generation) return
            settle(res)
        } catch (e: CancellationException) {
            throw e
        } catch (e: Throwable) {
            if (mine != generation) return
            setState(GateState.Error)
            onError?.invoke(e)
        }
    }

    fun open(doc: ConsentDocument) = ui.update { it.copy(open = doc) }

    fun close() = ui.update { it.copy(open = null) }

    /** The reader shows the text: it counts as opened, which unlocks the box unless scrolling is required. */
    fun markOpened(doc: ConsentDocument) = ui.update { it.copy(opened = it.opened + doc.versionId) }

    /** The reader reached the end of the text (or a screen reader its last element). */
    fun markScrolled(doc: ConsentDocument) = ui.update {
        it.copy(opened = it.opened + doc.versionId, scrolled = it.scrolled + doc.versionId)
    }

    /**
     * Accept in the reader: ticks the box and closes the reader. The reader
     * offers it only once the box is unlocked; anything else is ignored.
     */
    fun acceptInReader(doc: ConsentDocument) = ui.update {
        val now = it.copy(opened = it.opened + doc.versionId)
        if (!now.unlocked(doc)) it else now.copy(agreed = now.agreed + doc.versionId, open = null)
    }

    /** Ticks or unticks a box. A box can change only once it is unlocked. */
    fun toggle(doc: ConsentDocument) = ui.update {
        when {
            !it.unlocked(doc) -> it
            doc.versionId in it.agreed -> it.copy(agreed = it.agreed - doc.versionId)
            else -> it.copy(agreed = it.agreed + doc.versionId)
        }
    }

    /**
     * Records every shown document: ticked ones as accepted, unticked
     * (optional) ones as declined, with what the customer opened and
     * scrolled. With nothing shown (the empty state), checks again instead.
     */
    suspend fun submit() {
        val now = ui.value
        val res = (now.state as? GateState.Consent)?.res ?: return
        val api = api ?: return
        if (!now.ready || now.busy) return
        if (now.documents.isEmpty()) {
            check()
            return
        }
        val mine = generation
        val asked = gate
        ui.update { it.copy(busy = true, saveError = false) }
        try {
            val decisions = now.documents.map {
                DecisionInput(
                    document = it.document,
                    versionId = it.versionId,
                    sha256 = it.sha256,
                    action = if (it.versionId in now.agreed) DecisionInput.ACCEPT else DecisionInput.DECLINE,
                )
            }
            val request = RecordRequest(decisions, asked, res.language, metadata, now.presentation())
            val receipt = try {
                val landed = landedSave(api, request)
                if (mine != generation) return
                if (landed != null) {
                    // It landed: that save is the recording. Show what the gate asks for now.
                    recordKey = null
                    settle(landed)
                    return
                }
                api.record(request, keyFor(request))
            } catch (e: CancellationException) {
                throw e
            } catch (e: Throwable) {
                if (mine != generation) return
                recordKey?.takeIf { it.request == request && unsure(e) }?.unsure = true
                onError?.invoke(e)
                if (retryable(e)) {
                    // The form stays as it was, with a banner; Continue tries again.
                    ui.update { it.copy(saveError = true) }
                } else {
                    // The server refused (for example a newer version): show what is in effect now.
                    recordKey = null
                    check()
                }
                return
            }
            if (mine != generation) return // the key changed meanwhile: a newer check owns the state
            recordKey = null // recorded: a later form is a new request
            // Use the gate's answer only when it is for the gate and customer
            // this form was shown for; otherwise ask again.
            val g = receipt.gate?.takeIf { it.gate == asked && it.customer == res.customer }
            if (g != null && isAllowed(g)) {
                setState(GateState.Allowed)
                reportAllow(g, receipt)
            } else if (g != null && g.decision == GateResult.CONSENT_REQUIRED) {
                setState(GateState.Consent(g)) // a newer version appeared meanwhile
            } else {
                check()
            }
        } finally {
            ui.update { it.copy(busy = false) }
        }
    }

    /**
     * The form's read and ticked boxes live only while the form is shown. They
     * are keyed by version id, so after a newer version appears the boxes of
     * unchanged documents stay as they were.
     */
    private fun setState(new: GateState, theme: ConsentTheme? = null) = ui.update {
        // Answers of an older generation are dropped before they get here, so
        // the current start key is the one this state belongs to.
        if (new is GateState.Consent) {
            it.copy(state = new, key = startedFor, saveError = false, theme = new.res.theme)
        } else {
            GateUi(
                state = new,
                busy = it.busy,
                scrollOverride = it.scrollOverride,
                theme = theme ?: it.theme,
                key = startedFor,
            )
        }
    }
}

/** Status-0 failures where the request may have reached the server: no usable answer came back. */
private val NO_ANSWER = setOf(ConsentException.NETWORK, ConsentException.TIMEOUT, ConsentException.BAD_RESPONSE)

/**
 * Whether a failed recording may succeed when tried again as it is: no usable
 * answer (a network failure, a timeout, a bad answer), a rate limit or a
 * server error. A refusal (for example 409 version_mismatch) is not; the gate
 * then checks again. Of the failures where nothing was sent, a token that is
 * not a client token (INVALID_TOKEN) is not retryable, as it fails the same
 * way every time; a failed token function (TOKEN_PROVIDER) is, as a retry may
 * get past a glitch in the app's backend.
 */
internal fun retryable(e: Throwable): Boolean = e is ConsentException && when (e.status) {
    0 -> e.code in NO_ANSWER || e.code == ConsentException.TOKEN_PROVIDER
    else -> e.status == 408 || e.status == 429 || e.status >= 500
}

/**
 * Whether the server may have stored a recording that failed this way: no
 * answer came, or a server error. Not when nothing was sent (INVALID_TOKEN,
 * TOKEN_PROVIDER).
 */
internal fun unsure(e: Throwable): Boolean = e is ConsentException && when (e.status) {
    0 -> e.code in NO_ANSWER
    else -> e.status == 408 || e.status >= 500
}
