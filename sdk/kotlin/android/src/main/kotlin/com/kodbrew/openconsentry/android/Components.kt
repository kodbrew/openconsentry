package com.kodbrew.openconsentry.android

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsFocusedAsState
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.PathEffect
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.em
import androidx.compose.ui.unit.sp
import java.util.Locale

// The building blocks of the gate and the reader, drawn from the resolved
// theme (LocalOcTheme). Sizes are dp and sp, so they follow the system text size.

internal fun OcTheme.style(
    size: TextUnit,
    line: TextUnit,
    color: Color = text,
    weight: FontWeight = FontWeight.Normal,
    spacing: TextUnit = TextUnit.Unspecified,
    family: FontFamily? = fontFamily,
): TextStyle = TextStyle(
    color = color,
    fontSize = size,
    lineHeight = line,
    fontWeight = weight,
    letterSpacing = spacing,
    fontFamily = family,
)

/** The brand's Label style: mono, medium, uppercase in the text's own language, +0.06 em. */
internal fun OcTheme.labelStyle(): TextStyle =
    style(12.sp, 16.sp, secondaryText, FontWeight.Medium, 0.06.em, FontFamily.Monospace)

internal fun upper(s: String, language: String?): String =
    s.uppercase(if (language.isNullOrBlank()) Locale.getDefault() else Locale.forLanguageTag(language))

/**
 * A 2 dp focus ring [gap] outside the element. Compose only focuses clickable
 * elements for a keyboard, switch or D-pad, so a touch never shows it.
 */
internal fun Modifier.focusRing(show: Boolean, color: Color, radius: Dp, gap: Dp = 2.dp): Modifier =
    if (!show) {
        this
    } else {
        drawBehind {
            val w = 2.dp.toPx()
            val out = gap.toPx() + w / 2
            drawRoundRect(
                color = color,
                topLeft = Offset(-out, -out),
                size = Size(size.width + 2 * out, size.height + 2 * out),
                cornerRadius = CornerRadius(radius.toPx() + out),
                style = Stroke(w),
            )
        }
    }

@Composable
internal fun OcIcon(icon: ImageVector, color: Color, size: Dp, modifier: Modifier = Modifier) {
    Icon(icon, contentDescription = null, tint = color, modifier = modifier.size(size))
}

@Composable
internal fun Spinner(color: Color, size: Dp = 16.dp) {
    CircularProgressIndicator(
        modifier = Modifier.size(size),
        color = color,
        strokeWidth = (size.value / 8f).coerceAtLeast(2f).dp,
        trackColor = color.copy(alpha = 0.25f),
        strokeCap = StrokeCap.Round,
    )
}

/** The progress line's icon while a required box is unticked: a dashed circle. */
@Composable
internal fun PendingIcon(color: Color, size: Dp = 16.dp) {
    Canvas(Modifier.size(size)) {
        val s = this.size.minDimension / 24f
        drawCircle(
            color = color,
            radius = 9f * s,
            style = Stroke(width = 2f * s, cap = StrokeCap.Round, pathEffect = PathEffect.dashPathEffect(floatArrayOf(3f * s, 3.3f * s))),
        )
    }
}

/**
 * The primary button. Disabled: a neutral grey with a 1 dp outline, never the
 * accent. Busy: a spinner and [label] in the primary style, and no input.
 */
@Composable
internal fun PrimaryButton(
    label: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    busy: Boolean = false,
    icon: ImageVector? = null,
) {
    val t = LocalOcTheme.current
    val shape = RoundedCornerShape(t.radius)
    val interaction = remember { MutableInteractionSource() }
    val pressed by interaction.collectIsPressedAsState()
    val focused by interaction.collectIsFocusedAsState()
    val active = enabled || busy
    val fill = when {
        !active -> t.disabledFill
        pressed -> t.accentPressed
        else -> t.accent
    }
    val outline = when {
        !active -> BorderStroke(1.dp, t.border)
        t.accentNeedsEdge -> BorderStroke(1.dp, t.accentLine)
        else -> null
    }
    val content = if (active) t.accentForeground else t.secondaryText
    Row(
        modifier = modifier
            .focusRing(focused, t.accentLine, t.radius)
            .heightIn(min = 48.dp)
            .clip(shape)
            .background(fill)
            .then(if (outline != null) Modifier.border(outline, shape) else Modifier)
            .clickable(
                interactionSource = interaction,
                indication = null,
                enabled = enabled && !busy,
                role = Role.Button,
                onClick = onClick,
            )
            .padding(horizontal = 16.dp, vertical = 14.dp),
        horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.CenterHorizontally),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (busy) {
            Spinner(content, 18.dp)
        } else if (icon != null) {
            OcIcon(icon, content, 18.dp)
        }
        Text(label, style = t.style(16.sp, 20.sp, content, FontWeight.SemiBold), textAlign = TextAlign.Center)
    }
}

/** A document's Read button: outlined, full width, a document icon and a chevron. */
@Composable
internal fun ReadButton(label: String, onClick: () -> Unit, modifier: Modifier = Modifier) {
    val t = LocalOcTheme.current
    val shape = RoundedCornerShape(t.radius)
    val interaction = remember { MutableInteractionSource() }
    val pressed by interaction.collectIsPressedAsState()
    val focused by interaction.collectIsFocusedAsState()
    Row(
        modifier = modifier
            .fillMaxWidth()
            .focusRing(focused, t.accentLine, t.radius)
            .heightIn(min = 48.dp)
            .clip(shape)
            .background(if (pressed) t.subtleFill else t.surface)
            .border(BorderStroke(1.dp, t.border), shape)
            .clickable(interactionSource = interaction, indication = null, role = Role.Button, onClick = onClick)
            .padding(horizontal = 16.dp, vertical = 12.dp),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        OcIcon(OcIcons.Document, t.text, 18.dp)
        Text(label, style = t.style(16.sp, 20.sp, t.text, FontWeight.SemiBold), modifier = Modifier.weight(1f))
        OcIcon(OcIcons.Chevron, t.secondaryText, 18.dp)
    }
}

/** "Read again": an underlined link in accentText with a document icon, 48 dp tall. */
@Composable
internal fun ReadAgainLink(label: String, onClick: () -> Unit, modifier: Modifier = Modifier) {
    val t = LocalOcTheme.current
    val interaction = remember { MutableInteractionSource() }
    val focused by interaction.collectIsFocusedAsState()
    Row(
        modifier = modifier
            .heightIn(min = 48.dp)
            .focusRing(focused, t.accentLine, 4.dp, gap = 0.dp)
            .clickable(interactionSource = interaction, indication = null, role = Role.Button, onClick = onClick)
            .padding(end = 4.dp),
        horizontalArrangement = Arrangement.spacedBy(6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        OcIcon(OcIcons.Document, t.accentText, 16.dp)
        Text(
            label,
            style = t.style(15.sp, 20.sp, t.accentText, FontWeight.SemiBold).copy(textDecoration = TextDecoration.Underline),
        )
    }
}

/** The checkbox: locked (lock glyph on subtleFill), open (outline) or ticked (accent). */
@Composable
internal fun CheckBox(checked: Boolean, locked: Boolean, focused: Boolean) {
    val t = LocalOcTheme.current
    val shape = RoundedCornerShape(t.smallRadius)
    val (fill, edge) = when {
        locked -> t.subtleFill to t.border
        checked -> t.accent to (if (t.accentNeedsEdge) t.accentLine else t.accent)
        else -> t.surface to t.border
    }
    Box(
        modifier = Modifier
            .focusRing(focused, t.accentLine, t.smallRadius, gap = 3.dp)
            .size(24.dp)
            .clip(shape)
            .background(fill)
            .border(BorderStroke(2.dp, edge), shape),
        contentAlignment = Alignment.Center,
    ) {
        when {
            locked -> OcIcon(OcIcons.Lock, t.secondaryText, 13.dp)
            checked -> OcIcon(OcIcons.Check, t.accentForeground, 16.dp)
        }
    }
}

/** A small mono badge, for "Optional". */
@Composable
internal fun Badge(label: String, language: String?) {
    val t = LocalOcTheme.current
    val shape = RoundedCornerShape(t.smallRadius)
    Box(
        modifier = Modifier
            .heightIn(min = 22.dp)
            .clip(shape)
            .background(t.subtleFill)
            .border(BorderStroke(1.dp, t.divider), shape)
            .padding(horizontal = 7.dp, vertical = 2.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(upper(label, language), style = t.labelStyle(), maxLines = 1)
    }
}

/** A grey block standing in for text while loading. */
@Composable
internal fun Skeleton(height: Dp, fraction: Float, modifier: Modifier = Modifier, radius: Dp = 4.dp) {
    val t = LocalOcTheme.current
    Box(
        modifier
            .fillMaxWidth(fraction)
            .height(height)
            .clip(RoundedCornerShape(radius))
            .background(t.subtleFill),
    )
}

/** The save error banner: an alert, announced at once. */
@Composable
internal fun ErrorBanner(text: String, modifier: Modifier = Modifier) {
    val t = LocalOcTheme.current
    val shape = RoundedCornerShape(t.radius)
    Row(
        modifier = modifier
            .semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Assertive }
            .clip(shape)
            .background(t.errorSurface)
            .border(BorderStroke(1.dp, t.error), shape)
            .padding(horizontal = 12.dp, vertical = 10.dp),
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        OcIcon(OcIcons.Alert, t.error, 18.dp, Modifier.padding(top = 1.dp))
        Text(text, style = t.style(14.sp, 20.sp, t.error))
    }
}

/**
 * A centred state: an icon disc, a title, a line of text and an optional
 * button. [alert] for errors: a red disc, announced at once.
 */
@Composable
internal fun StateView(
    icon: ImageVector,
    title: String,
    body: String,
    alert: Boolean,
    modifier: Modifier = Modifier,
    action: String? = null,
    actionIcon: ImageVector? = null,
    onAction: () -> Unit = {},
) {
    val t = LocalOcTheme.current
    Column(
        modifier = modifier
            .then(if (alert) Modifier.semantics { liveRegion = LiveRegionMode.Assertive } else Modifier)
            .padding(horizontal = 32.dp, vertical = 24.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.Center,
    ) {
        Box(
            modifier = Modifier
                .size(56.dp)
                .clip(CircleShape)
                .background(if (alert) t.errorSurface else t.subtleFill)
                .border(BorderStroke(1.dp, if (alert) t.error else t.divider), CircleShape),
            contentAlignment = Alignment.Center,
        ) {
            OcIcon(icon, if (alert) t.error else t.text, 26.dp)
        }
        Spacer(Modifier.height(16.dp))
        Text(
            title,
            style = t.style(19.sp, 26.sp, t.text, FontWeight.SemiBold),
            textAlign = TextAlign.Center,
            modifier = Modifier.semantics { heading() },
        )
        Spacer(Modifier.height(6.dp))
        Text(
            body,
            style = t.style(16.sp, 24.sp, t.secondaryText),
            textAlign = TextAlign.Center,
            modifier = Modifier.widthIn(max = 320.dp),
        )
        if (action != null) {
            Spacer(Modifier.height(20.dp))
            PrimaryButton(action, onAction, Modifier.widthIn(min = 180.dp), icon = actionIcon)
        }
    }
}

/** The progress line: an icon and a sentence in secondaryText. */
@Composable
internal fun ProgressLine(text: String, icon: @Composable () -> Unit, modifier: Modifier = Modifier) {
    val t = LocalOcTheme.current
    Row(
        modifier = modifier.semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite },
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        icon()
        Text(text, style = t.style(14.sp, 20.sp, t.secondaryText))
    }
}

/** A row's whole width, for the card's separators. */
@Composable
internal fun Divider(modifier: Modifier = Modifier) {
    val t = LocalOcTheme.current
    Box(modifier.fillMaxWidth().height(1.dp).background(t.divider))
}
