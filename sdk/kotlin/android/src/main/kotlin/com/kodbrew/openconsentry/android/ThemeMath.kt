package com.kodbrew.openconsentry.android

import java.util.Locale
import kotlin.math.floor
import kotlin.math.pow

// The theme arithmetic every OpenConsentry SDK shares (DESIGN.md, theme.js):
// colours are 8-bit sRGB as 0xRRGGBB ints, mix() works per channel and rounds
// half up, contrast is the WCAG 2.x ratio. Plain Kotlin, so it is tested on the
// JVM against sdk/theme-vectors.json.

internal object Rgb {
    const val WHITE: Int = 0xFFFFFF
    const val BLACK: Int = 0x000000
    const val NIGHT: Int = 0x0E1222

    private val hex = Regex("^#[0-9A-Fa-f]{6}$")

    /** `#RRGGBB` to 0xRRGGBB, or null when it is not one. */
    fun parse(s: String?): Int? = s?.takeIf { hex.matches(it) }?.substring(1)?.toInt(16)

    fun hex(c: Int): String = "#%06X".format(Locale.ROOT, c and 0xFFFFFF)

    private fun ch(c: Int, shift: Int): Int = (c shr shift) and 0xFF

    fun luminance(c: Int): Double {
        fun lin(v: Int): Double {
            val s = v / 255.0
            return if (s <= 0.03928) s / 12.92 else ((s + 0.055) / 1.055).pow(2.4)
        }
        return 0.2126 * lin(ch(c, 16)) + 0.7152 * lin(ch(c, 8)) + 0.0722 * lin(ch(c, 0))
    }

    fun contrast(a: Int, b: Int): Double {
        val x = luminance(a)
        val y = luminance(b)
        return (maxOf(x, y) + 0.05) / (minOf(x, y) + 0.05)
    }

    /** mix(a, b, t): t = 0 gives a, t = 1 gives b; each channel rounded half up. */
    fun mix(a: Int, b: Int, t: Double): Int {
        fun m(shift: Int): Int {
            val p = ch(a, shift)
            val q = ch(b, shift)
            return floor(p + (q - p) * t + 0.5).toInt().coerceIn(0, 255)
        }
        return (m(16) shl 16) or (m(8) shl 8) or m(0)
    }

    /** The first of mix(base, toward, 0), mix(base, toward, 0.1) … mix(base, toward, 1) that reaches [min] on every ground. */
    fun firstMix(base: Int, toward: Int, grounds: List<Int>, min: Double): Int {
        for (k in 0..10) {
            val c = mix(base, toward, k / 10.0)
            if (grounds.all { contrast(c, it) >= min }) return c
        }
        return toward
    }

    /** For an accent given without a foreground: white or Night, whichever contrasts more; black if neither reaches 4.5. */
    fun autoForeground(accent: Int): Int {
        val w = contrast(accent, WHITE)
        val n = contrast(accent, NIGHT)
        if (maxOf(w, n) >= 4.5) return if (w >= n) WHITE else NIGHT
        return BLACK
    }
}

/** The eight colour tokens of one mode; null = not set at this level. */
internal data class TokenInput(
    val accent: Int? = null,
    val accentForeground: Int? = null,
    val background: Int? = null,
    val surface: Int? = null,
    val text: Int? = null,
    val secondaryText: Int? = null,
    val border: Int? = null,
    val error: Int? = null,
)

/** The eight colour tokens of one mode after merging. */
internal data class Tokens(
    val accent: Int,
    val accentForeground: Int,
    val background: Int,
    val surface: Int,
    val text: Int,
    val secondaryText: Int,
    val border: Int,
    val error: Int,
) {
    /** By the token's wire name (snake_case), as in theme-vectors.json and the warnings. */
    operator fun get(name: String): Int = when (name) {
        "accent" -> accent
        "accent_foreground" -> accentForeground
        "background" -> background
        "surface" -> surface
        "text" -> text
        "secondary_text" -> secondaryText
        "border" -> border
        "error" -> error
        else -> throw IllegalArgumentException(name)
    }
}

internal val LightDefaults = Tokens(
    accent = 0x0E7A6D, // Seal
    accentForeground = 0xFFFFFF,
    background = 0xF5F6F8, // Paper
    surface = 0xFFFFFF, // Sheet
    text = 0x18203A, // Ink
    secondaryText = 0x596178,
    border = 0x7A8297,
    error = 0xB4233C, // Rose
)

internal val DarkDefaults = Tokens(
    accent = 0x3FB9A7, // Seal Light
    accentForeground = 0x0E1222, // Night
    background = 0x0E1222,
    surface = 0x151A2E,
    text = 0xE8EBF3, // Mist
    secondaryText = 0x9AA2B7,
    border = 0x66708C,
    error = 0xF0758A,
)

/** The colours derived from the tokens. */
internal data class Derived(
    val accentPressed: Int,
    val accentText: Int,
    val accentLine: Int,
    val disabledFill: Int,
    val disabledText: Int,
    val disabledOutline: Int,
    val subtleFill: Int,
    val divider: Int,
    val errorSurface: Int,
    val scrimColor: Int,
    val scrimAlpha: Double,
    /** The accent is under 3:1 on its ground: accent fills get a 1 dp accentLine edge. */
    val accentNeedsEdge: Boolean,
) {
    operator fun get(name: String): Int = when (name) {
        "accent_pressed" -> accentPressed
        "accent_text" -> accentText
        "accent_line" -> accentLine
        "disabled_fill" -> disabledFill
        "disabled_text" -> disabledText
        "disabled_outline" -> disabledOutline
        "subtle_fill" -> subtleFill
        "divider" -> divider
        "error_surface" -> errorSurface
        else -> throw IllegalArgumentException(name)
    }
}

/** A contrast check of a theme, with the wire names (snake_case) of its colours. */
internal data class Check(val foreground: String, val background: String, val ratio: Double, val minimum: Double) {
    val passes: Boolean get() = ratio >= minimum

    /** For example "accent_foreground on accent is 2.15:1, needs 4.5:1". */
    val message: String
        get() = "$foreground on $background is ${"%.2f".format(Locale.ROOT, ratio)}:1, needs ${num(minimum)}:1"
}

private fun num(d: Double): String = if (d == floor(d)) d.toLong().toString() else d.toString()

internal class ResolvedColors(val tokens: Tokens, val derived: Derived, val checks: List<Check>) {
    val failed: List<Check> get() = checks.filter { !it.passes }
}

private val checkList = listOf(
    Triple("accent_foreground", "accent", 4.5),
    Triple("text", "surface", 4.5),
    Triple("text", "background", 4.5),
    Triple("secondary_text", "surface", 4.5),
    Triple("secondary_text", "background", 4.5),
    Triple("secondary_text", "disabled_fill", 4.5),
    Triple("secondary_text", "subtle_fill", 4.5),
    Triple("border", "surface", 3.0),
    Triple("border", "background", 3.0),
    Triple("error", "surface", 4.5),
    Triple("error", "error_surface", 4.5),
)

/**
 * Merges [layers] (highest precedence first: code, then server) over the
 * mode's defaults, token by token, and derives the rest.
 *
 * accent and accent_foreground are a pair: the foreground is taken only from
 * the level that gave the accent or a higher one. When no such level sets it,
 * it is picked for the accent in effect; with no accent set anywhere, the
 * defaults' pair is used.
 */
internal fun resolveColors(dark: Boolean, layers: List<TokenInput>): ResolvedColors {
    val def = if (dark) DarkDefaults else LightDefaults
    fun pick(f: (TokenInput) -> Int?): Int? = layers.firstNotNullOfOrNull(f)
    val accentLevel = layers.indexOfFirst { it.accent != null }
    val accent = layers.getOrNull(accentLevel)?.accent
    val fgLevels = if (accentLevel < 0) layers else layers.take(accentLevel + 1)
    val fg = fgLevels.firstNotNullOfOrNull { it.accentForeground }
    val t = Tokens(
        accent = accent ?: def.accent,
        accentForeground = fg ?: if (accent != null) Rgb.autoForeground(accent) else def.accentForeground,
        background = pick { it.background } ?: def.background,
        surface = pick { it.surface } ?: def.surface,
        text = pick { it.text } ?: def.text,
        secondaryText = pick { it.secondaryText } ?: def.secondaryText,
        border = pick { it.border } ?: def.border,
        error = pick { it.error } ?: def.error,
    )
    val shade = if (Rgb.luminance(t.accentForeground) > Rgb.luminance(t.accent)) Rgb.BLACK else Rgb.WHITE
    val grounds = listOf(t.surface, t.background)
    val accentLine = Rgb.firstMix(t.accent, t.text, grounds, 3.0)
    val lightGround = Rgb.luminance(t.background) > 0.5
    val d = Derived(
        accentPressed = Rgb.mix(t.accent, shade, 0.15),
        accentText = Rgb.firstMix(t.accent, t.text, grounds, 4.5),
        accentLine = accentLine,
        disabledFill = Rgb.mix(t.surface, t.text, 0.08),
        disabledText = t.secondaryText,
        disabledOutline = t.border,
        subtleFill = Rgb.mix(t.surface, t.text, 0.05),
        divider = Rgb.mix(t.surface, t.border, 0.4),
        errorSurface = Rgb.mix(t.surface, t.error, 0.08),
        scrimColor = if (lightGround) t.text else Rgb.BLACK,
        scrimAlpha = if (lightGround) 0.4 else 0.6,
        accentNeedsEdge = accentLine != t.accent,
    )
    fun value(name: String): Int = when (name) {
        "disabled_fill", "subtle_fill", "error_surface" -> d[name]
        else -> t[name]
    }
    val checks = checkList.map { (fgName, bgName, min) ->
        Check(fgName, bgName, Rgb.contrast(value(fgName), value(bgName)), min)
    }
    return ResolvedColors(t, d, checks)
}
