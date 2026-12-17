package com.kodbrew.openconsentry

import kotlinx.serialization.KSerializer
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.descriptors.SerialDescriptor
import kotlinx.serialization.descriptors.buildClassSerialDescriptor
import kotlinx.serialization.encoding.Decoder
import kotlinx.serialization.encoding.Encoder
import kotlinx.serialization.json.JsonDecoder
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonEncoder
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.doubleOrNull
import kotlinx.serialization.json.put

/**
 * The colours of one mode (light or dark) of the consent screens' theme, each
 * `#RRGGBB`. A colour that is null is not set at this level and falls through
 * to the next: the app's code, then the workspace's Appearance, then the
 * OpenConsentry default. In JSON the keys are snake_case (`accent_foreground`,
 * `secondary_text`).
 */
@Serializable
public data class ThemeColors @JvmOverloads constructor(
    val accent: String? = null,
    @SerialName("accent_foreground") val accentForeground: String? = null,
    val background: String? = null,
    val surface: String? = null,
    val text: String? = null,
    @SerialName("secondary_text") val secondaryText: String? = null,
    val border: String? = null,
    val error: String? = null,
) {
    /** True when no colour is set. */
    val isEmpty: Boolean
        get() = this == ThemeColors()
}

/**
 * The workspace's appearance (panel: Settings → Appearance), as the server
 * sends it with every gate check and every document read: only the keys that
 * are set, all snake_case (`accent_foreground`, `corner_radius`). The UI
 * SDKs merge it per token under the values an app sets in code. Reading it
 * never fails: a value that is not a `#RRGGBB` colour, a radius outside 0–24,
 * a font name over 100 characters or a camelCase key is left out.
 */
@Serializable(with = ConsentThemeSerializer::class)
public data class ConsentTheme @JvmOverloads constructor(
    val light: ThemeColors = ThemeColors(),
    val dark: ThemeColors = ThemeColors(),
    /** Corner radius of cards and buttons, 0–24 (dp, pt or px); null when not set. */
    val cornerRadius: Double? = null,
    /** Name of a font family the app must have; null for the system font. */
    val fontFamily: String? = null,
) {
    /** True when nothing is set. */
    val isEmpty: Boolean
        get() = this == ConsentTheme()
}

private val hexColor = Regex("^#[0-9A-Fa-f]{6}$")

private val colorKeys = listOf("accent", "accent_foreground", "background", "surface", "text", "secondary_text", "border", "error")

/** Lenient: anything malformed is left out, so a theme can never break a gate check. */
internal object ConsentThemeSerializer : KSerializer<ConsentTheme> {
    override val descriptor: SerialDescriptor = buildClassSerialDescriptor("com.kodbrew.openconsentry.ConsentTheme")

    override fun deserialize(decoder: Decoder): ConsentTheme {
        val element = (decoder as? JsonDecoder)?.decodeJsonElement() ?: return ConsentTheme()
        return themeFrom(element)
    }

    override fun serialize(encoder: Encoder, value: ConsentTheme) {
        val obj = buildJsonObject {
            if (!value.light.isEmpty) put("light", colorsJson(value.light))
            if (!value.dark.isEmpty) put("dark", colorsJson(value.dark))
            value.cornerRadius?.let { put("corner_radius", it) }
            value.fontFamily?.let { put("font_family", it) }
        }
        (encoder as JsonEncoder).encodeJsonElement(obj)
    }
}

internal fun themeFrom(element: JsonElement): ConsentTheme {
    val obj = element as? JsonObject ?: return ConsentTheme()
    val radius = (obj["corner_radius"] as? JsonPrimitive)?.takeIf { !it.isString }?.doubleOrNull
        ?.takeIf { it.isFinite() && it in 0.0..24.0 }
    val font = (obj["font_family"] as? JsonPrimitive)?.takeIf { it.isString }?.content?.trim()
        ?.takeIf { it.isNotEmpty() && it.length <= 100 }
    return ConsentTheme(colorsFrom(obj["light"]), colorsFrom(obj["dark"]), radius, font)
}

private fun colorsFrom(element: JsonElement?): ThemeColors {
    val obj = element as? JsonObject ?: return ThemeColors()
    fun c(key: String): String? = (obj[key] as? JsonPrimitive)?.takeIf { it.isString }?.content
        ?.takeIf { hexColor.matches(it) }?.uppercase()
    return ThemeColors(
        accent = c("accent"),
        accentForeground = c("accent_foreground"),
        background = c("background"),
        surface = c("surface"),
        text = c("text"),
        secondaryText = c("secondary_text"),
        border = c("border"),
        error = c("error"),
    )
}

private fun colorsJson(c: ThemeColors): JsonObject = buildJsonObject {
    val values = listOf(c.accent, c.accentForeground, c.background, c.surface, c.text, c.secondaryText, c.border, c.error)
    colorKeys.zip(values).forEach { (k, v) -> if (v != null) put(k, v) }
}
