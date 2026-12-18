package com.kodbrew.openconsentry.android

import android.annotation.SuppressLint
import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Handler
import android.os.Looper
import android.view.accessibility.AccessibilityManager
import android.webkit.JavascriptInterface
import android.webkit.WebResourceRequest
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsFocusedAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.compose.ui.window.DialogWindowProvider
import androidx.core.view.WindowCompat
import com.kodbrew.openconsentry.ConsentDocument
import java.util.Locale

/**
 * The gate reader's footer. With [scrollRequired] Accept unlocks at the end
 * of the text; without it, at once.
 */
internal class ReaderAccept(
    val scrollRequired: Boolean,
    val onEnd: () -> Unit,
    val onAccept: () -> Unit,
)

/** Test tags of the reader's text and its reading-progress bar. */
internal const val READER_TEXT_TAG = "oc-reader-text"
internal const val READER_PROGRESS_TAG = "oc-reader-progress"

/** What the reader shows. */
internal sealed interface ReaderContent {
    data class Text(val doc: ConsentDocument) : ReaderContent

    data object Loading : ReaderContent

    class Failed(val retry: () -> Unit) : ReaderContent
}

/**
 * One document in the reader. With [accept] (the gate) it has a reading
 * progress bar and the Accept footer; without it (openDocument, a paywall
 * link) only Close.
 */
@Composable
internal fun Reader(
    doc: ConsentDocument,
    labels: ConsentLabels,
    onClose: () -> Unit,
    onPresented: () -> Unit = {},
    accept: ReaderAccept? = null,
) {
    val latest by rememberUpdatedState(onPresented)
    LaunchedEffect(doc.versionId) { latest() }
    ReaderDialog(onClose) { wide -> ReaderBody(ReaderContent.Text(doc), labels, onClose, accept, wide) }
}

/**
 * The reader's window: full screen under 600 dp, from 600 dp a 760 dp
 * dialog on the scrim (a tap on the scrim closes it). Back closes it too.
 */
@Composable
internal fun ReaderDialog(onClose: () -> Unit, content: @Composable ColumnScope.(wide: Boolean) -> Unit) {
    val t = LocalOcTheme.current
    Dialog(
        onDismissRequest = onClose,
        properties = DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false),
    ) {
        val view = LocalView.current
        val window = (view.parent as? DialogWindowProvider)?.window
        BoxWithConstraints(Modifier.fillMaxSize()) {
            val maxW = maxWidth
            val maxH = maxHeight
            val lightBars = !t.dark && maxW < WideFrom
            SideEffect {
                // The scrim is drawn here, in the theme's colour, instead of the window's dim;
                // the reader runs edge to edge, so the system bars' icons follow its ground.
                window?.let {
                    it.setDimAmount(0f)
                    val bars = WindowCompat.getInsetsController(it, view)
                    bars.isAppearanceLightStatusBars = lightBars
                    bars.isAppearanceLightNavigationBars = lightBars
                }
            }
            if (maxW < WideFrom) {
                // The header is laid out before the WebView and never scrolls, so it
                // shows on the first frame; the insets keep it clear of the system bars.
                Column(Modifier.fillMaxSize().background(t.surface).windowInsetsPadding(WindowInsets.safeDrawing)) {
                    content(false)
                }
            } else {
                val shape = RoundedCornerShape(t.largeRadius)
                Box(
                    Modifier
                        .fillMaxSize()
                        .background(t.scrim)
                        .pointerInput(onClose) { detectTapGestures { onClose() } },
                    contentAlignment = Alignment.Center,
                ) {
                    Column(
                        Modifier
                            .width(760.dp.coerceAtMost(maxW - 32.dp))
                            .height(maxH * 0.9f)
                            .clip(shape)
                            .background(t.surface)
                            .border(BorderStroke(1.dp, t.divider), shape)
                            .pointerInput(Unit) { detectTapGestures { } },
                    ) { content(true) }
                }
            }
        }
    }
}

@Composable
internal fun ColumnScope.ReaderBody(
    content: ReaderContent,
    labels: ConsentLabels,
    onClose: () -> Unit,
    accept: ReaderAccept?,
    wide: Boolean,
) {
    val t = LocalOcTheme.current
    val doc = (content as? ReaderContent.Text)?.doc
    var atEnd by remember(doc?.versionId) { mutableStateOf(false) }
    var progress by remember(doc?.versionId) { mutableFloatStateOf(0f) }
    val reachedEnd = {
        progress = 1f
        if (!atEnd) {
            atEnd = true
            accept?.onEnd?.invoke()
        }
    }

    ReaderHeader(doc, labels, onClose, progress = if (accept != null && doc != null) progress else null)
    Box(Modifier.weight(1f).fillMaxWidth()) {
        when {
            content is ReaderContent.Loading -> ReaderLoading(labels, wide)
            content is ReaderContent.Failed -> StateView(
                icon = OcIcons.Alert,
                title = labels.documentError,
                body = labels.errorDetail,
                alert = true,
                modifier = Modifier.fillMaxSize(),
                action = labels.retry,
                actionIcon = OcIcons.Reload,
                onAction = content.retry,
            )
            doc != null && doc.bodyHtml.isNullOrBlank() -> {
                // Nothing to scroll: the end is reached.
                LaunchedEffect(doc.versionId) { reachedEnd() }
                StateView(
                    icon = OcIcons.Inbox,
                    title = labels.documentEmpty,
                    body = labels.documentEmptyDetail,
                    alert = false,
                    modifier = Modifier.fillMaxSize(),
                )
            }
            doc != null -> {
                val context = LocalContext.current
                val style = pageStyle(t.colors, t.dark, t.webFont, wide, screenReaderOn(context))
                ReaderWebView(
                    html = remember(doc, style.dark, style.text, style.surface, style.accentText, style.font, wide, style.screenReader) {
                        readerPage(doc, style)
                    },
                    // The WebView's own ground, so no other colour shows before the page paints.
                    background = 0xFF000000.toInt() or t.colors.tokens.surface,
                    modifier = Modifier.fillMaxSize().clipToBounds().testTag(READER_TEXT_TAG),
                    onEnd = reachedEnd,
                    onProgress = { if (!atEnd) progress = it },
                )
            }
        }
    }
    if (accept != null && doc != null) {
        Column(Modifier.fillMaxWidth().background(t.surface)) {
            Divider()
            val ready = atEnd || !accept.scrollRequired
            Row(
                Modifier.fillMaxWidth().padding(horizontal = if (wide) 28.dp else 20.dp, vertical = if (wide) 16.dp else 12.dp),
                horizontalArrangement = Arrangement.End,
            ) {
                val m = if (wide) Modifier.widthIn(min = 220.dp) else Modifier.fillMaxWidth()
                if (ready) {
                    PrimaryButton(labels.acceptAndClose, accept.onAccept, m, icon = OcIcons.Check)
                } else {
                    PrimaryButton(labels.scrollToEnd, {}, m, enabled = false)
                }
            }
        }
    }
}

/** Title (one line), the version and language in the Label style, and Close; the progress bar on its bottom edge. */
@Composable
private fun ReaderHeader(doc: ConsentDocument?, labels: ConsentLabels, onClose: () -> Unit, progress: Float?) {
    val t = LocalOcTheme.current
    Box(Modifier.fillMaxWidth().background(t.surface)) {
        Row(
            Modifier.fillMaxWidth().padding(start = 20.dp, end = 8.dp, top = 8.dp, bottom = 8.dp),
            horizontalArrangement = Arrangement.spacedBy(12.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column(Modifier.weight(1f).padding(vertical = 4.dp)) {
                if (doc != null) {
                    Text(
                        doc.title,
                        style = t.style(17.sp, 22.sp, t.text, FontWeight.SemiBold),
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.semantics { heading() },
                    )
                    Spacer(Modifier.height(3.dp))
                    Text(
                        upper(labels.versionText(doc.version) + " · " + languageName(doc.language), doc.language),
                        style = t.labelStyle(),
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
            CloseButton(labels.close, onClose)
        }
        Divider(Modifier.align(Alignment.BottomStart))
        if (progress != null) {
            Box(
                Modifier
                    .align(Alignment.BottomStart)
                    .fillMaxWidth(progress.coerceIn(0f, 1f))
                    .height(3.dp)
                    .background(t.accentLine)
                    .testTag(READER_PROGRESS_TAG),
            )
        }
    }
}

/** The language's own name, for example "English" or "Türkçe". */
internal fun languageName(language: String): String {
    if (language.isBlank()) return ""
    val locale = Locale.forLanguageTag(language)
    val name = locale.getDisplayLanguage(locale).ifBlank { language }
    return name.replaceFirstChar { it.titlecase(locale) }
}

@Composable
private fun CloseButton(label: String, onClose: () -> Unit) {
    val t = LocalOcTheme.current
    val interaction = remember { MutableInteractionSource() }
    val focused by interaction.collectIsFocusedAsState()
    Row(
        Modifier
            .focusRing(focused, t.accentLine, t.radius)
            .heightIn(min = 48.dp)
            .widthIn(min = 48.dp)
            .clip(RoundedCornerShape(t.radius))
            .clickable(interactionSource = interaction, indication = null, role = Role.Button, onClick = onClose)
            .padding(horizontal = 12.dp),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        OcIcon(OcIcons.Close, t.text, 18.dp)
        Text(label, style = t.style(16.sp, 20.sp, t.text, FontWeight.SemiBold))
    }
}

@Composable
private fun ReaderLoading(labels: ConsentLabels, wide: Boolean) {
    val t = LocalOcTheme.current
    Column(
        Modifier.fillMaxSize().padding(horizontal = if (wide) 40.dp else 20.dp, vertical = if (wide) 28.dp else 20.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        ProgressLine(labels.loading, icon = { Spinner(t.secondaryText) }, modifier = Modifier.padding(bottom = 6.dp))
        for (w in listOf(0.96f, 0.88f, 0.92f, 0.6f, 0f, 0.4f, 0.94f, 0.9f, 0.7f)) {
            if (w == 0f) Spacer(Modifier.height(10.dp)) else Skeleton(14.dp, w)
        }
    }
}

/** True when a screen reader such as TalkBack is on. */
private fun screenReaderOn(context: Context): Boolean {
    val am = context.getSystemService(Context.ACCESSIBILITY_SERVICE) as? AccessibilityManager ?: return false
    return am.isEnabled && am.isTouchExplorationEnabled
}

/**
 * The reader's WebView. JavaScript is on only for the page's own script, which
 * reports the progress and the end through [READER_BRIDGE]. No network loads,
 * no file or content access, no new windows; navigation follows
 * [readerNavigation]. The text size follows the system's. A new [html] (another
 * document, theme or layout) loads in the same WebView; the same one never
 * loads again.
 */
@SuppressLint("SetJavaScriptEnabled")
@Composable
private fun ReaderWebView(
    html: String,
    background: Int,
    modifier: Modifier,
    onEnd: () -> Unit,
    onProgress: (Float) -> Unit,
) {
    val latestOnEnd by rememberUpdatedState(onEnd)
    val latestOnProgress by rememberUpdatedState(onProgress)
    AndroidView(
        modifier = modifier,
        factory = { context ->
            WebView(context).apply {
                settings.javaScriptEnabled = true
                settings.javaScriptCanOpenWindowsAutomatically = false
                // target=_blank links then come to shouldOverrideUrlLoading like any other link.
                settings.setSupportMultipleWindows(false)
                settings.allowFileAccess = false
                settings.allowContentAccess = false
                settings.domStorageEnabled = false
                settings.setGeolocationEnabled(false)
                // The page is complete as given: no images, fonts or frames from the network.
                settings.blockNetworkLoads = true
                settings.textZoom = (context.resources.configuration.fontScale * 100).toInt()
                webViewClient = ReaderClient()
                addJavascriptInterface(ReaderBridge({ latestOnEnd() }, { latestOnProgress(it) }), READER_BRIDGE)
            }
        },
        update = { view ->
            view.setBackgroundColor(background)
            if (view.tag != html) {
                view.tag = html
                view.loadDataWithBaseURL("about:blank", html, "text/html", "utf-8", null)
            }
        },
        onRelease = { view ->
            view.removeJavascriptInterface(READER_BRIDGE)
            view.destroy()
        },
    )
}

/** Receives the page's messages on a WebView thread and passes them to the main thread. */
internal class ReaderBridge(private val onEnd: () -> Unit, private val onProgress: (Float) -> Unit = {}) {
    private val main = Handler(Looper.getMainLooper())

    @JavascriptInterface
    fun postMessage(message: String) {
        when {
            message == "end" -> main.post { onEnd() }
            message.startsWith("p:") -> message.substring(2).toFloatOrNull()?.let { p ->
                main.post { onProgress(p.coerceIn(0f, 1f)) }
            }
        }
    }
}

private class ReaderClient : WebViewClient() {
    override fun shouldOverrideUrlLoading(view: WebView, request: WebResourceRequest): Boolean {
        val url = request.url?.toString()
        return when (readerNavigation(url)) {
            ReaderNavigation.Allow -> false
            ReaderNavigation.OpenExternally -> {
                // Only a link in the page itself, never a frame loading on its own.
                if (request.isForMainFrame && url != null) openExternally(view.context, url)
                true
            }
            ReaderNavigation.Block -> true
        }
    }
}

private fun openExternally(context: Context, url: String) {
    val intent = Intent(Intent.ACTION_VIEW, Uri.parse(url))
        .addCategory(Intent.CATEGORY_BROWSABLE)
        .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
    try {
        context.startActivity(intent)
    } catch (e: ActivityNotFoundException) {
        // No app for this link; the reader stays as it is.
    }
}
