package com.kodbrew.openconsentry.android

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.isSpecified
import androidx.compose.ui.graphics.toArgb
import kotlin.math.pow

/**
 * The fill of buttons, links and ticked boxes and the text colour on that
 * fill; and the neutral fill and text of a disabled button.
 */
internal data class AccentStyle(val fill: Color, val text: Color, val disabledFill: Color, val disabledText: Color)

/** Default accent in light mode: #1f4fd1. */
internal val AccentLight: Color = Color(0xFF1F4FD1)

/**
 * Default accent in dark mode, a lighter tint of the same hue: #7d9fff.
 * Contrast 7.44:1 against #111111 (the reader page), 7.33:1 against Material 3's
 * dark surface #141218 and 5.49:1 against #2c2c2e, the lightest dark surface.
 */
internal val AccentDark: Color = Color(0xFF7D9FFF)

/**
 * A disabled button never uses the accent: a neutral fill with muted text, so
 * it cannot pass for an enabled one whatever the accent. The same rule in
 * every OpenConsentry UI. Light: #636366 on #e5e5ea, 4.77:1. Dark: #aeaeb2 on
 * #3a3a3c, 5.13:1. The text also keeps more than 3:1 against white, #111111
 * and black.
 */
internal val DisabledFillLight: Color = Color(0xFFE5E5EA)
internal val DisabledTextLight: Color = Color(0xFF636366)
internal val DisabledFillDark: Color = Color(0xFF3A3A3C)
internal val DisabledTextDark: Color = Color(0xFFAEAEB2)

/** Secondary text, such as the clickwrap footer: 5.07:1 on white, 8.5:1 on #111111. */
internal val SecondaryTextLight: Color = Color(0xFF6E6E73)
internal val SecondaryTextDark: Color = Color(0xFFAEAEB2)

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
 * disabled button uses the neutral colours above in both cases.
 */
internal fun accentStyle(custom: Color, dark: Boolean): AccentStyle {
    val fill = if (custom.isSpecified) custom else if (dark) AccentDark else AccentLight
    val text = if (contrastRatio(fill, White) >= contrastRatio(fill, NearBlack)) White else NearBlack
    return if (dark) {
        AccentStyle(fill, text, DisabledFillDark, DisabledTextDark)
    } else {
        AccentStyle(fill, text, DisabledFillLight, DisabledTextLight)
    }
}
