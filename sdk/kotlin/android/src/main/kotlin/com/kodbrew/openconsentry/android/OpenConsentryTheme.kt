package com.kodbrew.openconsentry.android

import android.annotation.SuppressLint
import android.content.Context
import android.content.pm.ApplicationInfo
import android.graphics.Typeface
import android.util.Base64
import android.util.Log
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.ProvidableCompositionLocal
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.remember
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.isSpecified
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.isSpecified
import com.kodbrew.openconsentry.ConsentTheme
import com.kodbrew.openconsentry.ThemeColors
import java.util.Locale
import java.util.concurrent.ConcurrentHashMap

/**
 * The colour tokens of one mode of the consent screens. A colour left
 * [Color.Unspecified] is not set in code: the workspace's Appearance (from the
 * server) is used, else the OpenConsentry default.
 *
 * @property accent Primary button, ticked box, links, focus ring, reading progress.
 * @property accentForeground Label and tick on [accent]. It pairs with the accent: when you set only
 *   [accent], the workspace's foreground is not used and white or Night (#0E1222) is picked,
 *   whichever contrasts more (black if neither reaches 4.5:1). Set alone, it goes with the accent
 *   in effect.
 * @property background Page or dialog ground.
 * @property surface Cards, footer bar, reader.
 * @property text Titles, body, checkbox labels.
 * @property secondaryText Intro, hint, version line, badge, progress, disabled label.
 * @property border Outlines of controls: checkbox, Read button, disabled Continue.
 * @property error Error text, icon and banner.
 */
@Immutable
public data class OpenConsentryColors(
    val accent: Color = Color.Unspecified,
    val accentForeground: Color = Color.Unspecified,
    val background: Color = Color.Unspecified,
    val surface: Color = Color.Unspecified,
    val text: Color = Color.Unspecified,
    val secondaryText: Color = Color.Unspecified,
    val border: Color = Color.Unspecified,
    val error: Color = Color.Unspecified,
) {
    public companion object {
        /** The OpenConsentry defaults in light mode (Seal #0E7A6D accent on Paper and Sheet). */
        @JvmField
        public val DefaultLight: OpenConsentryColors = LightDefaults.toColors()

        /** The OpenConsentry defaults in dark mode (Seal Light #3FB9A7 accent on Night). */
        @JvmField
        public val DefaultDark: OpenConsentryColors = DarkDefaults.toColors()
    }
}

/**
 * The theme of the consent gate and the document reader. Every value is
 * optional; per token, a value set here wins over the workspace's Appearance
 * (panel: Settings → Appearance, sent by the server), which wins over the
 * OpenConsentry default. Exception: accent and accentForeground are a pair; the
 * foreground comes only from the level that gave the accent or a higher one,
 * else it is picked for that accent. Provide it for a whole screen with
 * `OpenConsentryTheme(theme) { … }`, or pass it as `theme` to [ConsentGate]
 * and [DocumentReaderSheet].
 *
 * ```
 * val theme = OpenConsentryTheme(
 *     light = OpenConsentryColors(accent = Color(0xFF2563EB)),
 *     dark = OpenConsentryColors(accent = Color(0xFF4C7EED)),
 *     cornerRadius = 12.dp,
 * )
 * OpenConsentryTheme(theme) { ConsentGate(client, "signup") { SignupForm() } }
 * ```
 *
 * @property light Colours in light mode.
 * @property dark Colours in dark mode.
 * @property cornerRadius Cards and buttons, 0–24 dp. Dialogs get r + 4, checkboxes and badges
 *   r / 2 (between 2 and 6). [Dp.Unspecified]: the server's value, else 8 dp.
 * @property fontFamily A font of your app for every text style. When set, it wins over
 *   [fontFamilyName] and the workspace's font name: both are ignored. The reader's page (a WebView)
 *   cannot use a [FontFamily] and shows the system font; for your font there too, use
 *   [fontFamilyName] with a font resource instead.
 * @property fontFamilyName The name of a font family the app has: a font resource (`"Inter"` finds
 *   `R.font.inter`, `"IBM Plex Sans"` finds `R.font.ibm_plex_sans`) or a system font. Used only when
 *   [fontFamily] is null. The SDK never downloads fonts; a name it cannot find falls back to the
 *   system font, with one warning in debug builds. The workspace's font name is looked up the same way.
 * @property darkTheme Light or dark: null follows the system (`isSystemInDarkTheme()`).
 */
@Immutable
public data class OpenConsentryTheme(
    val light: OpenConsentryColors = OpenConsentryColors(),
    val dark: OpenConsentryColors = OpenConsentryColors(),
    val cornerRadius: Dp = Dp.Unspecified,
    val fontFamily: FontFamily? = null,
    val fontFamilyName: String? = null,
    val darkTheme: Boolean? = null,
) {
    /**
     * The contrast checks of this theme in both modes, over the server's
     * [server] theme when given and the defaults: the checks that fail, empty
     * when all pass. Colours are never changed; only the derived ones adapt.
     * Assert it in your own tests: `assertEquals(emptyList(), theme.validate())`.
     */
    @JvmOverloads
    public fun validate(server: ConsentTheme? = null): List<ContrastIssue> =
        listOf(false, true).flatMap { dark ->
            resolveColors(dark, layers(dark, server)).failed.map {
                ContrastIssue(if (dark) "dark" else "light", it.foreground, it.background, it.ratio, it.minimum)
            }
        }

    internal fun layers(dark: Boolean, server: ConsentTheme?): List<TokenInput> = listOfNotNull(
        (if (dark) this.dark else light).toInput(),
        server?.let { (if (dark) it.dark else it.light).toInput() },
    )
}

/**
 * A failed contrast check: [foreground] on [background] in [mode] reaches only
 * [ratio]:1 where [minimum]:1 is needed. Names are the tokens' wire names, as
 * in the panel and the debug warning, for example `accent_foreground` on `accent`.
 */
public data class ContrastIssue(
    val mode: String,
    val foreground: String,
    val background: String,
    val ratio: Double,
    val minimum: Double,
) {
    /** For example "accent_foreground on accent is 2.15:1, needs 4.5:1 (light)". */
    override fun toString(): String = Check(foreground, background, ratio, minimum).message + " ($mode)"
}

/** The theme for the consent screens below it. Default: nothing set, so the server's values or the defaults. */
public val LocalOpenConsentryTheme: ProvidableCompositionLocal<OpenConsentryTheme> =
    staticCompositionLocalOf { OpenConsentryTheme() }

/** Provides [theme] to every [ConsentGate] and [DocumentReaderSheet] in [content]. */
@Composable
public fun OpenConsentryTheme(theme: OpenConsentryTheme, content: @Composable () -> Unit) {
    CompositionLocalProvider(LocalOpenConsentryTheme provides theme, content = content)
}

private fun Color.toRgbOrNull(): Int? = if (isSpecified) toArgb() and 0xFFFFFF else null

private fun Int.toColor(): Color = Color(0xFF000000.toInt() or this)

private fun Tokens.toColors() = OpenConsentryColors(
    accent.toColor(), accentForeground.toColor(), background.toColor(), surface.toColor(),
    text.toColor(), secondaryText.toColor(), border.toColor(), error.toColor(),
)

internal fun OpenConsentryColors.toInput() = TokenInput(
    accent.toRgbOrNull(), accentForeground.toRgbOrNull(), background.toRgbOrNull(), surface.toRgbOrNull(),
    text.toRgbOrNull(), secondaryText.toRgbOrNull(), border.toRgbOrNull(), error.toRgbOrNull(),
)

internal fun ThemeColors.toInput() = TokenInput(
    Rgb.parse(accent), Rgb.parse(accentForeground), Rgb.parse(background), Rgb.parse(surface),
    Rgb.parse(text), Rgb.parse(secondaryText), Rgb.parse(border), Rgb.parse(error),
)

/** The deprecated `accentColor` parameter: the accent in both modes, unless the theme sets one. */
internal fun OpenConsentryTheme.withAccent(accentColor: Color): OpenConsentryTheme =
    if (!accentColor.isSpecified) {
        this
    } else {
        copy(
            light = if (light.accent.isSpecified) light else light.copy(accent = accentColor),
            dark = if (dark.accent.isSpecified) dark else dark.copy(accent = accentColor),
        )
    }

/** The corner radius after merging: code, then server, then 8; within 0–24. */
internal fun mergedRadius(code: Dp, server: Double?): Float =
    (if (code.isSpecified) code.value else server?.toFloat() ?: 8f).coerceIn(0f, 24f)

/** The theme the gate and reader draw with: every colour resolved, plus shape and font. */
@Immutable
internal class OcTheme(
    val dark: Boolean,
    val colors: ResolvedColors,
    val radius: Dp,
    val fontFamily: FontFamily?,
    /** The font for the reader's page: a CSS family name and, for a font resource, its @font-face. */
    val webFont: WebFont?,
) {
    private val t = colors.tokens
    private val d = colors.derived
    val accent: Color = t.accent.toColor()
    val accentForeground: Color = t.accentForeground.toColor()
    val background: Color = t.background.toColor()
    val surface: Color = t.surface.toColor()
    val text: Color = t.text.toColor()
    val secondaryText: Color = t.secondaryText.toColor()
    val border: Color = t.border.toColor()
    val error: Color = t.error.toColor()
    val accentPressed: Color = d.accentPressed.toColor()
    val accentText: Color = d.accentText.toColor()
    val accentLine: Color = d.accentLine.toColor()
    val disabledFill: Color = d.disabledFill.toColor()
    val subtleFill: Color = d.subtleFill.toColor()
    val divider: Color = d.divider.toColor()
    val errorSurface: Color = d.errorSurface.toColor()
    val scrim: Color = d.scrimColor.toColor().copy(alpha = d.scrimAlpha.toFloat())
    val accentNeedsEdge: Boolean = d.accentNeedsEdge

    /** Checkbox and badge: r / 2, between 2 and 6. */
    val smallRadius: Dp = (radius.value / 2f).coerceIn(2f, 6f).dp

    /** Dialogs and sheets: r + 4. */
    val largeRadius: Dp = radius + 4.dp
}

internal class WebFont(val family: String, val fontFace: String?)

internal val LocalOcTheme = staticCompositionLocalOf<OcTheme> { error("no OpenConsentry theme") }

/** Resolves [code] over the server's [server] theme for the current mode, and logs failed checks in debug builds. */
@Composable
internal fun rememberOcTheme(code: OpenConsentryTheme, server: ConsentTheme?): OcTheme {
    val dark = code.darkTheme ?: isSystemInDarkTheme()
    val context = LocalContext.current
    val theme = remember(code, server, dark) {
        val colors = resolveColors(dark, code.layers(dark, server))
        val font = resolveFont(context, code.fontFamily, fontName(code, server))
        OcTheme(dark, colors, mergedRadius(code.cornerRadius, server?.cornerRadius).dp, font.first, font.second)
    }
    SideEffect {
        if (isDebuggable(context)) {
            theme.colors.failed.forEach { warnOnce("theme: ${it.message}") }
        }
    }
    return theme
}

/** Provides the resolved theme to [content]. */
@Composable
internal fun ProvideOcTheme(code: OpenConsentryTheme, server: ConsentTheme?, content: @Composable () -> Unit) {
    CompositionLocalProvider(LocalOcTheme provides rememberOcTheme(code, server), content = content)
}

internal const val LOG_TAG: String = "OpenConsentry"

private val warned: MutableSet<String> = ConcurrentHashMap.newKeySet()

/** One warning per distinct message and process. */
private fun warnOnce(message: String) {
    if (warned.add(message)) Log.w(LOG_TAG, "[OpenConsentry] $message")
}

internal fun isDebuggable(context: Context): Boolean =
    (context.applicationInfo.flags and ApplicationInfo.FLAG_DEBUGGABLE) != 0

private val genericFamilies = setOf("sans-serif", "serif", "monospace", "system-ui", "cursive", "casual")

/** A family name as a resource name: "IBM Plex Sans" → "ibm_plex_sans". */
internal fun fontResourceName(name: String): String =
    name.trim().lowercase(Locale.ROOT).replace(Regex("[^a-z0-9]+"), "_").trim('_')

/**
 * The font for the Compose text and the reader's page. [code] wins (callers
 * then pass no [name]). A [name] is looked up as a font resource of the app, then as a system font; when
 * neither has it, the system font is used and debug builds log one warning.
 */
@SuppressLint("DiscouragedApi") // the name comes at run time, from the panel
private fun resolveFont(context: Context, code: FontFamily?, name: String?): Pair<FontFamily?, WebFont?> {
    if (name == null) return code to null
    val res = fontResourceName(name)
    val id = if (res.isEmpty()) 0 else context.resources.getIdentifier(res, "font", context.packageName)
    if (id != 0) {
        return (code ?: FontFamily(Font(id))) to WebFont(name, fontFace(context, name, id))
    }
    val generic = name.lowercase(Locale.ROOT) in genericFamilies
    val typeface = Typeface.create(name, Typeface.NORMAL)
    if (generic || (typeface != null && typeface != Typeface.DEFAULT)) {
        return (code ?: FontFamily(typeface)) to WebFont(name, null)
    }
    if (code == null && isDebuggable(context)) {
        warnOnce("theme: the font family \"$name\" is not in the app; using the system font")
    }
    return code to null
}

/** The font name to look up: none when [OpenConsentryTheme.fontFamily] is set, else the code's name, then the server's. */
internal fun fontName(code: OpenConsentryTheme, server: ConsentTheme?): String? =
    if (code.fontFamily != null) null else code.fontFamilyName?.trim()?.takeIf { it.isNotEmpty() } ?: server?.fontFamily

private const val MAX_FONT_BYTES = 2 * 1024 * 1024

/** An @font-face with the resource's file as a data URL, for the reader's page; null for an XML font family. */
private fun fontFace(context: Context, name: String, id: Int): String? = try {
    val bytes = context.resources.openRawResource(id).use { it.readBytes() }
    val format = when {
        bytes.size < 4 || bytes.size > MAX_FONT_BYTES -> null
        bytes[0] == 0.toByte() && bytes[1] == 1.toByte() && bytes[2] == 0.toByte() && bytes[3] == 0.toByte() -> "truetype"
        String(bytes, 0, 4, Charsets.ISO_8859_1) == "true" -> "truetype"
        String(bytes, 0, 4, Charsets.ISO_8859_1) == "OTTO" -> "opentype"
        else -> null
    }
    format?.let {
        val data = Base64.encodeToString(bytes, Base64.NO_WRAP)
        "@font-face{font-family:\"${cssString(name)}\";src:url(data:font/ttf;base64,$data) format(\"$it\")}"
    }
} catch (e: Exception) {
    null
}

/** A value inside a CSS double-quoted string. */
internal fun cssString(s: String): String = s.replace("\\", "\\\\").replace("\"", "\\\"").replace("<", "\\3C ")
