package com.kodbrew.openconsentry.android

import android.app.Activity
import android.app.Application
import android.content.Context
import android.content.ContextWrapper
import android.os.Bundle
import android.view.ViewTreeObserver
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsFocusedAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.isTraversalGroup
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.LineHeightStyle
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.em
import androidx.compose.ui.unit.sp
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import androidx.lifecycle.viewmodel.compose.LocalViewModelStoreOwner
import androidx.lifecycle.viewmodel.compose.viewModel
import com.kodbrew.openconsentry.ConsentClient
import com.kodbrew.openconsentry.ConsentDocument
import com.kodbrew.openconsentry.GateResult
import com.kodbrew.openconsentry.Receipt
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.delay
import kotlinx.serialization.json.JsonObject
import java.util.UUID

/**
 * Shows the gate's pending documents and shows [content] only after the
 * server answers allow. Each document has a Read button that opens it in the
 * reader; its box unlocks once the text was opened, or scrolled to the end
 * when that is required. Optional documents are unticked boxes that never
 * block; an unticked one is recorded as declined. Errors keep the gate closed.
 *
 * Under 600 dp wide the gate fills its space and the reader the screen; from
 * 600 dp both are dialogs.
 *
 * @param client The client, with a client token from your backend. Create it once, outside the
 *   composable (your DI graph, a ViewModel, or a `remember` keyed by the signed-in user): every new
 *   client starts a new check, so `ConsentGate(client = ConsentClient(…))` checks again on every
 *   recomposition.
 * @param gate Gate key, for example `"signup"`.
 * @param language Language of the texts (default: the workspace's).
 * @param labels [ConsentLabels.En] (default), [ConsentLabels.Tr], or your own.
 * @param offerOptional Also offer optional documents when the gate already allows. They never block.
 * @param metadata Stored with the decisions, for example `{"screen": "signup"}`.
 * @param theme Colours, corner radius and font; per value it wins over the workspace's Appearance from
 *   the server, which wins over the defaults. Default: [LocalOpenConsentryTheme].
 * @param requireScrollToEnd Whether a box unlocks only once its text was scrolled to the end (true) or as
 *   soon as it was opened (false). Null (default) follows the gate's setting in the panel.
 * @param onAllow Called once the gate allows, with the receipt when decisions were just recorded.
 * @param onError Called with a [com.kodbrew.openconsentry.ConsentException] when the check or the recording fails. The gate stays closed.
 * @param loading Shown while checking. Default (null): the gate's title with placeholder cards.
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
    theme: OpenConsentryTheme = LocalOpenConsentryTheme.current,
    requireScrollToEnd: Boolean? = null,
    onAllow: ((GateResult, Receipt?) -> Unit)? = null,
    onError: ((Throwable) -> Unit)? = null,
    loading: (@Composable () -> Unit)? = null,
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
        model.setScrollOverride(requireScrollToEnd)
        // The callbacks, then the check for this key; after a rotation, an
        // allow that came in meanwhile goes to this onAllow.
        model.attach(key, onAllow, onError)
    }

    val ui by model.state.collectAsState()
    // start() runs after this frame; until then a state for the old key shows as loading.
    val shown = ui.shownFor(key)
    when {
        shown == GateState.Allowed -> content()
        shown == GateState.Loading && loading != null -> loading()
        else -> ProvideOcTheme(theme, ui.theme) {
            GateView(shown, ui, model, labels, modifier)
        }
    }
}

/** The gate's own screens: loading, error, the form and its reader. */
@Composable
internal fun GateView(shown: GateState, ui: GateUi, model: ConsentGateModel, labels: ConsentLabels, modifier: Modifier) {
    GateFrame(modifier) { wide ->
        when (shown) {
            GateState.Loading -> LoadingGate(labels, wide)
            GateState.Error -> StateView(
                icon = OcIcons.Alert,
                title = labels.error,
                body = labels.errorDetail,
                alert = true,
                modifier = Modifier.fillMaxWidth().weight(1f, fill = !wide).padding(vertical = if (wide) 24.dp else 0.dp),
                action = labels.retry,
                actionIcon = OcIcons.Reload,
                onAction = model::retry,
            )
            is GateState.Consent -> ConsentForm(ui, model, labels, wide)
            GateState.Allowed -> Unit
        }
    }
    val doc = ui.open
    if (doc != null && shown is GateState.Consent) {
        Reader(
            doc = doc,
            labels = labels,
            onClose = model::close,
            onPresented = { model.markOpened(doc) },
            accept = ReaderAccept(
                scrollRequired = ui.scrollRequired,
                onEnd = { model.markScrolled(doc) },
                onAccept = { model.acceptInReader(doc) },
            ),
        )
    }
}

/** Defaults of [ConsentGate]. */
public object ConsentGateDefaults {
    /** A plain loading view: a spinner. The gate's own loading view is its title with placeholder cards. */
    @Composable
    public fun Spinner(label: String, modifier: Modifier = Modifier) {
        Box(modifier.fillMaxSize().padding(24.dp), contentAlignment = Alignment.Center) {
            CircularProgressIndicator(Modifier.semantics { contentDescription = label })
        }
    }
}

private data class StartKey(val client: ConsentClient, val gate: String, val language: String?, val offerOptional: Boolean)

/**
 * The gate models of one ViewModelStoreOwner (a screen), one per ConsentGate
 * call site. A model lives while its call site is in the composition, and
 * through a rotation; [release] drops it when the call site leaves.
 */
internal class ConsentGateModels(private val scope: CoroutineScope) {
    private val models = HashMap<String, ConsentGateModel>()

    fun get(callSite: String): ConsentGateModel = models.getOrPut(callSite) { ConsentGateModel(scope) }

    /** The call site is gone: its model stops, and nothing it still runs reports. */
    fun release(callSite: String) {
        models.remove(callSite)?.dispose()
    }

    /** The screen is recreated (a rotation): the model keeps running, without the old screen's callbacks. */
    fun detach(callSite: String) {
        models[callSite]?.detach()
    }

    /**
     * The recreated screen has composed: a model that no call site took back
     * (its gate is no longer shown, for example `if (show)` with a `show` that
     * was not saved) is released.
     */
    fun releaseDetached() {
        val gone = models.filterValues { it.isDetached }.keys
        gone.forEach(::release)
    }

    fun clear() {
        models.values.forEach { it.dispose() }
        models.clear()
    }
}

/** Keeps the gate models in a ViewModel when there is an owner, so a rotation keeps the form. */
internal class ConsentGateHolder : ViewModel() {
    val models = ConsentGateModels(viewModelScope)
    private var cancelSweep: (() -> Unit)? = null

    /**
     * [callSite] left with [activity], which is being recreated: its model
     * is detached, and every model still detached once the new activity has
     * composed is released.
     */
    fun detach(callSite: String, activity: Activity) {
        models.detach(callSite)
        if (cancelSweep == null) {
            cancelSweep = afterRecreated(activity) {
                cancelSweep = null
                models.releaseDetached()
            }
        }
    }

    override fun onCleared() {
        cancelSweep?.invoke()
        cancelSweep = null
        models.clear()
    }
}

/**
 * Runs [action] once the activity that replaces [old] (same class, same task)
 * has drawn its first frame, so every call site it still shows has composed:
 * resumed comes before the window shows the composition, and a call site in a
 * lazy list or under BoxWithConstraints composes only in the first layout.
 * Returns a function that cancels it.
 */
private fun afterRecreated(old: Activity, action: () -> Unit): () -> Unit {
    val app = old.application
    var cancelled = false
    val callbacks = object : Application.ActivityLifecycleCallbacks {
        override fun onActivityResumed(activity: Activity) {
            if (activity === old || activity.javaClass != old.javaClass || activity.taskId != old.taskId) return
            app.unregisterActivityLifecycleCallbacks(this)
            val decor = activity.window.decorView
            decor.viewTreeObserver.addOnPreDrawListener(object : ViewTreeObserver.OnPreDrawListener {
                override fun onPreDraw(): Boolean {
                    decor.viewTreeObserver.removeOnPreDrawListener(this)
                    decor.post { if (!cancelled) action() }
                    return true
                }
            })
        }

        override fun onActivityCreated(activity: Activity, savedInstanceState: Bundle?) = Unit

        override fun onActivityStarted(activity: Activity) = Unit

        override fun onActivityPaused(activity: Activity) = Unit

        override fun onActivityStopped(activity: Activity) = Unit

        override fun onActivitySaveInstanceState(activity: Activity, outState: Bundle) = Unit

        override fun onActivityDestroyed(activity: Activity) = Unit
    }
    app.registerActivityLifecycleCallbacks(callbacks)
    return {
        cancelled = true
        app.unregisterActivityLifecycleCallbacks(callbacks)
    }
}

/**
 * One model per call site, for as long as the call site is in the
 * composition: an id saved with the screen picks it, so two gates on one
 * screen never share a model, and a rotation finds the same one. When the
 * call site leaves the composition for any other reason (`if (show)
 * ConsentGate(…)`, navigating away), the model is dropped with what it still
 * runs, so a late answer never calls onAllow. A rotation detaches the model
 * from the old screen's callbacks; the new screen's composition takes it back
 * (and gets an allow that came in meanwhile), and a model it does not take
 * back is dropped once the new screen has drawn. A change of client, gate,
 * language or offerOptional goes through [ConsentGateModel.start], which drops
 * everything still running for the old one.
 */
@Composable
private fun rememberModel(): ConsentGateModel {
    val callSite = rememberSaveable { UUID.randomUUID().toString() }
    val owner = LocalViewModelStoreOwner.current
    return if (owner != null) {
        val context = LocalContext.current
        val holder = viewModel(viewModelStoreOwner = owner, key = "openconsentry.ConsentGate") { ConsentGateHolder() }
        val model = remember(holder, callSite) { holder.models.get(callSite) }
        DisposableEffect(holder, callSite) {
            onDispose {
                val activity = context.findActivity()
                // A rotation recreates the screen and keeps the form, without the old screen's callbacks.
                if (activity?.isChangingConfigurations == true) {
                    holder.detach(callSite, activity)
                } else {
                    holder.models.release(callSite)
                }
            }
        }
        model
    } else {
        val scope = rememberCoroutineScope()
        val model = remember { ConsentGateModel(scope) }
        DisposableEffect(model) { onDispose { model.dispose() } }
        model
    }
}

private tailrec fun Context.findActivity(): Activity? = when (this) {
    is Activity -> this
    is ContextWrapper -> baseContext.findActivity()
    else -> null
}

/** Width from which the gate and the reader are dialogs. */
internal val WideFrom = 600.dp

/**
 * The gate's frame: under 600 dp it fills its space on the background; from
 * 600 dp it is a 560 dp dialog, at most 90 % of the height, on the scrim.
 */
@Composable
private fun GateFrame(modifier: Modifier, content: @Composable ColumnScope.(wide: Boolean) -> Unit) {
    val t = LocalOcTheme.current
    BoxWithConstraints(modifier.fillMaxSize().background(t.background)) {
        val maxH = maxHeight
        if (maxWidth < WideFrom) {
            // Edge to edge: the top bar's inset here, the bottom one in the pinned footer.
            Column(Modifier.fillMaxSize().windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Top + WindowInsetsSides.Horizontal))) {
                content(false)
            }
        } else {
            val shape = RoundedCornerShape(t.largeRadius)
            Box(Modifier.fillMaxSize().background(t.scrim), contentAlignment = Alignment.Center) {
                Column(
                    Modifier
                        .width(560.dp)
                        .heightIn(max = maxH * 0.9f)
                        .clip(shape)
                        .background(t.background)
                        .border(BorderStroke(1.dp, t.divider), shape)
                        .semantics { isTraversalGroup = true },
                ) { content(true) }
            }
        }
    }
}

private val PaddingPhone = PaddingValues(start = 20.dp, end = 20.dp, top = 12.dp, bottom = 16.dp)
private val PaddingWide = PaddingValues(start = 28.dp, end = 28.dp, top = 28.dp, bottom = 20.dp)

@Composable
private fun ColumnScope.ConsentForm(ui: GateUi, model: ConsentGateModel, labels: ConsentLabels, wide: Boolean) {
    val docs = ui.documents
    if (docs.isEmpty()) {
        StateView(
            icon = OcIcons.Done,
            title = labels.emptyTitle,
            body = labels.emptyDetail,
            alert = false,
            modifier = Modifier.fillMaxWidth().weight(1f, fill = !wide).padding(vertical = if (wide) 24.dp else 0.dp),
            action = labels.submit,
            onAction = model::submitAsync,
        )
        return
    }
    Column(
        modifier = Modifier
            .weight(1f, fill = !wide)
            .verticalScroll(rememberScrollState())
            .padding(if (wide) PaddingWide else PaddingPhone),
    ) {
        Header(labels)
        Spacer(Modifier.height(20.dp))
        Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
            for (doc in docs) {
                DocumentCard(
                    doc = doc,
                    unlocked = ui.unlocked(doc),
                    agreed = doc.versionId in ui.agreed,
                    labels = labels,
                    onRead = { model.open(doc) },
                    onToggle = { model.toggle(doc) },
                )
            }
        }
    }
    val (accepted, required) = ui.progress
    Footer(
        wide = wide,
        status = { m ->
            val t = LocalOcTheme.current
            when {
                ui.saveError -> ErrorBanner(labels.saveError, m)
                required > 0 -> ProgressLine(
                    labels.progressText(accepted, required),
                    icon = {
                        if (accepted >= required) OcIcon(OcIcons.Done, t.secondaryText, 16.dp) else PendingIcon(t.secondaryText)
                    },
                    modifier = m,
                )
                else -> Spacer(m)
            }
        },
        button = { m ->
            PrimaryButton(
                label = if (ui.busy) labels.submitting else labels.submit,
                onClick = model::submitAsync,
                enabled = ui.ready && !ui.busy,
                busy = ui.busy,
                modifier = m,
            )
        },
    )
}

@Composable
private fun ColumnScope.LoadingGate(labels: ConsentLabels, wide: Boolean) {
    val t = LocalOcTheme.current
    // Placeholders only after 150 ms, so a quick answer never flashes them.
    var placeholders by remember { mutableStateOf(false) }
    LaunchedEffect(Unit) {
        delay(150)
        placeholders = true
    }
    Column(Modifier.fillMaxWidth().padding(if (wide) PaddingWide else PaddingPhone)) {
        Header(labels)
        Spacer(Modifier.height(20.dp))
        if (placeholders) {
            Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                repeat(2) { i ->
                    val shape = RoundedCornerShape(t.radius)
                    Column(
                        Modifier
                            .fillMaxWidth()
                            .clip(shape)
                            .background(t.surface)
                            .border(BorderStroke(1.dp, t.divider), shape)
                            .padding(16.dp),
                        verticalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        Skeleton(18.dp, if (i == 0) 0.62f else 0.48f)
                        Skeleton(12.dp, 0.26f)
                        Skeleton(48.dp, 1f, Modifier.padding(top = 6.dp), radius = t.radius)
                        Skeleton(20.dp, 0.7f, Modifier.padding(top = 6.dp))
                    }
                }
            }
        }
    }
    Footer(
        wide = wide,
        status = { m -> ProgressLine(labels.loadingDocuments, icon = { Spinner(t.secondaryText) }, modifier = m) },
        button = { m -> PrimaryButton(labels.submit, {}, m, enabled = false) },
        pushDown = !wide,
    )
}

@Composable
private fun Header(labels: ConsentLabels) {
    val t = LocalOcTheme.current
    Text(
        labels.title,
        style = t.style(24.sp, 30.sp, t.text, FontWeight.SemiBold, (-0.01).em),
        modifier = Modifier.semantics { heading() },
    )
    Spacer(Modifier.height(6.dp))
    Text(labels.intro, style = t.style(16.sp, 24.sp, t.secondaryText))
}

/**
 * The pinned footer: the progress line (or the save error) above Continue on
 * a phone, side by side from 600 dp.
 */
@Composable
private fun ColumnScope.Footer(
    wide: Boolean,
    status: @Composable (Modifier) -> Unit,
    button: @Composable (Modifier) -> Unit,
    pushDown: Boolean = false,
) {
    val t = LocalOcTheme.current
    if (pushDown) Spacer(Modifier.weight(1f))
    Column(Modifier.fillMaxWidth().background(t.surface)) {
        Divider()
        if (wide) {
            Row(
                Modifier.fillMaxWidth().padding(horizontal = 28.dp, vertical = 16.dp),
                horizontalArrangement = Arrangement.spacedBy(16.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                status(Modifier.weight(1f))
                button(Modifier.widthIn(min = 180.dp))
            }
        } else {
            Column(
                Modifier
                    .fillMaxWidth()
                    .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Bottom + WindowInsetsSides.Horizontal))
                    .padding(horizontal = 20.dp, vertical = 12.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                status(Modifier.fillMaxWidth())
                button(Modifier.fillMaxWidth())
            }
        }
    }
}

/** One document: title, version line, Read (or Read again), then the checkbox row. */
@Composable
private fun DocumentCard(
    doc: ConsentDocument,
    unlocked: Boolean,
    agreed: Boolean,
    labels: ConsentLabels,
    onRead: () -> Unit,
    onToggle: () -> Unit,
) {
    val t = LocalOcTheme.current
    val shape = RoundedCornerShape(t.radius)
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(shape)
            .background(t.surface)
            .border(BorderStroke(1.dp, t.divider), shape)
            .semantics { isTraversalGroup = true }
            .padding(start = 16.dp, end = 16.dp, top = 16.dp, bottom = 8.dp),
    ) {
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.Top) {
            Column(Modifier.weight(1f)) {
                Text(
                    doc.title,
                    style = t.style(17.sp, 24.sp, t.text, FontWeight.SemiBold),
                    modifier = Modifier.semantics { heading() },
                )
                Spacer(Modifier.height(2.dp))
                Text(upper(versionLine(doc, labels), doc.language), style = t.labelStyle())
            }
            if (!doc.required) Box(Modifier.padding(top = 2.dp)) { Badge(labels.optional, doc.language) }
        }
        if (unlocked) {
            Row(
                Modifier.fillMaxWidth().padding(top = 2.dp),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                ReadAgainLink(labels.reread, onRead)
                Row(horizontalArrangement = Arrangement.spacedBy(4.dp), verticalAlignment = Alignment.CenterVertically) {
                    OcIcon(OcIcons.CheckThin, t.secondaryText, 14.dp)
                    Text(labels.readDone, style = t.style(14.sp, 20.sp, t.secondaryText))
                }
            }
        } else {
            ReadButton(labels.read, onRead, Modifier.padding(top = 12.dp))
        }
        Divider(Modifier.padding(top = 8.dp))
        CheckRow(unlocked, agreed, labels, onToggle)
    }
}

/** "Version 4 · You accepted v3": the version, and the earlier accepted one when there is one. */
internal fun versionLine(doc: ConsentDocument, labels: ConsentLabels): String {
    val accepted = doc.acceptedVersion?.takeIf { it != doc.version }
    return labels.versionText(doc.version) + if (accepted != null) " · " + labels.acceptedText(accepted) else ""
}

/**
 * The whole row toggles, at least 48 dp tall. Locked: a lock in the box, the
 * label in secondaryText and the hint below, announced as disabled with the
 * hint, so the state never depends on colour.
 */
@Composable
private fun CheckRow(unlocked: Boolean, agreed: Boolean, labels: ConsentLabels, onToggle: () -> Unit) {
    val t = LocalOcTheme.current
    val interaction = remember { MutableInteractionSource() }
    val focused by interaction.collectIsFocusedAsState()
    Column(
        Modifier
            .fillMaxWidth()
            .heightIn(min = 48.dp)
            .toggleable(
                value = agreed,
                interactionSource = interaction,
                indication = null,
                enabled = unlocked,
                role = Role.Checkbox,
                onValueChange = { onToggle() },
            ),
    ) {
        Row(
            Modifier.fillMaxWidth().padding(top = 12.dp, bottom = 4.dp),
            horizontalArrangement = Arrangement.spacedBy(12.dp),
            verticalAlignment = Alignment.Top,
        ) {
            // The box sits on the label's first line: the line box is centred on its text, and when
            // a larger system text size makes the line taller than the box, the box moves down by half.
            val line = with(LocalDensity.current) { 24.sp.toDp() }
            Box(Modifier.padding(top = ((line - 24.dp) / 2).coerceAtLeast(0.dp))) {
                CheckBox(checked = agreed, locked = !unlocked, focused = focused)
            }
            Text(
                labels.agree,
                style = t.style(16.sp, 24.sp, if (unlocked) t.text else t.secondaryText)
                    .copy(lineHeightStyle = LineHeightStyle(LineHeightStyle.Alignment.Center, LineHeightStyle.Trim.None)),
            )
        }
        if (!unlocked) {
            Row(
                Modifier.fillMaxWidth().padding(start = 36.dp, bottom = 8.dp),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                OcIcon(OcIcons.Info, t.secondaryText, 16.dp, Modifier.padding(top = 2.dp))
                Text(labels.readFirst, style = t.style(14.sp, 20.sp, t.secondaryText))
            }
        }
    }
}
