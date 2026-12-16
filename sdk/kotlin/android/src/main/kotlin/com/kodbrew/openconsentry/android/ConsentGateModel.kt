package com.kodbrew.openconsentry.android

import com.kodbrew.openconsentry.ConsentClient
import com.kodbrew.openconsentry.ConsentDocument
import com.kodbrew.openconsentry.DecisionInput
import com.kodbrew.openconsentry.GateResult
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

/** The two calls the gate makes; [ConsentClient] in the app, a fake in tests. */
internal interface GateApi {
    suspend fun checkGate(gate: String, language: String?): GateResult

    suspend fun record(decisions: List<DecisionInput>, gate: String, language: String?, metadata: JsonObject?): Receipt
}

internal class ClientApi(val client: ConsentClient) : GateApi {
    override suspend fun checkGate(gate: String, language: String?): GateResult = client.checkGate(gate, language)

    override suspend fun record(
        decisions: List<DecisionInput>,
        gate: String,
        language: String?,
        metadata: JsonObject?,
    ): Receipt = client.record(decisions, gate = gate, language = language, metadata = metadata)
}

/** What the gate shows. */
internal sealed interface GateState {
    data object Loading : GateState

    data object Allowed : GateState

    data object Error : GateState

    data class Consent(val res: GateResult) : GateState
}

/** The gate's state and, while the form is shown, its read and ticked boxes. */
internal data class GateUi(
    val state: GateState = GateState.Loading,
    /** Version ids whose text was read to the end. */
    val read: Set<String> = emptySet(),
    /** Version ids whose box is ticked. */
    val agreed: Set<String> = emptySet(),
    /** The document open in the reader. */
    val open: ConsentDocument? = null,
    val busy: Boolean = false,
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

    // Every check, and every change of key, starts a new generation. An answer
    // that comes back for an older generation is dropped, so a slow check or
    // recording for the old client or gate can never open the gate for the new.
    private var generation = 0
    private var startedFor: Any? = null
    private var checkJob: Job? = null
    private var submitJob: Job? = null

    /**
     * Checks once per [key] (client, gate, language, offerOptional).
     * Recomposition and rotation do not check again; a new key cancels what is
     * still running for the old one.
     */
    fun start(key: Any) {
        if (key == startedFor) return
        startedFor = key
        generation++
        submitJob?.cancel()
        retry()
    }

    /**
     * The call site is gone: nothing running may report any more. Drops the
     * callbacks, cancels the check and the recording, and drops their answers.
     */
    fun dispose() {
        generation++
        onAllow = null
        onError = null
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
        setState(GateState.Loading)
        val api = api ?: return
        try {
            val res = api.checkGate(gate, language)
            if (mine != generation) return
            if (isAllowed(res) && offerOptional && res.optionalPending.isNotEmpty()) {
                setState(GateState.Consent(res))
            } else if (isAllowed(res)) {
                setState(GateState.Allowed)
                onAllow?.invoke(res, null)
            } else if (res.decision == GateResult.CONSENT_REQUIRED) {
                setState(GateState.Consent(res))
            } else {
                setState(GateState.Error)
            }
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

    /** The reader reached the end of the text: the box unlocks. */
    fun markRead(doc: ConsentDocument) = ui.update { it.copy(read = it.read + doc.versionId) }

    /** Accept in the reader: ticks the box and closes the reader. */
    fun acceptInReader(doc: ConsentDocument) = ui.update {
        it.copy(read = it.read + doc.versionId, agreed = it.agreed + doc.versionId, open = null)
    }

    /** Ticks or unticks a box. A box can change only after its text was read. */
    fun toggle(doc: ConsentDocument) = ui.update {
        when {
            doc.versionId !in it.read -> it
            doc.versionId in it.agreed -> it.copy(agreed = it.agreed - doc.versionId)
            else -> it.copy(agreed = it.agreed + doc.versionId)
        }
    }

    /** Records every shown document: ticked ones as accepted, unticked (optional) ones as declined. */
    suspend fun submit() {
        val now = ui.value
        val res = (now.state as? GateState.Consent)?.res ?: return
        val api = api ?: return
        if (!now.ready || now.busy) return
        val mine = generation
        val asked = gate
        ui.update { it.copy(busy = true) }
        try {
            val decisions = now.documents.map {
                DecisionInput(
                    document = it.document,
                    versionId = it.versionId,
                    sha256 = it.sha256,
                    action = if (it.versionId in now.agreed) DecisionInput.ACCEPT else DecisionInput.DECLINE,
                )
            }
            val receipt = try {
                api.record(decisions, asked, res.language, metadata)
            } catch (e: CancellationException) {
                throw e
            } catch (e: Throwable) {
                if (mine != generation) return
                onError?.invoke(e)
                check()
                return
            }
            if (mine != generation) return // the key changed meanwhile: a newer check owns the state
            // Use the gate's answer only when it is for the gate and customer
            // this form was shown for; otherwise ask again.
            val g = receipt.gate?.takeIf { it.gate == asked && it.customer == res.customer }
            if (g != null && isAllowed(g)) {
                setState(GateState.Allowed)
                onAllow?.invoke(g, receipt)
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
    private fun setState(new: GateState) = ui.update {
        // Answers of an older generation are dropped before they get here, so
        // the current start key is the one this state belongs to.
        if (new is GateState.Consent) {
            it.copy(state = new, key = startedFor)
        } else {
            GateUi(state = new, busy = it.busy, key = startedFor)
        }
    }
}
