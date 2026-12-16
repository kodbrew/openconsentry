package com.kodbrew.openconsentry.android

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import androidx.lifecycle.viewmodel.compose.LocalViewModelStoreOwner
import androidx.lifecycle.viewmodel.compose.viewModel
import com.kodbrew.openconsentry.ConsentClient
import com.kodbrew.openconsentry.ConsentDocument
import com.kodbrew.openconsentry.GateResult
import com.kodbrew.openconsentry.Receipt
import kotlinx.serialization.json.JsonObject
import java.util.UUID

/**
 * Shows the gate's pending documents and shows [content] only after the
 * server answers allow. Each document opens in a reader; its box unlocks once
 * the text was scrolled to the end. Optional documents are unticked boxes that
 * never block; an unticked one is recorded as declined. Errors keep the gate
 * closed.
 *
 * @param client The client, with a client token from your backend.
 * @param gate Gate key, for example `"signup"`.
 * @param language Language of the texts (default: the workspace's).
 * @param labels [ConsentLabels.En] (default), [ConsentLabels.Tr], or your own.
 * @param offerOptional Also offer optional documents when the gate already allows. They never block.
 * @param metadata Stored with the decisions, for example `{"screen": "signup"}`.
 * @param accentColor Colour of buttons, links and ticked boxes. Default: #1f4fd1 in a light theme and the
 *   lighter tint #7d9fff in a dark one, decided by the luminance of `MaterialTheme.colorScheme.surface`. A
 *   colour you pass is used as given in both.
 * @param onAllow Called once the gate allows, with the receipt when decisions were just recorded.
 * @param onError Called when the check or the recording fails. The gate stays closed.
 * @param loading Shown while checking (default: a spinner).
 * @param content Shown only after the server answers allow.
 */
@Composable
public fun ConsentGate(
    client: ConsentClient,
    gate: String,
    modifier: Modifier = Modifier,
    language: String? = null,
    labels: ConsentLabels = ConsentLabels.En,
    offerOptional: Boolean = false,
    metadata: JsonObject? = null,
    accentColor: Color = Color.Unspecified,
    onAllow: ((GateResult, Receipt?) -> Unit)? = null,
    onError: ((Throwable) -> Unit)? = null,
    loading: @Composable () -> Unit = { ConsentGateDefaults.Spinner(labels.loading, modifier) },
    content: @Composable () -> Unit,
) {
    val model = rememberModel()
    val key = StartKey(client, gate, language, offerOptional)
    SideEffect {
        // Hand the latest parameters to the model before it acts.
        val api = model.api
        if (api !is ClientApi || api.client !== client) model.api = ClientApi(client)
        model.gate = gate
        model.language = language
        model.offerOptional = offerOptional
        model.metadata = metadata
        model.onAllow = onAllow
        model.onError = onError
        model.start(key)
    }

    val dark = MaterialTheme.colorScheme.surface.isDark()
    val style = accentStyle(accentColor, dark)
    val ui by model.state.collectAsState()
    // start() runs after this frame; until then a state for the old key shows as loading.
    when (ui.shownFor(key)) {
        GateState.Allowed -> content()
        GateState.Loading -> loading()
        GateState.Error -> Column(
            modifier = modifier
                .fillMaxSize()
                .padding(24.dp)
                .semantics { liveRegion = LiveRegionMode.Assertive },
            verticalArrangement = Arrangement.spacedBy(12.dp, Alignment.CenterVertically),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            Text(labels.error, fontSize = 15.sp, lineHeight = 21.sp, textAlign = TextAlign.Center)
            FilledButton(labels.retry, style, onClick = model::retry)
        }
        is GateState.Consent -> ConsentForm(ui, model, labels, style, dark, modifier)
    }
}

/** Defaults of [ConsentGate]. */
public object ConsentGateDefaults {
    /** #1f4fd1, the default accent in a light theme. */
    public val AccentColor: Color = AccentLight

    /** #7d9fff, the default accent in a dark theme. */
    public val AccentColorDark: Color = AccentDark

    /** The default loading view: a spinner. */
    @Composable
    public fun Spinner(label: String, modifier: Modifier = Modifier) {
        Box(modifier.fillMaxSize().padding(24.dp), contentAlignment = Alignment.Center) {
            CircularProgressIndicator(Modifier.semantics { contentDescription = label })
        }
    }
}

private data class StartKey(val client: ConsentClient, val gate: String, val language: String?, val offerOptional: Boolean)

/** Keeps the model in a ViewModel when there is an owner, so a rotation keeps the form. */
internal class ConsentGateHolder : ViewModel() {
    val model = ConsentGateModel(viewModelScope)

    override fun onCleared() {
        model.dispose()
    }
}

/** The ViewModel key of one ConsentGate call site. It never depends on the gate, client or language. */
internal fun holderKey(callSite: String): String = "openconsentry.ConsentGate:$callSite"

/**
 * One model per call site, for as long as the call site lives: an id saved
 * with the screen picks its ViewModel, so two gates on one screen never share
 * a model, and a rotation finds the same one. A change of client, gate,
 * language or offerOptional goes through [ConsentGateModel.start], which drops
 * everything still running for the old one.
 */
@Composable
private fun rememberModel(): ConsentGateModel {
    val callSite = rememberSaveable { UUID.randomUUID().toString() }
    val owner = LocalViewModelStoreOwner.current
    return if (owner != null) {
        viewModel(viewModelStoreOwner = owner, key = holderKey(callSite)) { ConsentGateHolder() }.model
    } else {
        val scope = rememberCoroutineScope()
        val model = remember { ConsentGateModel(scope) }
        DisposableEffect(model) { onDispose { model.dispose() } }
        model
    }
}

@Composable
private fun ConsentForm(
    ui: GateUi,
    model: ConsentGateModel,
    labels: ConsentLabels,
    style: AccentStyle,
    dark: Boolean,
    modifier: Modifier,
) {
    Column(
        modifier = modifier
            .verticalScroll(rememberScrollState())
            .padding(20.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Text(labels.title, fontSize = 22.sp, fontWeight = FontWeight.SemiBold, modifier = Modifier.semantics { heading() })
        Text(labels.intro, fontSize = 15.sp, lineHeight = 21.sp)
        for (doc in ui.documents) {
            DocumentCard(doc, isRead = doc.versionId in ui.read, isAgreed = doc.versionId in ui.agreed, labels, style, model)
        }
        FilledButton(
            label = if (ui.busy) labels.submitting else labels.submit,
            style = style,
            enabled = ui.ready && !ui.busy,
            modifier = Modifier.padding(top = 8.dp),
            onClick = model::submitAsync,
        )
    }
    ui.open?.let { doc ->
        Reader(
            doc = doc,
            closeLabel = labels.close,
            style = style,
            dark = dark,
            onClose = model::close,
            accept = ReaderAccept(
                label = labels.acceptAndClose,
                scrollLabel = labels.scrollToEnd,
                onEnd = { model.markRead(doc) },
                onAccept = { model.acceptInReader(doc) },
            ),
        )
    }
}

private val Hairline = Color(0xFFC7C7CC)

@Composable
private fun DocumentCard(
    doc: ConsentDocument,
    isRead: Boolean,
    isAgreed: Boolean,
    labels: ConsentLabels,
    style: AccentStyle,
    model: ConsentGateModel,
) {
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .border(BorderStroke(0.5.dp, Hairline), RoundedCornerShape(10.dp))
            .padding(14.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
            Text(doc.title, fontSize = 17.sp, fontWeight = FontWeight.SemiBold, modifier = Modifier.weight(1f, fill = false))
            if (!doc.required) {
                Text(
                    labels.optional,
                    fontSize = 12.sp,
                    color = Color(0xFF6E6E73),
                    modifier = Modifier
                        .border(BorderStroke(0.5.dp, Hairline), RoundedCornerShape(4.dp))
                        .padding(horizontal = 6.dp, vertical = 1.dp),
                )
            }
        }
        if (isRead) {
            // Read before: a text link, still with a 48 dp target.
            Box(
                modifier = Modifier
                    .heightIn(min = 48.dp)
                    .clickable(role = Role.Button) { model.open(doc) },
                contentAlignment = Alignment.CenterStart,
            ) {
                Text(labels.reread, fontSize = 15.sp, fontWeight = FontWeight.SemiBold, color = style.fill)
            }
        } else {
            // The first thing to do: a clear button, 48 dp tall.
            OutlinedButton(labels.read, style, onClick = { model.open(doc) })
        }
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .toggleable(value = isAgreed, enabled = isRead, role = Role.Checkbox) { model.toggle(doc) }
                .alpha(if (isRead) 1f else 0.5f)
                .padding(vertical = 4.dp),
            horizontalArrangement = Arrangement.spacedBy(10.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            val box = RoundedCornerShape(5.dp)
            Box(
                modifier = Modifier
                    .size(22.dp)
                    .background(if (isAgreed) style.fill else Color.Transparent, box)
                    .border(BorderStroke(1.5.dp, if (isAgreed) style.fill else Color(0xFF8E8E93)), box),
                contentAlignment = Alignment.Center,
            ) {
                if (isAgreed) Text("✓", color = style.text, fontSize = 14.sp, fontWeight = FontWeight.Bold)
            }
            Text(if (isRead) labels.agree else labels.readFirst, fontSize = 15.sp, lineHeight = 21.sp)
        }
    }
}

@Composable
internal fun FilledButton(
    label: String,
    style: AccentStyle,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    onClick: () -> Unit,
) {
    Box(
        modifier = modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(10.dp))
            .background(if (enabled) style.fill else style.disabledFill)
            .clickable(enabled = enabled, role = Role.Button, onClick = onClick)
            .padding(vertical = 14.dp, horizontal = 20.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(label, color = if (enabled) style.text else style.disabledText, fontSize = 16.sp, fontWeight = FontWeight.SemiBold)
    }
}

/** A small outlined button in the accent, at least 48 dp tall. */
@Composable
internal fun OutlinedButton(label: String, style: AccentStyle, modifier: Modifier = Modifier, onClick: () -> Unit) {
    val shape = RoundedCornerShape(8.dp)
    Box(
        modifier = modifier
            .heightIn(min = 48.dp)
            .clip(shape)
            .border(BorderStroke(1.5.dp, style.fill), shape)
            .clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = 16.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(label, color = style.fill, fontSize = 15.sp, fontWeight = FontWeight.SemiBold)
    }
}

/** Whether a surface colour is dark: the SDK's reader and accent follow the Compose theme, not the Activity's. */
internal fun Color.isDark(): Boolean = luminance() < 0.5f
