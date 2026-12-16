package com.kodbrew.openconsentry.android

import android.annotation.SuppressLint
import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Handler
import android.os.Looper
import android.webkit.JavascriptInterface
import android.webkit.WebResourceRequest
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import com.kodbrew.openconsentry.ConsentDocument

/** The gate reader's Accept button: it unlocks once the text was scrolled to the end. */
internal class ReaderAccept(
    val label: String,
    val scrollLabel: String,
    val onEnd: () -> Unit,
    val onAccept: () -> Unit,
)

/**
 * One document in a full-screen dialog. With [accept] (the gate), Accept
 * unlocks once the text was scrolled to the end; without it (openDocument)
 * the reader only shows the text.
 */
@Composable
internal fun Reader(
    doc: ConsentDocument,
    closeLabel: String,
    style: AccentStyle,
    dark: Boolean,
    onClose: () -> Unit,
    accept: ReaderAccept? = null,
) {
    var atEnd by remember(doc.versionId) { mutableStateOf(false) }
    Dialog(onDismissRequest = onClose, properties = DialogProperties(usePlatformDefaultWidth = false)) {
        Surface(Modifier.fillMaxSize()) {
            // The header is laid out before the WebView and never scrolls, so it
            // shows on the first frame; the insets keep it clear of the status bar.
            Column(Modifier.fillMaxSize().windowInsetsPadding(WindowInsets.safeDrawing)) {
                Row(
                    modifier = Modifier.fillMaxWidth().padding(horizontal = 20.dp, vertical = 14.dp),
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(
                        doc.title,
                        fontSize = 17.sp,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )
                    Text(
                        closeLabel,
                        fontSize = 15.sp,
                        fontWeight = FontWeight.SemiBold,
                        color = style.fill,
                        modifier = Modifier.clickable(role = Role.Button, onClick = onClose).padding(4.dp),
                    )
                }
                ReaderWebView(
                    html = remember(doc, dark) { readerPage(doc, dark) },
                    dark = dark,
                    modifier = Modifier.weight(1f).fillMaxWidth().clipToBounds(),
                    onEnd = {
                        if (!atEnd) {
                            atEnd = true
                            accept?.onEnd?.invoke()
                        }
                    },
                )
                if (accept != null) {
                    FilledButton(
                        label = if (atEnd) accept.label else accept.scrollLabel,
                        style = style,
                        enabled = atEnd,
                        modifier = Modifier.padding(start = 20.dp, end = 20.dp, top = 8.dp, bottom = 12.dp),
                        onClick = accept.onAccept,
                    )
                }
            }
        }
    }
}

/**
 * The reader's WebView. JavaScript is on only for the page's own script, which
 * reports through [READER_BRIDGE] when the end was reached. No network loads,
 * no file or content access, no new windows; navigation follows
 * [readerNavigation].
 */
@SuppressLint("SetJavaScriptEnabled")
@Composable
private fun ReaderWebView(html: String, dark: Boolean, modifier: Modifier, onEnd: () -> Unit) {
    val latestOnEnd by rememberUpdatedState(onEnd)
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
                setBackgroundColor(readerBackground(dark))
                webViewClient = ReaderClient()
                addJavascriptInterface(ReaderBridge { latestOnEnd() }, READER_BRIDGE)
                loadDataWithBaseURL("about:blank", html, "text/html", "utf-8", null)
            }
        },
        onRelease = { view ->
            view.removeJavascriptInterface(READER_BRIDGE)
            view.destroy()
        },
    )
}

/** Receives the page's "end" message on a WebView thread and passes it to the main thread. */
internal class ReaderBridge(private val onEnd: () -> Unit) {
    private val main = Handler(Looper.getMainLooper())

    @JavascriptInterface
    fun postMessage(message: String) {
        if (message == "end") main.post { onEnd() }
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
