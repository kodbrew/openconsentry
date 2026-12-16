package com.kodbrew.openconsentry.android

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.isSpecified
import androidx.compose.ui.graphics.toArgb
import kotlin.math.pow

/** The fill of buttons, links and ticked boxes, the text colour on that fill, and the alpha of a disabled button. */
internal data class AccentStyle(val fill: Color, val text: Color, val disabledAlpha: Float)

/** Default accent in light mode: #1f4fd1. */
internal val AccentLight: Color = Color(0xFF1F4FD1)

/**
 * Default accent in dark mode, a lighter tint of the same hue: #7d9fff.
 * Contrast 7.44:1 against #111111 (the reader page), 7.33:1 against Material 3's
 * dark surface #141218 and 5.49:1 against #2c2c2e, the lightest dark surface.
 */
internal val AccentDark: Color = Color(0xFF7D9FFF)

private val White = Color(0xFFFFFFFF)
private val NearBlack = Color(0xFF111111)

/** WCAG relative luminance from the colour's 8-bit sRGB channels. */
internal fun relativeLuminance(c: Color): Double {
    val argb = c.toArgb()
    fun lin(v: Int): Double {
        val s = v / 255.0
        return if (s <= 0.03928) s / 12.92 else ((s + 0.055) / 1.055).pow(2.4)
    }
    return 0.2126 * lin((argb shr 16) and 0xff) + 0.7152 * lin((argb shr 8) and 0xff) + 0.0722 * lin(argb and 0xff)
}

/** WCAG contrast ratio between two colours. */
internal fun contrastRatio(a: Color, b: Color): Double {
    val la = relativeLuminance(a)
    val lb = relativeLuminance(b)
    return (maxOf(la, lb) + 0.05) / (minOf(la, lb) + 0.05)
}

/**
 * [custom] (when specified) stays as given in both modes; only the text colour
 * on it is picked, white or near-black, whichever has more contrast. Without
 * it, light mode uses #1f4fd1 and dark mode the lighter tint #7d9fff. A
 * disabled button is drawn at alpha 0.5 in light mode and 0.75 in dark mode,
 * where the default accent's text keeps at least 4.5:1.
 */
internal fun accentStyle(custom: Color, dark: Boolean): AccentStyle {
    val fill = if (custom.isSpecified) custom else if (dark) AccentDark else AccentLight
    val text = if (contrastRatio(fill, White) >= contrastRatio(fill, NearBlack)) White else NearBlack
    return AccentStyle(fill, text, if (dark) 0.75f else 0.5f)
}
