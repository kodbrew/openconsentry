package com.kodbrew.openconsentry.android

import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.text.LinkAnnotation
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextLinkStyles
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.withLink
import androidx.compose.ui.unit.sp
import com.kodbrew.openconsentry.ConsentClient
import com.kodbrew.openconsentry.GateResult
import com.kodbrew.openconsentry.clickwrapDocuments

/**
 * The line under a purchase button: "By tapping Buy you agree to Terms of use
 * and Privacy notice.", with each of the gate's pending contracts and notices
 * as a link that opens it in the SDK's reader. Show it next to the button,
 * and call [ConsentClient.recordClickwrap] with the same [gate] when the
 * button is tapped.
 *
 * Once the sentence was laid out on screen with every link, the footer notes
 * it in [ConsentClient.clickwrap], so the recording says `links_shown: true`;
 * a document opened from it counts as opened. It shows nothing when the gate
 * has no pending contracts or notices. Consent documents are never listed:
 * ask for those with [ConsentGate].
 *
 * @param client The client, with a client token from your backend.
 * @param gate The gate check whose documents the button accepts.
 * @param actionLabel The button's label, as shown on it, for example "Buy".
 * @param labels [ClickwrapLabels.En] (default), [ClickwrapLabels.Tr], or your own.
 * @param accentColor Colour of the links; the same default and dark-theme rule as [ConsentGate].
 * @param onError Called when a document cannot be opened.
 */
@Composable
public fun ClickwrapFooter(
    client: ConsentClient,
    gate: GateResult,
    actionLabel: String,
    modifier: Modifier = Modifier,
    labels: ClickwrapLabels = ClickwrapLabels.En,
    accentColor: Color = Color.Unspecified,
    textAlign: TextAlign = TextAlign.Center,
    onError: ((Throwable) -> Unit)? = null,
) {
    val docs = clickwrapDocuments(gate)
    if (docs.isEmpty()) return
    val reader = rememberDocumentReader(client, language = gate.language.ifEmpty { null }, onError = onError)
    val dark = MaterialTheme.colorScheme.surface.isDark()
    val style = accentStyle(accentColor, dark)
    val keys = docs.map { it.document }
    val linkStyle = TextLinkStyles(SpanStyle(color = style.fill, fontWeight = FontWeight.SemiBold, textDecoration = TextDecoration.Underline))
    val parts = clickwrapParts(labels.text, actionLabel, docs.map { it.title.ifEmpty { it.name.ifEmpty { it.document } } }, labels.and)
    val text = buildAnnotatedString {
        for (part in parts) {
            when (part) {
                is ClickwrapPart.Text -> append(part.text)
                is ClickwrapPart.Link -> withLink(
                    LinkAnnotation.Clickable(tag = keys[part.index], styles = linkStyle) { reader.openDocument(keys[part.index]) },
                ) { append(part.text) }
            }
        }
    }
    // Every link is on screen once the sentence was laid out without clipping and placed with a size.
    var complete by remember(keys) { mutableStateOf(false) }
    Text(
        text,
        modifier = modifier.onGloballyPositioned { c ->
            if (complete && c.isAttached && c.size.width > 0 && c.size.height > 0) client.clickwrap.markLinksShown(keys)
        },
        color = if (dark) SecondaryTextDark else SecondaryTextLight,
        fontSize = 13.sp,
        lineHeight = 18.sp,
        textAlign = textAlign,
        onTextLayout = { r -> complete = !r.hasVisualOverflow && r.lineCount > 0 },
    )
    DocumentReaderSheet(reader, labels, accentColor)
}
